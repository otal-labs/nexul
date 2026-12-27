package backups

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/secretref"
)

// ProposalState is what became of a proposal; only a waiting one is kept.
type ProposalState string

// The states of a proposal.
const (
	ProposalWaiting   ProposalState = "waiting"
	ProposalApproved  ProposalState = "approved"
	ProposalDismissed ProposalState = "dismissed"
)

// maxProposedChars keeps each proposed value short enough to be read in full on the card.
const maxProposedChars = 500

// Proposal is a change to the settings that does nothing until a person approves it (ADR 0607).
type Proposal struct {
	ID string
	// Changes hold a secret reference where a person's own save may hold a key.
	Changes    Patch
	ProposedBy string
	TokenID    string
	TokenName  string
	ProposedAt time.Time
}

// ProposalView is the waiting proposal as the card and MCP clients read it; a field it leaves out stays as it is.
type ProposalView struct {
	ID              string    `json:"id"`
	Enabled         *bool     `json:"enabled,omitempty"`
	Endpoint        *string   `json:"endpoint,omitempty"`
	Region          *string   `json:"region,omitempty"`
	Bucket          *string   `json:"bucket,omitempty"`
	Prefix          *string   `json:"prefix,omitempty"`
	AccessKeyID     *string   `json:"access_key_id,omitempty"`
	SecretReference *string   `json:"secret_reference,omitempty"`
	Keep            *int      `json:"keep,omitempty"`
	ProposedBy      string    `json:"proposed_by"`
	TokenName       string    `json:"token_name,omitempty"`
	ProposedAt      time.Time `json:"proposed_at"`
	// SettingsRevision names the settings this was read beside; an approval sends it back.
	SettingsRevision string `json:"settings_revision"`
}

func (p Proposal) view(beside Settings) *ProposalView {
	c := p.Changes
	return &ProposalView{
		ID: p.ID, Enabled: c.Enabled, Endpoint: c.Endpoint, Region: c.Region, Bucket: c.Bucket, Prefix: c.Prefix,
		AccessKeyID: c.AccessKeyID, SecretReference: c.SecretAccessKey, Keep: c.Keep,
		ProposedBy: p.ProposedBy, TokenName: p.TokenName, ProposedAt: p.ProposedAt, SettingsRevision: beside.revision(),
	}
}

// revision leaves the secret key out: whoever reads the digest could test a guess at the key against it.
func (s Settings) revision() string {
	s.SecretAccessKey = ""
	s.Keep, s.UpdatedAt = s.Kept(), time.Unix(s.UpdatedAt.Unix(), 0).UTC()
	sum := sha256.Sum256(fmt.Appendf(nil, "%+v", s))
	return hex.EncodeToString(sum[:16])
}

// shown is what the person approving had in front of them.
type shown struct {
	proposalID string
	revision   string
}

// checks are the ones a person's own form runs before it can be confirmed, so an approval runs them here.
func (c change) checks() []string {
	if c.approves == nil {
		return nil
	}
	return []string{CheckWrite, CheckRead, CheckDelete}
}

// ErrDecideOnOwnDevice refuses deciding a proposal to anything but a person's own session.
var ErrDecideOnOwnDevice = fmt.Errorf("%w: approve or dismiss proposed backup settings in the web app, signed in as yourself; a token, an agent's sign-in or viewing as someone can't", apperrs.ErrForbidden)

var (
	errPlainKey = fmt.Errorf("%w: secret_access_key takes a secret reference, such as op://vault/item/field, never the key: what is proposed is stored and shown. "+
		"Nothing was kept of what you sent; put the key in the secrets manager and make a new one if this one was real", apperrs.ErrInvalid)
	errProposalMoved = fmt.Errorf("%w: the proposal or the settings changed since you opened them, so nothing was done; read them again", apperrs.ErrConflict)
)

// Propose keeps p as the one change waiting for a person; it needs instance:write and saves, dials and resolves nothing.
func (s *Service) Propose(ctx context.Context, p Patch) (View, error) {
	if err := s.require(ctx, permissions.InstanceWrite); err != nil {
		return View{}, err
	}
	if strings.TrimSpace(deref(p.SecretAccessKey)) == "" {
		p.SecretAccessKey = nil
	}
	if err := checkProposed(p); err != nil {
		return View{}, err
	}
	s.listing.Lock()
	defer s.listing.Unlock()
	cur, err := s.cfg.Repo.Settings(ctx)
	if err != nil {
		return View{}, err
	}
	next, err := apply(cur, p)
	if err != nil {
		return View{}, err
	}
	if next == cur {
		return View{}, fmt.Errorf("%w: the backup settings are like this already", apperrs.ErrInvalid)
	}
	made := Proposal{ID: ids.New(), Changes: p.as(next), ProposedBy: actorID(ctx), ProposedAt: s.cfg.Now().UTC()}
	if s.cfg.Token != nil {
		made.TokenID, made.TokenName = s.cfg.Token(ctx)
	}
	waiting, err := s.cfg.Repo.Proposal(ctx)
	if err != nil {
		return View{}, err
	}
	if waiting != nil && waiting.repeats(made) {
		return s.view(ctx, cur)
	}
	if err := s.cfg.Repo.Propose(ctx, made, s.proposalChanged(ctx, made, ProposalWaiting)); err != nil {
		return View{}, err
	}
	return s.view(ctx, cur)
}

// checkProposed refuses a key in the clear, and text the card could not show as it is.
func checkProposed(p Patch) error {
	if p.SecretAccessKey != nil {
		if kind, _ := secretref.Parse(strings.TrimSpace(*p.SecretAccessKey)); kind == secretref.Literal {
			return errPlainKey
		}
	}
	fields := []struct {
		name  string
		value *string
	}{
		{"endpoint", p.Endpoint}, {"region", p.Region}, {"bucket", p.Bucket}, {"prefix", p.Prefix},
		{"access_key_id", p.AccessKeyID}, {"secret_access_key", p.SecretAccessKey},
	}
	for _, f := range fields {
		v := deref(f.value)
		if utf8.RuneCountInString(v) > maxProposedChars {
			return fmt.Errorf("%w: %s is at most %d characters", apperrs.ErrInvalid, f.name, maxProposedChars)
		}
		if strings.ContainsFunc(v, func(r rune) bool { return unicode.In(r, unicode.Cc, unicode.Cf) }) {
			return fmt.Errorf("%w: %s holds a character that does not show, so a person could not see what they approve", apperrs.ErrInvalid, f.name)
		}
	}
	if strings.ContainsFunc(deref(p.Endpoint), func(r rune) bool { return r > unicode.MaxASCII }) {
		return fmt.Errorf("%w: endpoint takes plain ASCII; write an international host name in its xn-- form", apperrs.ErrInvalid)
	}
	return nil
}

// as is p with each field it sets as next holds it, so the card shows exactly what an approval saves.
func (p Patch) as(next Settings) Patch {
	return Patch{
		Enabled: valueIf(p.Enabled, next.Enabled), Endpoint: valueIf(p.Endpoint, next.Endpoint), Region: valueIf(p.Region, next.Region),
		Bucket: valueIf(p.Bucket, next.Bucket), Prefix: valueIf(p.Prefix, next.Prefix), AccessKeyID: valueIf(p.AccessKeyID, next.AccessKeyID),
		SecretAccessKey: valueIf(p.SecretAccessKey, next.SecretAccessKey), Keep: valueIf(p.Keep, next.Keep),
	}
}

func valueIf[T any](sent *T, v T) *T {
	if sent == nil {
		return nil
	}
	return &v
}

// repeats reports whether o is the same call again, such as a retry, which must not turn the open card stale.
func (p Proposal) repeats(o Proposal) bool {
	return p.ProposedBy == o.ProposedBy && p.TokenID == o.TokenID && p.Changes.text() == o.Changes.text()
}

func (p Patch) text() string {
	b, _ := json.Marshal(p) //nolint:errcheck // strings, a bool and a number always encode
	return string(b)
}

// Approve saves the proposal as Update would, unless it or the settings are no longer what the person was shown; it needs instance:write.
func (s *Service) Approve(own identity.OwnDevice, id, revision string) (View, error) {
	ctx := own.Context()
	if err := s.require(ctx, permissions.InstanceWrite); err != nil {
		return View{}, err
	}
	return s.change(ctx, change{approves: &shown{proposalID: id, revision: revision}})
}

// Dismiss drops the waiting proposal; it needs instance:write.
func (s *Service) Dismiss(own identity.OwnDevice, id string) (View, error) {
	ctx := own.Context()
	if err := s.require(ctx, permissions.InstanceWrite); err != nil {
		return View{}, err
	}
	s.listing.Lock()
	defer s.listing.Unlock()
	cur, err := s.cfg.Repo.Settings(ctx)
	if err != nil {
		return View{}, err
	}
	// Whatever the settings are now, dropping the proposal leaves them alone.
	waiting, err := s.waiting(ctx, cur, shown{proposalID: id, revision: cur.revision()})
	if err != nil {
		return View{}, err
	}
	if err := s.cfg.Repo.Dismiss(ctx, s.proposalChanged(ctx, *waiting, ProposalDismissed)); err != nil {
		return View{}, err
	}
	return s.view(ctx, cur)
}

// waiting is the proposal a person was shown beside cur; the caller holds listing.
func (s *Service) waiting(ctx context.Context, cur Settings, saw shown) (*Proposal, error) {
	p, err := s.cfg.Repo.Proposal(ctx)
	if err != nil {
		return nil, err
	}
	if p == nil || p.ID != saw.proposalID || cur.revision() != saw.revision {
		return nil, errProposalMoved
	}
	return p, nil
}

func (s *Service) proposalChanged(ctx context.Context, p Proposal, state ProposalState) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicProposalChanged, Payload: ProposalChangedEvent{
		ProposalID: p.ID, State: state, ProposedBy: p.ProposedBy, TokenID: p.TokenID, TokenName: p.TokenName, ProposedAt: p.ProposedAt,
		ChangedBy: actorID(ctx), ChangedAt: s.cfg.Now().UTC(),
	}}
}
