package githosts

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/redact"
	"github.com/otal-labs/nexul/internal/platform/repohost"
)

// Gate is the workspace permission check.
type Gate interface {
	Require(ctx context.Context, workspaceID string, action permissions.Action) error
}

// Service is the git host use-cases. A host belongs to the workspace that connected it: only that workspace's projects
// attach its repositories, and another one connects the same address with a token of its own.
type Service struct {
	repo   Repo
	gate   Gate
	prober Prober
	now    func() time.Time
}

// NewService wires the git host use-cases.
func NewService(repo Repo, gate Gate, prober Prober) *Service {
	return &Service{repo: repo, gate: gate, prober: prober, now: time.Now}
}

// ErrOnOwnDevice refuses a change to anything but a person's own session: a token could otherwise have the server send
// requests, and a credential, to a host of its choosing.
var ErrOnOwnDevice = fmt.Errorf("%w: a git host is connected, changed and disconnected in the web app, signed in as yourself; a token, an agent's sign-in or viewing as someone can't", apperrs.ErrForbidden)

// List is a workspace's hosts for its members; who may change them reads their account and use too.
func (s *Service) List(ctx context.Context, workspaceID string) ([]*Host, error) {
	if err := s.require(ctx, workspaceID, permissions.Member); err != nil {
		return nil, err
	}
	hosts, err := s.repo.List(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	err = s.require(ctx, workspaceID, permissions.GitHostsWrite)
	if permissions.Refused(err) {
		return hosts, nil
	}
	if err != nil {
		return nil, err
	}
	return hosts, s.withAccess(ctx, workspaceID, hosts...)
}

func (s *Service) withAccess(ctx context.Context, workspaceID string, hosts ...*Host) error {
	counts, err := s.repo.RepoCounts(ctx, workspaceID)
	if err != nil {
		return err
	}
	for _, h := range hosts {
		h.Access = &Access{
			Account: h.Account, Version: h.Version, Repositories: counts[h.Key], HasCloneToken: h.CloneToken != "", HasCACert: h.CACert != "",
			ConnectedAt: h.CreatedAt,
		}
	}
	return nil
}

// Connect stores a host for a workspace once it answered and took the tokens; it needs git_hosts:write there.
func (s *Service) Connect(own identity.OwnDevice, workspaceID string, in Input) (*Host, error) {
	ctx := own.Context()
	if err := s.require(ctx, workspaceID, permissions.GitHostsWrite); err != nil {
		return nil, err
	}
	address, key, err := repohost.ParseAddress(in.Address)
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	h := &Host{
		ID: ids.New(), WorkspaceID: workspaceID, Key: key, Address: address, Token: strings.TrimSpace(in.Token),
		CloneToken: strings.TrimSpace(in.CloneToken), CACert: strings.TrimSpace(in.CACert), ConnectedBy: actorID(ctx), CreatedAt: now, UpdatedAt: now,
	}
	if _, err := s.repo.GetByKey(ctx, workspaceID, key); !errors.Is(err, apperrs.ErrNotFound) {
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("%w: %s is already connected to this workspace; change its token there", apperrs.ErrConflict, key)
	}
	if err := s.prove(ctx, h); err != nil {
		return nil, err
	}
	if err := s.repo.Create(ctx, h, changed(h, false)); err != nil {
		return nil, err
	}
	return h, s.withAccess(ctx, workspaceID, h)
}

// Update replaces a connection's tokens or certificate, checked as Connect does; it needs git_hosts:write.
func (s *Service) Update(own identity.OwnDevice, id string, p Patch) (*Host, error) {
	ctx := own.Context()
	h, err := s.managed(ctx, id)
	if err != nil {
		return nil, err
	}
	p.apply(h)
	if err := s.prove(ctx, h); err != nil {
		return nil, err
	}
	saved, err := s.repo.Update(ctx, id, func(now *Host) {
		p.apply(now)
		now.Kind, now.Identity, now.ConnectedBy, now.UpdatedAt = h.Kind, h.Identity, actorID(ctx), s.now().UTC()
	}, changed(h, false))
	if err != nil {
		return nil, err
	}
	return saved, s.withAccess(ctx, saved.WorkspaceID, saved)
}

func (p Patch) apply(h *Host) {
	for _, f := range []struct{ to, from *string }{{&h.Token, p.Token}, {&h.CloneToken, p.CloneToken}, {&h.CACert, p.CACert}} {
		if f.from != nil {
			*f.to = strings.TrimSpace(*f.from)
		}
	}
}

// Check calls a host with its stored tokens and answers what is wrong now, if anything; it needs git_hosts:write.
func (s *Service) Check(own identity.OwnDevice, id string) (*Host, error) {
	ctx := own.Context()
	h, err := s.managed(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := s.prove(ctx, h); err != nil {
		return nil, err
	}
	return h, s.withAccess(ctx, h.WorkspaceID, h)
}

// Disconnect forgets a host and its tokens; it needs git_hosts:write. Its repositories stay attached and stop working
// until the same address is connected again.
func (s *Service) Disconnect(own identity.OwnDevice, id string) error {
	ctx := own.Context()
	h, err := s.managed(ctx, id)
	if err != nil {
		return err
	}
	return s.repo.Delete(ctx, h.ID, changed(h, true))
}

// managed is a host the caller may change; one of a workspace they cannot see is not found.
func (s *Service) managed(ctx context.Context, id string) (*Host, error) {
	h, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	err = s.require(ctx, h.WorkspaceID, permissions.GitHostsWrite)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, fmt.Errorf("git host %s: %w", id, apperrs.ErrNotFound)
	}
	return h, err
}

// maxCredential bounds a token and maxCert a certificate chain.
const (
	maxCredential = 1 << 10
	maxCert       = 64 << 10
)

// prove checks the fields, then the host with them; its tokens are masked wherever text is from now on.
func (s *Service) prove(ctx context.Context, h *Host) error {
	if h.Token == "" {
		return fmt.Errorf("%w: an access token of the host's bot account is required", apperrs.ErrInvalid)
	}
	for _, token := range []string{h.Token, h.CloneToken} {
		if len(token) > maxCredential || strings.ContainsFunc(token, func(r rune) bool { return r <= ' ' || r > '~' }) {
			return fmt.Errorf("%w: a token is one line of letters and digits, as the host showed it", apperrs.ErrInvalid)
		}
	}
	if len(h.CACert) > maxCert {
		return fmt.Errorf("%w: the certificate is longer than %d KB", apperrs.ErrInvalid, maxCert>>10)
	}
	redact.Learn(h.Token, h.CloneToken)
	found, err := s.prober.Probe(ctx, *h)
	if err != nil {
		return err
	}
	h.Kind, h.Identity = found.Kind, found
	return nil
}

func (s *Service) require(ctx context.Context, workspaceID string, action permissions.Action) error {
	if s.gate == nil {
		return permissions.Ungated(ctx)
	}
	return s.gate.Require(ctx, workspaceID, action)
}

func changed(h *Host, removed bool) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicHostChanged, Payload: HostChangedEvent{ID: h.ID, WorkspaceID: h.WorkspaceID, Host: h.Key, Removed: removed}}
}

func actorID(ctx context.Context) string {
	a, _ := identity.ActorFromCtx(ctx)
	return a.ID
}
