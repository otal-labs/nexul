package license

import (
	"context"
	"crypto/ed25519"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// Gate checks the caller holds an instance permission in any workspace.
type Gate interface {
	RequireAnywhere(ctx context.Context, action permissions.Action) error
}

// Service is the license use-case layer the HTTP gateway, the MCP tools and every enterprise feature call.
type Service struct {
	repo        Repo
	instanceURL func(context.Context) (string, error)
	gate        Gate
	pub         ed25519.PublicKey
	now         func() time.Time
	portalURL   string
	portal      *http.Client
	// changing keeps a fetched key from being stored over what the Owner did while the portal was asked.
	changing sync.Mutex
}

// NewService checks keys against the built-in issuer key and the instance URL instanceURL reads.
func NewService(repo Repo, instanceURL func(context.Context) (string, error)) *Service {
	return &Service{repo: repo, instanceURL: instanceURL, pub: PublicKey(), now: time.Now, portalURL: PortalURL, portal: portalClient()}
}

// WithGate attaches the permission gate the reads and writes are checked against.
func (s *Service) WithGate(g Gate) *Service {
	s.gate = g
	return s
}

func (s *Service) require(ctx context.Context, action permissions.Action) error {
	if s.gate == nil {
		return permissions.Ungated(ctx)
	}
	return s.gate.RequireAnywhere(ctx, action)
}

// Enabled is the one check an enterprise feature asks before it runs: a failed read counts as no license.
func (s *Service) Enabled(ctx context.Context, f Feature) bool {
	on, err := s.Unlocks(ctx, f)
	if err != nil {
		slog.WarnContext(ctx, "read license key", "feature", f, "error", err)
	}
	return on
}

// Unlocks is Enabled with the failed read returned, for a caller that keeps the answer and must not keep a failure.
func (s *Service) Unlocks(ctx context.Context, f Feature) (bool, error) {
	st, err := s.status(ctx)
	if err != nil {
		return false, err
	}
	return st.Unlocks(f), nil
}

// Status returns the license as it stands now; it needs instance:read.
func (s *Service) Status(ctx context.Context) (Status, error) {
	if err := s.require(ctx, permissions.InstanceRead); err != nil {
		return Status{}, err
	}
	st, err := s.status(ctx)
	if err != nil {
		return Status{}, err
	}
	return s.withAutoRefresh(ctx, st)
}

func (s *Service) withAutoRefresh(ctx context.Context, st Status) (Status, error) {
	on, err := s.repo.AutoRefresh(ctx)
	if err != nil {
		return Status{}, err
	}
	st.AutoRefresh = on
	return st, nil
}

func (s *Service) status(ctx context.Context) (Status, error) {
	key, err := s.repo.Key(ctx)
	if err != nil || key == "" {
		return Status{State: StateNone}, err
	}
	claims, err := Parse(key, s.pub)
	if err != nil {
		return Status{State: StateInvalid, Problem: problemOf(err)}, nil
	}
	instanceURL, err := s.instanceURL(ctx)
	if err != nil {
		return Status{}, fmt.Errorf("read instance url: %w", err)
	}
	return evaluate(claims, instanceURL, s.now()), nil
}

// Set replaces the instance's key with key; a key for another instance, with a bad signature or already expired is
// refused with the reason. It needs instance:write.
func (s *Service) Set(ctx context.Context, key string) (Status, error) {
	if err := s.require(ctx, permissions.InstanceWrite); err != nil {
		return Status{}, err
	}
	s.changing.Lock()
	defer s.changing.Unlock()
	st, err := s.store(ctx, key, actorID(ctx))
	if err != nil {
		return Status{}, err
	}
	return s.withAutoRefresh(ctx, st)
}

// store is the one way a key gets in, pasted or fetched: it is checked against the issuer key and this instance's
// address, and kept only when it holds.
func (s *Service) store(ctx context.Context, key, actor string) (Status, error) {
	key = strings.TrimSpace(key)
	claims, err := Parse(key, s.pub)
	if err != nil {
		return Status{}, err
	}
	instanceURL, err := s.instanceURL(ctx)
	if err != nil {
		return Status{}, fmt.Errorf("read instance url: %w", err)
	}
	now := s.now()
	st := evaluate(claims, instanceURL, now)
	if st.State == StateInvalid {
		return Status{}, fmt.Errorf("%w: %s", apperrs.ErrInvalid, st.Problem)
	}
	if st.State == StateExpired {
		return Status{}, fmt.Errorf("%w: this key expired on %s; paste a renewed one", apperrs.ErrInvalid, st.ExpiresAt.Format("2 Jan 2006"))
	}
	evt := s.changed(ChangedEvent{Licensee: claims.Licensee, Features: claims.Features, ExpiresAt: claims.ExpiresAt.UTC(), ChangedBy: actor}, now)
	if err := s.repo.SetKey(ctx, key, actor, now, evt); err != nil {
		return Status{}, err
	}
	return st, nil
}

// Remove deletes the instance's key: the enterprise features stop and everything they made stays. It needs
// instance:write, and removing no key changes nothing.
func (s *Service) Remove(ctx context.Context) (Status, error) {
	if err := s.require(ctx, permissions.InstanceWrite); err != nil {
		return Status{}, err
	}
	s.changing.Lock()
	defer s.changing.Unlock()
	key, err := s.repo.Key(ctx)
	if err != nil {
		return Status{}, err
	}
	if key == "" {
		return s.withAutoRefresh(ctx, Status{State: StateNone})
	}
	evt := s.changed(ChangedEvent{Removed: true, ChangedBy: actorID(ctx)}, s.now())
	if err := s.repo.DeleteKey(ctx, evt); err != nil {
		return Status{}, err
	}
	return s.withAutoRefresh(ctx, Status{State: StateNone})
}

// SetAutoRefresh turns on or off fetching the next key from the license portal (ADR 0216). It needs instance:write,
// the same as pasting a key.
func (s *Service) SetAutoRefresh(ctx context.Context, on bool) (Status, error) {
	if err := s.require(ctx, permissions.InstanceWrite); err != nil {
		return Status{}, err
	}
	s.changing.Lock()
	defer s.changing.Unlock()
	now := s.now()
	actor := actorID(ctx)
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicAutoRefreshChanged, Payload: AutoRefreshChangedEvent{Enabled: on, ChangedBy: actor, ChangedAt: now.UTC()}}
	if err := s.repo.SetAutoRefresh(ctx, on, actor, now, evt); err != nil {
		return Status{}, err
	}
	st, err := s.status(ctx)
	if err != nil {
		return Status{}, err
	}
	st.AutoRefresh = on
	return st, nil
}

func (s *Service) changed(e ChangedEvent, at time.Time) eventbus.OutboxEvent {
	e.ChangedAt = at.UTC()
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicChanged, Payload: e}
}

func actorID(ctx context.Context) string {
	a, _ := identity.ActorFromCtx(ctx)
	return a.ID
}
