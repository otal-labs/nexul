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

// maxNameChars keeps a token's name from filling the notice that quotes it.
const maxNameChars = 40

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
	// Blocked says why it can no longer be approved; it can still be dismissed.
	Blocked string `json:"blocked,omitempty"`
	// SettingsRevision names the settings this was read beside; an approval sends it back.
	SettingsRevision string `json:"settings_revision"`
}

func (p Proposal) view(beside Settings, blocked string) *ProposalView {
	c := p.Changes
	return &ProposalView{
		ID: p.ID, Enabled: c.Enabled, Endpoint: c.Endpoint, Region: c.Region, Bucket: c.Bucket, Prefix: c.Prefix,
		AccessKeyID: c.AccessKeyID, SecretReference: c.SecretAccessKey, Keep: c.Keep,
		ProposedBy: p.ProposedBy, TokenName: p.TokenName, ProposedAt: p.ProposedAt, Blocked: blocked, SettingsRevision: beside.revision(),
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
	errNotAsShown    = fmt.Errorf("%w: what would be saved is not what the card shows; dismiss this and have it proposed again", apperrs.ErrConflict)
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
	made := Proposal{ID: ids.New(), Changes: p.as(next), ProposedBy: identity.ActorID(ctx), ProposedAt: s.cfg.Now().UTC()}
	if s.cfg.Token != nil {
		made.TokenID, made.TokenName = s.cfg.Token(ctx)
		made.TokenName = shownName(made.TokenName)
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

// CheckReference refuses a key in the clear.
func CheckReference(secret *string) error {
	if kind, _ := secretref.Parse(strings.TrimSpace(deref(secret))); deref(secret) != "" && kind == secretref.Literal {
		return errPlainKey
	}
	return nil
}

// checkProposed refuses a key in the clear, and text that could read on the card as something it is not.
func checkProposed(p Patch) error {
	if err := CheckReference(p.SecretAccessKey); err != nil {
		return err
	}
	fields := []struct {
		name  string
		value *string
	}{
		{"endpoint", p.Endpoint}, {"region", p.Region}, {"bucket", p.Bucket}, {"prefix", p.Prefix}, {"access_key_id", p.AccessKeyID},
	}
	for _, f := range fields {
		if !readable(deref(f.value)) {
			return fmt.Errorf("%w: %s takes plain ASCII, at most %d characters", apperrs.ErrInvalid, f.name, maxProposedChars)
		}
	}
	if !readable(deref(p.SecretAccessKey)) {
		return fmt.Errorf("%w: secret_access_key takes plain ASCII, at most %d characters; name a 1Password vault or item with other letters by its ID", apperrs.ErrInvalid, maxProposedChars)
	}
	if strings.Contains(deref(p.Endpoint), "%") {
		return fmt.Errorf("%w: endpoint takes no %%; write the host as it is", apperrs.ErrInvalid)
	}
	return nil
}

func readable(v string) bool {
	return len(v) <= maxProposedChars && !strings.ContainsFunc(v, func(r rune) bool { return r < ' ' || r > '~' })
}

// shownName makes a token's name safe to quote: an MCP client picks its own, so it may hold anything.
func shownName(raw string) string {
	name := []rune(strings.Map(func(r rune) rune {
		if r != '\'' && (unicode.Is(unicode.Quotation_Mark, r) || r >= '\u2032' && r <= '\u2037') {
			return '\''
		}
		if !unicode.IsPrint(r) || unicode.In(r, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector) {
			return -1
		}
		return r
	}, raw))
	if len(name) > maxNameChars {
		name = append(name[:maxNameChars-1], '\u2026')
	}
	return string(name)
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

// blocked says why p can no longer be approved: a proposal reaches no further than its proposer's own access.
func (s *Service) blocked(ctx context.Context, p Proposal) (string, error) {
	if s.cfg.Gate != nil {
		held, err := s.cfg.Gate.PersonHolds(ctx, p.ProposedBy, permissions.InstanceWrite)
		if err != nil {
			return "", err
		}
		if !held {
			return "the person whose token proposed this may no longer change the instance's settings", nil
		}
	}
	if s.cfg.TokenRevoked == nil {
		return "", nil
	}
	revoked, err := s.cfg.TokenRevoked(ctx, p.ProposedBy, p.TokenID)
	if err != nil || !revoked {
		return "", err
	}
	return "the token that proposed this was revoked", nil
}

func (s *Service) proposalChanged(ctx context.Context, p Proposal, state ProposalState) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicProposalChanged, Payload: ProposalChangedEvent{
		ProposalID: p.ID, State: state, ProposedBy: p.ProposedBy, TokenID: p.TokenID, TokenName: p.TokenName, ProposedAt: p.ProposedAt,
		ChangedBy: identity.ActorID(ctx), ChangedAt: s.cfg.Now().UTC(),
	}}
}
