package memories

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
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
)

// Proposal states: open until a person accepts or dismisses it; an open one past its expiry counts as gone.
const (
	ProposalOpen      = "open"
	ProposalAccepted  = "accepted"
	ProposalDismissed = "dismissed"
)

const (
	// MaxOpenProposals caps a project's open proposals, so a run that keeps failing cannot flood the people who decide.
	MaxOpenProposals = 5
	// ProposalLifetime is how long a proposal waits for a person before it expires unread.
	ProposalLifetime = 14 * 24 * time.Hour
	// MaxProposalBodyChars keeps a lesson a short note, measured as the markdown proposed.
	MaxProposalBodyChars = 2_000
	// MaxProposalTitleChars keeps a proposed title a title.
	MaxProposalTitleChars = 120
	// MaxEvidenceChars caps the quoted log lines, errors or review text shown beside a proposal.
	MaxEvidenceChars = 4_000
)

// ErrProposalCap is returned when a project already holds MaxOpenProposals open proposals.
var ErrProposalCap = fmt.Errorf("%w: this project already has %d open memory proposals; a person accepts or dismisses one on the Memories page first", apperrs.ErrConflict, MaxOpenProposals)

// Proposal is a memory drafted from a failure's ticket that no run reads until a person accepts it (ADR 0238). Body is
// the exact markdown the memory would get; Evidence is quoted material shown beside it and never copied into a memory.
type Proposal struct {
	ID          string     `json:"id"`
	WorkspaceID string     `json:"workspace_id"`
	ProjectID   string     `json:"project_id"`
	TicketID    string     `json:"ticket_id"`
	TicketKey   string     `json:"ticket_key"`
	Title       string     `json:"title"`
	WhenToUse   string     `json:"when_to_use"`
	Body        string     `json:"body"`
	Evidence    string     `json:"evidence"`
	State       string     `json:"state"`
	MemoryID    string     `json:"memory_id,omitempty"`
	ProposedBy  string     `json:"proposed_by"`
	ProposedVia string     `json:"proposed_via,omitempty"`
	ProposedAt  time.Time  `json:"proposed_at"`
	ExpiresAt   time.Time  `json:"expires_at"`
	DecidedBy   string     `json:"decided_by,omitempty"`
	DecidedAt   *time.Time `json:"decided_at,omitempty"`
}

// ProposalInput is what a proposal is made from; TicketID takes a ticket's id or key.
type ProposalInput struct {
	ProjectID string
	TicketID  string
	Title     string
	WhenToUse string
	Body      string
	Evidence  string
}

// ProposalText is a person's edit at accept time; an empty field keeps the proposal's own.
type ProposalText struct {
	Title     string `json:"title"`
	WhenToUse string `json:"when_to_use"`
	Body      string `json:"body"`
}

// TicketInfo is what a proposal keeps of the failure's ticket.
type TicketInfo struct {
	ID        string
	Key       string
	ProjectID string
}

// TicketLookup resolves a ticket by id or key among those the caller may read (ADR 0017: memories never imports tickets).
type TicketLookup interface {
	ResolveTicket(ctx context.Context, idOrKey string) (TicketInfo, error)
}

// ProposalRepo stores memory proposals.
type ProposalRepo interface {
	// InsertProposal stores p unless its project already has maxOpen open ones (ErrProposalCap) or its ticket already
	// has a proposal (ErrConflict); the count and the insert share one transaction.
	InsertProposal(ctx context.Context, p *Proposal, maxOpen int, evts ...eventbus.OutboxEvent) error
	GetProposal(ctx context.Context, id string) (*Proposal, error)
	// ListOpenProposals returns a project's open proposals not yet expired at now, oldest first.
	ListOpenProposals(ctx context.Context, projectID string, now time.Time) ([]*Proposal, error)
	// AcceptProposal marks an open proposal accepted and creates m in one transaction; ErrConflict once it is no longer open.
	AcceptProposal(ctx context.Context, id string, m *Memory, decidedAt time.Time, evts ...eventbus.OutboxEvent) error
	// DismissProposal marks an open proposal dismissed; ErrConflict once it is no longer open.
	DismissProposal(ctx context.Context, id, decidedBy string, decidedAt time.Time, evts ...eventbus.OutboxEvent) error
}

// SetTicketLookup wires the ticket reads a proposal's failure resolves through.
func (s *Service) SetTicketLookup(t TicketLookup) { s.tickets = t }

// Propose saves a lesson drawn from a failure's ticket as a proposal, never as a memory: it needs memories:write in the
// project and the ticket to be one of the project's that the caller may read. One proposal per ticket, ever.
func (s *Service) Propose(ctx context.Context, in ProposalInput, via string) (*Proposal, error) {
	in.ProjectID, in.TicketID, in.Title = strings.TrimSpace(in.ProjectID), strings.TrimSpace(in.TicketID), strings.TrimSpace(in.Title)
	in.Body, in.Evidence = strings.TrimSpace(in.Body), strings.TrimSpace(in.Evidence)
	if err := checkProposal(in); err != nil {
		return nil, err
	}
	actor, ok := identity.ActorFromCtx(ctx)
	if !ok || actor.ID == "" {
		return nil, fmt.Errorf("%w: an authenticated user is required", apperrs.ErrUnauthorized)
	}
	if err := s.mayInProject(ctx, in.ProjectID, permissions.MemoriesWrite); err != nil {
		return nil, err
	}
	workspaceID, err := s.workspaceOf(ctx, in.ProjectID)
	if err != nil {
		return nil, err
	}
	if s.tickets == nil {
		return nil, fmt.Errorf("propose memory: no ticket lookup wired")
	}
	ticket, err := s.tickets.ResolveTicket(ctx, in.TicketID)
	if err != nil {
		return nil, fmt.Errorf("proposed_from_ticket %s: %w", in.TicketID, err)
	}
	if ticket.ProjectID != in.ProjectID {
		return nil, fmt.Errorf("%w: ticket %s is in another project; a proposal comes from a ticket of the memory's own project", apperrs.ErrInvalid, ticket.Key)
	}
	if _, err := richtext.Normalize(in.Body); err != nil {
		return nil, fmt.Errorf("%w: body is not valid document content", apperrs.ErrInvalid)
	}
	now := s.now().UTC()
	p := &Proposal{
		ID: ids.New(), WorkspaceID: workspaceID, ProjectID: in.ProjectID, TicketID: ticket.ID, TicketKey: ticket.Key,
		Title: in.Title, WhenToUse: capWhenToUse(in.WhenToUse), Body: in.Body, Evidence: in.Evidence, State: ProposalOpen,
		ProposedBy: actor.ID, ProposedVia: via, ProposedAt: now, ExpiresAt: now.Add(ProposalLifetime),
	}
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicProposed, Payload: toProposalEvent(p, actor.ID, via, now)}
	err = s.repo.InsertProposal(ctx, p, MaxOpenProposals, evt)
	if errors.Is(err, ErrProposalCap) {
		return nil, ErrProposalCap
	}
	if errors.Is(err, apperrs.ErrConflict) {
		return nil, fmt.Errorf("%w: ticket %s already has a memory proposal; each failure is proposed once", apperrs.ErrConflict, ticket.Key)
	}
	if err != nil {
		return nil, fmt.Errorf("propose memory: %w", err)
	}
	return p, nil
}

func checkProposal(in ProposalInput) error {
	switch {
	case in.ProjectID == "":
		return fmt.Errorf("%w: project id is required; a memory belongs to one project", apperrs.ErrInvalid)
	case in.TicketID == "":
		return fmt.Errorf("%w: a proposal names the ticket of the failure it comes from", apperrs.ErrInvalid)
	case in.Title == "":
		return fmt.Errorf("%w: title is required", apperrs.ErrInvalid)
	case utf8.RuneCountInString(in.Title) > MaxProposalTitleChars:
		return fmt.Errorf("%w: a proposal's title is at most %d characters", apperrs.ErrInvalid, MaxProposalTitleChars)
	case in.Body == "":
		return fmt.Errorf("%w: body is required: the lesson in a few lines", apperrs.ErrInvalid)
	case utf8.RuneCountInString(in.Body) > MaxProposalBodyChars:
		return fmt.Errorf("%w: a proposal's body is at most %d characters; keep the lesson to a few lines", apperrs.ErrInvalid, MaxProposalBodyChars)
	case utf8.RuneCountInString(in.Evidence) > MaxEvidenceChars:
		return fmt.Errorf("%w: evidence is at most %d characters; quote only the lines the lesson rests on", apperrs.ErrInvalid, MaxEvidenceChars)
	}
	return checkVisible(in.Title, in.WhenToUse, in.Body)
}

// checkVisible refuses format characters (tags, bidirectional controls, zero-width): a browser draws them as nothing
// while a model reads them, so a person accepting the text would not see all of what agents would be told.
func checkVisible(texts ...string) error {
	for _, t := range texts {
		if i := strings.IndexFunc(t, func(r rune) bool { return unicode.Is(unicode.Cf, r) }); i >= 0 {
			r, _ := utf8.DecodeRuneInString(t[i:])
			return fmt.Errorf("%w: the text holds an invisible character (U+%04X); a memory's title, when-to-use line and lesson must show everything agents will read", apperrs.ErrInvalid, r)
		}
	}
	return nil
}

// ListProposals returns a project's open, unexpired proposals; deciding them needs memories:write, so seeing them does too.
func (s *Service) ListProposals(ctx context.Context, projectID string) ([]*Proposal, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, fmt.Errorf("%w: project id is required", apperrs.ErrInvalid)
	}
	if err := s.mayInProject(ctx, projectID, permissions.MemoriesWrite); err != nil {
		return nil, err
	}
	ps, err := s.repo.ListOpenProposals(ctx, projectID, s.now().UTC())
	if err != nil {
		return nil, fmt.Errorf("list memory proposals for project %s: %w", projectID, err)
	}
	// A proposal is text no person accepted: beside the people who decide, only the one who proposed it reads it.
	if !readsDrafts(ctx) {
		ps = slices.DeleteFunc(ps, func(p *Proposal) bool { return !wrote(ctx, p.ProposedBy) })
	}
	return ps, nil
}

// GetProposal returns one proposal in any state; requires memories:write on its project.
func (s *Service) GetProposal(ctx context.Context, id string) (*Proposal, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	p, err := s.repo.GetProposal(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get memory proposal %s: %w", id, err)
	}
	if err := s.mayInProject(ctx, p.ProjectID, permissions.MemoriesWrite); err != nil {
		return nil, err
	}
	return p, nil
}

// A token, an agent's sign-in or a view-as would let whoever holds it, a run included, write a live memory.
var errAcceptProposalOnOwnDevice = fmt.Errorf("%w: accept a memory proposal in the web or phone app, signed in as yourself; a token, an agent's sign-in or viewing as someone can't", apperrs.ErrForbidden)

// AcceptProposal turns an open proposal into an ordinary memory, never always included, with a person's edits applied.
// Only a person in the web app accepts: MCP, any token, an agent's sign-in and viewing as someone are refused.
func (s *Service) AcceptProposal(own identity.OwnDevice, id string, edit ProposalText, via string) (*Memory, error) {
	ctx := own.Context()
	actor, ok := identity.ActorFromCtx(ctx)
	if !ok || actor.ID == "" {
		return nil, fmt.Errorf("%w: an authenticated user is required", apperrs.ErrUnauthorized)
	}
	p, err := s.openProposal(ctx, id)
	if err != nil {
		return nil, err
	}
	title := cmp.Or(strings.TrimSpace(edit.Title), p.Title)
	whenToUse := cmp.Or(edit.WhenToUse, p.WhenToUse)
	lesson := cmp.Or(strings.TrimSpace(edit.Body), p.Body)
	if utf8.RuneCountInString(title) > MaxProposalTitleChars {
		return nil, fmt.Errorf("%w: a memory proposal's title is at most %d characters", apperrs.ErrInvalid, MaxProposalTitleChars)
	}
	if err := checkVisible(title, whenToUse, lesson); err != nil {
		return nil, err
	}
	body, err := richtext.Normalize(lesson)
	if err != nil {
		return nil, fmt.Errorf("%w: body is not valid document content", apperrs.ErrInvalid)
	}
	now := s.now().UTC()
	m := &Memory{
		ID: ids.New(), WorkspaceID: p.WorkspaceID, ProjectID: p.ProjectID, Title: title,
		WhenToUse: capWhenToUse(whenToUse), Body: body, Version: 1,
		CreatedBy: actor.ID, CreatedAt: now, UpdatedBy: actor.ID, UpdatedAt: now,
	}
	m.Publish, m.MayPublish = s.publishes(ctx, p.ProjectID, "", via)
	p.MemoryID = m.ID
	evts := []eventbus.OutboxEvent{
		{ID: ids.New(), Topic: TopicCreated, Payload: CreatedEvent{Memory: savedRef(m), AuthorID: actor.ID}},
		{ID: ids.New(), Topic: TopicProposalAccepted, Payload: toProposalEvent(p, actor.ID, "", now)},
	}
	if err := s.repo.AcceptProposal(ctx, p.ID, m, now, evts...); err != nil {
		return nil, fmt.Errorf("accept memory proposal %s: %w", id, err)
	}
	return m, nil
}

// DismissProposal closes an open proposal without a memory; requires memories:write on its project.
func (s *Service) DismissProposal(ctx context.Context, id string) error {
	actor, ok := identity.ActorFromCtx(ctx)
	if !ok || actor.ID == "" {
		return fmt.Errorf("%w: an authenticated user is required", apperrs.ErrUnauthorized)
	}
	p, err := s.openProposal(ctx, id)
	if err != nil {
		return err
	}
	now := s.now().UTC()
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicProposalDismissed, Payload: toProposalEvent(p, actor.ID, "", now)}
	if err := s.repo.DismissProposal(ctx, p.ID, actor.ID, now, evt); err != nil {
		return fmt.Errorf("dismiss memory proposal %s: %w", id, err)
	}
	return nil
}

// openProposal loads a proposal a person may still decide: memories:write on its project, open and not expired.
func (s *Service) openProposal(ctx context.Context, id string) (*Proposal, error) {
	p, err := s.GetProposal(ctx, id)
	if err != nil {
		return nil, err
	}
	if p.State != ProposalOpen {
		return nil, fmt.Errorf("%w: this proposal was already %s", apperrs.ErrConflict, p.State)
	}
	if !s.now().Before(p.ExpiresAt) {
		return nil, fmt.Errorf("%w: this proposal expired; ask for a new one from a later failure", apperrs.ErrConflict)
	}
	return p, nil
}

func toProposalEvent(p *Proposal, authorID, via string, at time.Time) ProposalEvent {
	return ProposalEvent{
		ProposalID: p.ID, WorkspaceID: p.WorkspaceID, ProjectID: p.ProjectID, TicketID: p.TicketID, Title: p.Title,
		MemoryID: p.MemoryID, AuthorID: authorID, AuthorVia: via, At: at,
	}
}
