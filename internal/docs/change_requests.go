package docs

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/otal-labs/nexul/internal/docs/richtext"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/textedit"
)

// Change request states: open until a person accepts or declines it (ADR 0279).
const (
	ChangeOpen     = "open"
	ChangeAccepted = "accepted"
	ChangeDeclined = "declined"
)

const (
	// MaxOpenChangeRequests caps a doc's open change requests, so a run that keeps proposing cannot bury its reviewers.
	MaxOpenChangeRequests = 10
	// MaxChangeEdits and MaxChangeBytes bound one request's edits, find and replace text together.
	MaxChangeEdits = 50
	MaxChangeBytes = 200_000
	// MaxOpenByProposer caps one person's open requests across a workspace, so their agent cannot flood every doc's watchers.
	MaxOpenByProposer = 30
)

// ErrChangeCap is returned when a doc already holds MaxOpenChangeRequests open change requests.
var ErrChangeCap = fmt.Errorf("%w: this doc already has %d open change requests; a person accepts or declines one in the web or phone app first", apperrs.ErrConflict, MaxOpenChangeRequests)

// ErrProposerCap is returned when the proposer already holds MaxOpenByProposer open change requests in the workspace.
var ErrProposerCap = fmt.Errorf("%w: you already have %d open change requests in this workspace; wait until people accept or decline some", apperrs.ErrConflict, MaxOpenByProposer)

// ChangeRequest is a proposed edit to a doc, doc_update's find/replace pairs against its markdown, that changes nothing
// until a person accepts it. Edits are a stranger's or an agent's text until then, so only a reviewer reads them.
type ChangeRequest struct {
	ID          string          `json:"id"`
	DocID       string          `json:"doc_id"`
	Edits       []textedit.Edit `json:"edits,omitempty"`
	BaseVersion int             `json:"base_version"`
	State       string          `json:"state"`
	ProposedBy  string          `json:"proposed_by"`
	ProposedVia string          `json:"proposed_via"`
	ProposedAt  time.Time       `json:"proposed_at"`
	DecidedBy   string          `json:"decided_by,omitempty"`
	DecidedAt   *time.Time      `json:"decided_at,omitempty"`
	// Version is the doc version an accept saved.
	Version int `json:"version,omitempty"`
	// After is the doc's markdown with the edits applied to the live text; Stale says why they no longer apply instead.
	After string `json:"after,omitempty"`
	Stale string `json:"stale,omitempty"`
}

// ChangeRequests is a doc's open change requests as one person sees them: everyone who reads the doc sees how many,
// and only a reviewer, a person in the web app who may write the doc, sees them with the live text they change.
type ChangeRequests struct {
	Open      int              `json:"open"`
	CanDecide bool             `json:"can_decide"`
	Current   string           `json:"current,omitempty"`
	Items     []*ChangeRequest `json:"items"`
}

// ChangeAcceptance is the open change request a save applies, against the doc version its edits were checked on.
type ChangeAcceptance struct {
	RequestID string
	AtVersion int
	DecidedBy string
	DecidedAt time.Time
	// ProposedBy and ProposedVia credit the version to whoever wrote the edits, before the person who accepted them.
	ProposedBy  string
	ProposedVia string
}

// ChangeRequestRepo persists a doc's change requests; deleting the doc deletes them, and an accept rides Repo.Update.
type ChangeRequestRepo interface {
	// InsertChangeRequest stores c unless its doc already holds maxOpen open ones (ErrChangeCap) or its proposer holds
	// maxByProposer in the doc's workspace (ErrProposerCap), counted in the insert's transaction.
	InsertChangeRequest(ctx context.Context, c *ChangeRequest, maxOpen, maxByProposer int, evts ...eventbus.OutboxEvent) error
	GetChangeRequest(ctx context.Context, id string) (*ChangeRequest, error)
	// ListOpenChangeRequests returns a doc's open change requests, oldest first.
	ListOpenChangeRequests(ctx context.Context, docID string) ([]*ChangeRequest, error)
	CountOpenChangeRequests(ctx context.Context, docID string) (int, error)
	// DeclineChangeRequest marks an open change request declined; ErrConflict once it is no longer open.
	DeclineChangeRequest(ctx context.Context, id, decidedBy string, at time.Time, evts ...eventbus.OutboxEvent) error
}

// ReviewRequired reports whether a save to the doc by the caller must be a change request instead: its folder requires
// review and the caller is not a person in their own web session.
func (s *Service) ReviewRequired(ctx context.Context, docID string) (bool, error) {
	if ownSession(ctx) {
		return false, nil
	}
	d, err := s.repo.GetByID(ctx, docID)
	if err != nil {
		return false, fmt.Errorf("doc %s: %w", docID, err)
	}
	return s.folderReviews(ctx, d.FolderID)
}

func (s *Service) folderReviews(ctx context.Context, folderID string) (bool, error) {
	f, err := s.repo.GetFolder(ctx, folderID)
	// A folder that is gone requires nothing; every live doc sits in one (ADR 0096).
	if errors.Is(err, apperrs.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("folder %s: %w", folderID, err)
	}
	return f.ReviewRequired, nil
}

// requireReviewed refuses a save that skips review: an agent's or token's write to a doc whose folder requires review.
func (s *Service) requireReviewed(ctx context.Context, d *Doc) error {
	if ownSession(ctx) {
		return nil
	}
	review, err := s.folderReviews(ctx, d.FolderID)
	if err != nil || !review {
		return err
	}
	return fmt.Errorf("%w: doc %s is in a folder that requires review; send the change as edits, which a person accepts in the web or phone app (doc_update propose, or POST /api/docs/%s/change-requests)", apperrs.ErrForbidden, d.ID, d.ID)
}

// RefuseLiveEdit refuses opening the doc's shared editor to a caller whose save requireReviewed would refuse.
func (s *Service) RefuseLiveEdit(ctx context.Context, docID string) error {
	d, err := s.repo.GetByID(ctx, docID)
	if err != nil {
		return fmt.Errorf("doc %s: %w", docID, err)
	}
	return s.requireReviewed(ctx, d)
}

// requireCreateReviewed refuses a new doc in a folder that requires review to anything but a person in their own web
// session, or an agent could replace a reviewed doc with a same-titled one.
func (s *Service) requireCreateReviewed(ctx context.Context, folderID string) error {
	if ownSession(ctx) {
		return nil
	}
	review, err := s.folderReviews(ctx, folderID)
	if err != nil || !review {
		return err
	}
	return fmt.Errorf("%w: this folder requires review, so only a person in the web app creates docs in it; propose changes to an existing doc instead (doc_update propose), or ask a person to create it", apperrs.ErrForbidden)
}

// requireMoveReviewed refuses carrying docs between folders when either side requires review, to anything but a person
// in their own web session: out of one an agent's next edit would save live, and into one its text would sit unreviewed.
func (s *Service) requireMoveReviewed(ctx context.Context, to string, from ...string) error {
	if ownSession(ctx) {
		return nil
	}
	for _, id := range append(from, to) {
		review, err := s.folderReviews(ctx, id)
		if err != nil {
			return err
		}
		if review {
			return fmt.Errorf("%w: this would carry a doc into or out of a folder that requires review, which only a person in the web app does; ask a person to do it there, or propose changes to a doc already in that folder (doc_update propose)", apperrs.ErrForbidden)
		}
	}
	return nil
}

// ProposeChange saves edits to a doc as an open change request, leaving the doc as it is. It needs the doc's read bit
// and docs:thread, the right to talk about it, so doc rules decide who may propose; the edits must apply now.
func (s *Service) ProposeChange(ctx context.Context, docID string, edits []textedit.Edit) (*ChangeRequest, error) {
	actor, err := requireActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := checkEdits(edits); err != nil {
		return nil, err
	}
	d, err := s.Get(ctx, docID)
	if err != nil {
		return nil, err
	}
	if err := s.require(ctx, d.ID, permissions.DocsThread); err != nil {
		return nil, err
	}
	if _, err := applyTo(d, edits); err != nil {
		return nil, fmt.Errorf("%w: %w", apperrs.ErrInvalid, err)
	}
	now := s.now().UTC()
	c := &ChangeRequest{
		ID: ids.New(), DocID: d.ID, Edits: edits, BaseVersion: d.Version, State: ChangeOpen,
		ProposedBy: actor, ProposedVia: viaOf(ctx), ProposedAt: now,
	}
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicChangeProposed, Payload: changeEvent(d, c, actor)}
	err = s.repo.InsertChangeRequest(ctx, c, MaxOpenChangeRequests, MaxOpenByProposer, evt)
	if errors.Is(err, ErrChangeCap) || errors.Is(err, ErrProposerCap) {
		return nil, err
	}
	if err != nil {
		return nil, fmt.Errorf("propose change to doc %s: %w", d.ID, err)
	}
	return c, nil
}

func checkEdits(edits []textedit.Edit) error {
	if len(edits) == 0 {
		return fmt.Errorf("%w: a change request needs edits: find and replace pairs against the doc's markdown", apperrs.ErrInvalid)
	}
	if len(edits) > MaxChangeEdits {
		return fmt.Errorf("%w: a change request holds at most %d edits", apperrs.ErrInvalid, MaxChangeEdits)
	}
	size := 0
	for _, e := range edits {
		size += len(e.Find) + len(e.Replace)
		// A browser draws a format character as nothing, so the reviewer would not see all of what they accept.
		if i := strings.IndexFunc(e.Find+e.Replace, func(r rune) bool { return unicode.Is(unicode.Cf, r) }); i >= 0 {
			r, _ := utf8.DecodeRuneInString((e.Find + e.Replace)[i:])
			return fmt.Errorf("%w: the edits hold an invisible character (U+%04X); a change request shows the reviewer everything it changes", apperrs.ErrInvalid, r)
		}
	}
	if size > MaxChangeBytes {
		return fmt.Errorf("%w: a change request's edits are at most %d bytes", apperrs.ErrInvalid, MaxChangeBytes)
	}
	return nil
}

// applyTo is the doc's markdown with edits applied, or why they no longer apply once.
func applyTo(d *Doc, edits []textedit.Edit) (string, error) {
	md, err := richtext.ToMarkdown(d.Body)
	if err != nil {
		return "", fmt.Errorf("render doc %s: %w", d.ID, err)
	}
	return textedit.Apply(md, edits)
}

// ChangeRequestsOf returns the doc's open change requests: their count to anyone who reads the doc, and to a reviewer
// each one with the markdown it would make, or why it is stale.
func (s *Service) ChangeRequestsOf(ctx context.Context, docID string) (*ChangeRequests, error) {
	d, err := s.Get(ctx, docID)
	if err != nil {
		return nil, err
	}
	cs, err := s.repo.ListOpenChangeRequests(ctx, d.ID)
	if err != nil {
		return nil, fmt.Errorf("change requests of doc %s: %w", d.ID, err)
	}
	out := &ChangeRequests{Open: len(cs), Items: []*ChangeRequest{}}
	if !ownSession(ctx) || !s.can(ctx, d.ID, permissions.DocsWrite) {
		return out, nil
	}
	out.CanDecide = true
	// Every open doc asks for this, and Current is only what a request is compared with.
	if len(cs) == 0 {
		return out, nil
	}
	if out.Current, err = richtext.ToMarkdown(d.Body); err != nil {
		return nil, fmt.Errorf("render doc %s: %w", d.ID, err)
	}
	for _, c := range cs {
		after, err := textedit.Apply(out.Current, c.Edits)
		c.After = after
		if err != nil {
			c.Stale = err.Error()
		}
	}
	out.Items = cs
	return out, nil
}

// OpenChangeCount is how many change requests wait on a doc the caller already read.
func (s *Service) OpenChangeCount(ctx context.Context, docID string) (int, error) {
	n, err := s.repo.CountOpenChangeRequests(ctx, docID)
	if err != nil {
		return 0, fmt.Errorf("count change requests of doc %s: %w", docID, err)
	}
	return n, nil
}

// AcceptChange applies an open change request's edits to the live text as an ordinary save, a version Restore undoes.
// Only a person in the web app with docs:write on the doc accepts; a stale request is refused and nothing is saved.
func (s *Service) AcceptChange(own identity.OwnDevice, docID, id string) (*Doc, error) {
	ctx := own.Context()
	c, d, err := s.decidable(ctx, docID, id)
	if err != nil {
		return nil, err
	}
	if d.Locked {
		return nil, errLocked(d.ID)
	}
	body, err := applyTo(d, c.Edits)
	if err != nil {
		return nil, fmt.Errorf("%w: this change request is stale, the doc changed under it: %w; decline it and ask for a new one", apperrs.ErrConflict, err)
	}
	c.State = ChangeAccepted
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicChangeAccepted, Payload: changeEvent(d, c, actorID(ctx))}
	accepting := &ChangeAcceptance{
		RequestID: c.ID, AtVersion: d.Version, DecidedBy: actorID(ctx), DecidedAt: s.now().UTC(), ProposedBy: c.ProposedBy, ProposedVia: c.ProposedVia,
	}
	return s.update(ctx, d.ID, nil, &body, saveOpts{accepting: accepting, events: []eventbus.OutboxEvent{evt}})
}

// DeclineChange closes an open change request without touching the doc; the same person accepting could decline it.
func (s *Service) DeclineChange(own identity.OwnDevice, docID, id string) error {
	ctx := own.Context()
	c, d, err := s.decidable(ctx, docID, id)
	if err != nil {
		return err
	}
	c.State = ChangeDeclined
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicChangeDeclined, Payload: changeEvent(d, c, actorID(ctx))}
	if err := s.repo.DeclineChangeRequest(ctx, c.ID, actorID(ctx), s.now().UTC(), evt); err != nil {
		return fmt.Errorf("decline change request %s: %w", c.ID, err)
	}
	return nil
}

var errDecideChangeOnOwnDevice = fmt.Errorf("%w: accept or decline a change request in the web or phone app, signed in as yourself; a token, an agent's sign-in or viewing as someone can't", apperrs.ErrForbidden)

// decidable loads an open change request of docID that the caller may decide: a person in their own web session, never
// a run or token, holding docs:write on that doc, a doc rule's deny included.
func (s *Service) decidable(ctx context.Context, docID, id string) (*ChangeRequest, *Doc, error) {
	d, err := s.Get(ctx, docID)
	if err != nil {
		return nil, nil, err
	}
	if err := s.require(ctx, d.ID, permissions.DocsWrite); err != nil {
		return nil, nil, err
	}
	c, err := s.repo.GetChangeRequest(ctx, strings.TrimSpace(id))
	if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		return nil, nil, fmt.Errorf("get change request %s: %w", id, err)
	}
	if err != nil || c.DocID != d.ID {
		return nil, nil, fmt.Errorf("%w: change request %s on doc %s", apperrs.ErrNotFound, id, d.ID)
	}
	if c.State != ChangeOpen {
		return nil, nil, fmt.Errorf("%w: this change request was already %s", apperrs.ErrConflict, c.State)
	}
	return c, d, nil
}

func changeEvent(d *Doc, c *ChangeRequest, actor string) ChangeRequestEvent {
	return ChangeRequestEvent{Doc: docRef(d), ChangeRequestID: c.ID, State: c.State, ProposedBy: c.ProposedBy, ActorID: actor}
}
