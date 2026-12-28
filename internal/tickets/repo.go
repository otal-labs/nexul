package tickets

import (
	"context"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/platform/colors"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/meaning"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

// SearchResult is one ranked hit; Search fills Ticket with the ticket it loaded to check the caller may read it.
type SearchResult struct {
	ID     string
	Title  string
	Rank   float64
	Ticket *Ticket `json:"-"`
}

// Column is one of a project's status columns.
type Column struct {
	ID   string
	Name string
}

// StatusStore is workspace's status columns, used to validate transitions without importing workspace (ADR 0017).
type StatusStore interface {
	// Columns is the project's status columns in board order, the only statuses its tickets may hold.
	Columns(ctx context.Context, projectID string) ([]Column, error)
	// FirstStatus is the project's first column in board order, backlog first; "" when it has none.
	FirstStatus(ctx context.Context, projectID string) (string, error)
	// Name is the status column's name, which a status change shows instead of its id.
	Name(ctx context.Context, id string) (string, error)
}

// UserLogins resolves a user id to the member login tickets store for people, without importing auth (ADR 0017).
type UserLogins interface {
	LoginForUserID(ctx context.Context, userID string) (string, error)
}

// TicketTypes is workspace's ticket types, read for a type's name and body template without importing workspace (ADR 0017).
type TicketTypes interface {
	BodyTemplate(ctx context.Context, typeID string) (string, error)
	// DoneChecklist is the type's definition of done, copied into each new ticket of the type.
	DoneChecklist(ctx context.Context, typeID string) ([]string, error)
	TypeName(ctx context.Context, typeID string) (string, error)
	// TypeProject is the project a type belongs to; a ticket takes only its own project's.
	TypeProject(ctx context.Context, typeID string) (string, error)
	// FirstType is the project's first ticket type in display order; "" when it has none.
	FirstType(ctx context.Context, projectID string) (string, error)
}

// Unblocked is a ticket a change left waiting on no open blocker.
type Unblocked struct {
	TicketID  string
	ProjectID string
}

// UnblockedEvents builds the events for the tickets a change unblocks, called inside the change's transaction.
type UnblockedEvents func([]Unblocked) []eventbus.OutboxEvent

// LinkRepo persists found-in and blocked-by links; writes carry outbox events.
type LinkRepo interface {
	// ListLinkEnds returns the links a ticket holds and the links other tickets hold against it.
	ListLinkEnds(ctx context.Context, id string) (from, to []LinkEnd, err error)
	// BlockerIDs returns the ids a ticket is directly blocked by, for the cycle walk.
	BlockerIDs(ctx context.Context, id string) ([]string, error)
	// SameWorkspace reports whether two projects belong to one workspace.
	SameWorkspace(ctx context.Context, projectA, projectB string) (bool, error)
	// CreateWithLinks inserts a ticket and the links it holds in one transaction, so a bug is never stored without its found-in.
	CreateWithLinks(ctx context.Context, t *Ticket, links []TicketLink, evts ...eventbus.OutboxEvent) error
	// PutLink inserts a link; a found_in or parent link replaces the one of its kind the ticket already holds.
	PutLink(ctx context.Context, link TicketLink, changes []Change, evts ...eventbus.OutboxEvent) error
	// DeleteLink returns false when no such link existed; a found_in link is matched by ticket alone.
	DeleteLink(ctx context.Context, link TicketLink, unblocked UnblockedEvents, changes []Change, evts ...eventbus.OutboxEvent) (bool, error)
	// UnclearedBlockers maps each blocked ticket id to its blockers neither finished nor in a done-stage status, both
	// ends in projects scope keeps.
	UnclearedBlockers(ctx context.Context, scope TicketScope) (map[string][]LinkedTicket, error)
	// UnclearedBlockersOf is UnclearedBlockers for the tickets ids names only.
	UnclearedBlockersOf(ctx context.Context, ids []string) (map[string][]LinkedTicket, error)
	// SubProgress maps each parent scope keeps to its sub-tickets' progress, counting only children in its own project.
	SubProgress(ctx context.Context, scope TicketScope) (map[string]SubProgress, error)
}

// Repo is the consumer-side persistence contract for tickets; mutations carry outbox events and the field changes they
// make, written in the same transaction and pruned past KeptChanges; a change goes in only when the write itself did.
type Repo interface {
	LinkRepo
	HistoryRepo
	// Create also writes the ticket's created change, by ActorOf(ctx), and its description as version 1.
	Create(ctx context.Context, t *Ticket, evts ...eventbus.OutboxEvent) error
	GetByID(ctx context.Context, id string) (*Ticket, error)
	// ListHeads reads many tickets in one statement without body, labels or people's accounts; a missing id is left out.
	ListHeads(ctx context.Context, ids []string) ([]*Ticket, error)
	// ListByKey finds every ticket whose key is PREFIX-NUMBER, in any workspace (ADR 0089).
	ListByKey(ctx context.Context, prefix string, number int) ([]KeyMatch, error)
	List(ctx context.Context) ([]*Ticket, error)
	ListByDoc(ctx context.Context, docID string) ([]*Ticket, error)
	// StrangerWritten names which of ids a stranger wrote: mailed in, sent through a public form, imported, synced from GitHub, opened by error tracking, or filed from a chat message no person wrote.
	StrangerWritten(ctx context.Context, ids []string) (map[string]bool, error)
	// OpenFeedbackTicket is the id of docID's oldest ticket in projectID labelled FeedbackLabel and not in a done-stage
	// column, "" for none.
	OpenFeedbackTicket(ctx context.Context, projectID, docID string) (string, error)
	ListByProject(ctx context.Context, projectID string) ([]*Ticket, error)
	// ProjectsOf maps each of ids naming a ticket to its project; an unknown id is left out.
	ProjectsOf(ctx context.Context, ids []string) (map[string]string, error)
	// ListByProjectWithoutBody is ListByProject with every body empty and never read from storage.
	ListByProjectWithoutBody(ctx context.Context, projectID string) ([]*Ticket, error)
	// ListOpenByProject is ListByProjectWithoutBody without the tickets in a done-stage column.
	ListOpenByProject(ctx context.Context, projectID string) ([]*Ticket, error)
	// Page reads one window of the tickets f and scope keep, oldest first or by relevance with a query, and how many
	// they keep in all; bodies stay unread and empty unless f asks for them.
	Page(ctx context.Context, f TicketFilter, scope TicketScope, w paging.Window) ([]*Ticket, int, error)
	// LaneCounts counts the tickets f and scope keep for f.WaitingOn's lanes by reason, f.Lane aside (ADR 0241).
	LaneCounts(ctx context.Context, f TicketFilter, scope TicketScope) (map[LaneReason]int, error)
	// LaneDetails reads why each of ids is in login's lane, in one statement.
	LaneDetails(ctx context.Context, login string, ids []string) (map[string]LaneDetail, error)
	// UpdateStatus appends the ticket to the end of the new status's manual order, not its old position.
	UpdateStatus(ctx context.Context, id string, status Status, unblocked UnblockedEvents, changes []Change, evts ...eventbus.OutboxEvent) error
	// UpdateType changes a ticket's type id in place; the ticket keeps its identity.
	UpdateType(ctx context.Context, id, typeID string, changes []Change, evts ...eventbus.OutboxEvent) error
	// UpdatePerson sets the ticket's developer or tester, enqueueing evts in the same transaction; nobody clears it.
	UpdatePerson(ctx context.Context, id string, role Role, p Person, changes []Change, evts ...eventbus.OutboxEvent) error
	// UpdateDueOn sets the ticket's due date, enqueueing evts in the same transaction; empty clears it.
	UpdateDueOn(ctx context.Context, id, dueOn string, changes []Change, evts ...eventbus.OutboxEvent) error
	// UpdatePriority sets the ticket's priority, enqueueing evts in the same transaction; PriorityNone clears it.
	UpdatePriority(ctx context.Context, id string, p Priority, changes []Change, evts ...eventbus.OutboxEvent) error
	// TakeClaim sets the ticket's claim under claimID unless another live at now holds it, which is apperrs.ErrConflict.
	TakeClaim(ctx context.Context, id, claimID string, c Claim, now time.Time, evts ...eventbus.OutboxEvent) error
	// RenewClaim moves the lease of the claim claimID names and by holds to until; anything else is apperrs.ErrConflict.
	RenewClaim(ctx context.Context, id, claimID, by string, until time.Time, evts ...eventbus.OutboxEvent) error
	// ReleaseClaim drops the ticket's claim, reporting false when it held none.
	ReleaseClaim(ctx context.Context, id string, evts ...eventbus.OutboxEvent) (bool, error)
	// LapseClaims ends every claim due by now and writes the events lapsed builds for those tickets, in one transaction.
	LapseClaims(ctx context.Context, now time.Time, lapsed func([]*Ticket) []eventbus.OutboxEvent) (int, error)
	// NextClaimDeadline is when the next live claim lapses; ok is false when none is live.
	NextClaimDeadline(ctx context.Context) (at time.Time, ok bool, err error)
	// ListDue reads the tickets of workspaceID that scope keeps and that are due from..to inclusive, by due date then id.
	ListDue(ctx context.Context, workspaceID, from, to string, scope TicketScope) ([]*Ticket, error)
	// UpdateTicket edits a ticket's title and body in place, keeping its identity; the ticket must exist. A nil title or
	// body keeps the stored one, whatever landed since the caller's read. A non-nil credit, which takes a body, also writes a description version, unless the newest holds the body, and prunes past KeptDescriptionVersions.
	// UpdateTicket refuses with ErrConflict, inside its write, when guard finds the ticket moved on from what the save was built on.
	UpdateTicket(ctx context.Context, id string, title, body *string, guard SaveGuard, changes []Change, credit *Credit, events SavedEvents) error
	// UpdateDoc sets the ticket's source doc; empty clears it. The ticket must exist.
	UpdateDoc(ctx context.Context, id, docID string, changes []Change, evts ...eventbus.OutboxEvent) error
	// SetPosition orders a ticket within its current (status, category) pair (ADR 0002), enqueueing the event moved builds
	// from where the write found the ticket.
	SetPosition(ctx context.Context, id string, position int, at time.Time, moved func(Cell) eventbus.OutboxEvent) error
	// SetNeighbours puts a ticket right after one ticket of its pair, or right before another when the first has left it, and
	// moves no other ticket out of its order. With neither there, the ticket goes to the end.
	SetNeighbours(ctx context.Context, id string, next Neighbours, at time.Time, moved func(Cell) eventbus.OutboxEvent) error
	// AddLabel attaches a cross-cutting tag, enqueueing evts with it; a duplicate is a no-op that enqueues nothing.
	AddLabel(ctx context.Context, id, label string, changes []Change, evts ...eventbus.OutboxEvent) error
	// RemoveLabel detaches a tag, enqueueing evts with it; a missing label is a no-op that enqueues nothing.
	RemoveLabel(ctx context.Context, id, label string, changes []Change, evts ...eventbus.OutboxEvent) error
	// ListLabelNames returns the distinct labels on the tickets scope keeps, sorted.
	ListLabelNames(ctx context.Context, scope TicketScope) ([]string, error)
	// ListLabels returns a ticket's labels.
	ListLabels(ctx context.Context, id string) ([]string, error)
	// SetLabelColor works even for a label no ticket has used yet, with no separate registration step.
	SetLabelColor(ctx context.Context, projectID, label string, color colors.Color, evts ...eventbus.OutboxEvent) error
	// LabelColors batches lookups in one query for the board, which renders many labels per screen.
	LabelColors(ctx context.Context, projectID string, labels []string) (map[string]colors.Color, error)
	// ColoredLabels returns every label with a color in a project, including ones no ticket carries.
	ColoredLabels(ctx context.Context, projectID string) ([]string, error)
	// DeleteUnusedLabel removes a label's color unless a ticket in the project carries the label, reporting whether it did; evts are written only if so.
	DeleteUnusedLabel(ctx context.Context, projectID, label string, evts ...eventbus.OutboxEvent) (bool, error)
	Delete(ctx context.Context, id string, unblocked UnblockedEvents, evts ...eventbus.OutboxEvent) error
	// Search returns the best limit tickets scope keeps, by words, in workspaceID or, when it is empty, in every workspace.
	Search(ctx context.Context, scope TicketScope, workspaceID, query string, limit int) ([]SearchResult, error)
	// SearchPRLinks returns the newest limit pull requests linked to workspaceID's tickets scope keeps whose title holds needle.
	SearchPRLinks(ctx context.Context, scope TicketScope, workspaceID, needle string, limit int) ([]PRLinkHit, error)
	// CloseTo returns the ids of the tickets f and scope keep that are nearest in meaning to near and hold none of
	// f.Query's words, the closest first.
	CloseTo(ctx context.Context, f TicketFilter, scope TicketScope, near *meaning.Query) ([]string, error)
	LinkPR(ctx context.Context, id string, ref PRRef, state PRState) error
	// UnlinkPR removes a PR's link; a link that is not there is a no-op.
	UnlinkPR(ctx context.Context, id string, ref PRRef) error
	ListPRLinks(ctx context.Context, id string) ([]PRLink, error)
	// ListPRLinksBatch is the dev-status batch endpoint's data source, keyed by ticket id.
	ListPRLinksBatch(ctx context.Context, ids []string) (map[string][]PRLink, error)
	// MarkPRState returns the ids of tickets affected by the PR identity, for the completion fan-out (ADR 0021).
	MarkPRState(ctx context.Context, owner, repo string, number int, state PRState) ([]string, error)
	// ListIDsByPR returns the ids of the tickets linked to one PR.
	ListIDsByPR(ctx context.Context, owner, repo string, number int) ([]string, error)
	// SetFinishedAt returns false if already set, keeping ticket.finished exactly-once; unblocked's events go with it.
	SetFinishedAt(ctx context.Context, id string, at time.Time, unblocked UnblockedEvents, changes []Change, evts ...eventbus.OutboxEvent) (bool, error)
	// ClearFinishedAt returns false if the ticket was not finished; changes are written only when it was.
	ClearFinishedAt(ctx context.Context, id string, changes []Change) (bool, error)
	LinkBranch(ctx context.Context, id string, link BranchLink) error
	// UnlinkBranch removes a branch's link; a link that is not there is a no-op.
	UnlinkBranch(ctx context.Context, id string, link BranchLink) error
	ListBranchLinks(ctx context.Context, id string) ([]BranchLink, error)
}

// SavedEvents builds a save's events from the title and body as the write stored them, inside the write; nil enqueues none.
type SavedEvents func(title, body string) []eventbus.OutboxEvent

// SaveGuard is what a title and body save was built on; the zero value checks nothing.
type SaveGuard struct {
	// ReadAt is the updated_at the caller read: a save after it refuses the write (ADR 0269).
	ReadAt time.Time
	// Revision is the revision the caller read: any other refuses the write, so it also sees a save made in the read's own
	// second (ADR 0351). Zero skips the check.
	Revision int
	// Body is the stored body edits were applied to: any other body refuses the write, so the edits apply again to it.
	Body *string
}

// Unchanged refuses with a conflict once current moved on from the updated_at or the revision the caller read.
func (g SaveGuard) Unchanged(current *Ticket) error {
	if !g.ReadAt.IsZero() && current.UpdatedAt.Unix() > g.ReadAt.Unix() {
		return fmt.Errorf("%w: saved at %s, after the %s you read; read it again and reapply your change",
			apperrs.ErrConflict, current.UpdatedAt.UTC().Format(time.RFC3339), g.ReadAt.UTC().Format(time.RFC3339))
	}
	if g.Revision != 0 && g.Revision != current.Revision {
		return fmt.Errorf("%w: the ticket is at revision %d, not the %d you read; read it again and reapply your change",
			apperrs.ErrConflict, current.Revision, g.Revision)
	}
	return nil
}
