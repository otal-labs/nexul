package plays

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// Bounds on how many runs may go on one goal's pieces at once.
const (
	DefaultGoalParallel = 2
	MaxGoalParallel     = 10
)

// Why a goal piece's queued run is held, beside the queue's own reasons.
const (
	ReasonBlocked   = "blocked"
	ReasonGoalLimit = "goal at its limit"
)

// GoalTopics are the ticket changes that may free or claim a goal's next piece; HandleSlotsFreed is subscribed to each.
var GoalTopics = []string{"ticket.unblocked", "ticket.developer_changed", "ticket.link_created", "ticket.link_deleted", "ticket.claim_released", "ticket.claim_expired", "ticket.status_changed"}

// GoalApproval is a person's approval to run a split goal's pieces (ADR 0344).
type GoalApproval struct {
	GoalID      string    `json:"goal_id"`
	PlayID      string    `json:"play_id"`
	MaxParallel int       `json:"max_parallel"`
	ApprovedBy  string    `json:"approved_by"`
	ApprovedAt  time.Time `json:"approved_at"`
}

// GoalPieceState is where a piece's run stands; empty while nothing has run and nothing waits.
type GoalPieceState string

const (
	GoalPieceQueued  GoalPieceState = "queued"
	GoalPieceRunning GoalPieceState = "running"
	GoalPieceWaiting GoalPieceState = "waiting"
	GoalPieceFailed  GoalPieceState = "failed"
	GoalPieceDone    GoalPieceState = "done"
)

// GoalPiece is one sub-ticket of a goal with its run.
type GoalPiece struct {
	TicketID string         `json:"ticket_id"`
	State    GoalPieceState `json:"state"`
	// AgreedBy is who agreed to run it next, on their own computer; empty while nobody has.
	AgreedBy string `json:"agreed_by"`
	// Developer is the only person who may agree, when it has one.
	Developer   string `json:"developer"`
	TrailID     string `json:"trail_id,omitempty"`
	QueueItemID string `json:"queue_item_id,omitempty"`
	Reason      string `json:"reason,omitempty"`
	// PausedBy are the pieces it waits on whose run failed or stands on a question.
	PausedBy   []string `json:"paused_by,omitempty"`
	Blocked    bool     `json:"blocked"`
	TicketDone bool     `json:"ticket_done"`
}

// GoalRuns is a goal's approval, nil while nobody approved it, and its pieces.
type GoalRuns struct {
	Approval *GoalApproval `json:"approval"`
	// OptedIn is whether the caller has a standing yes to the approved play on pieces they are the developer of.
	OptedIn bool        `json:"opted_in"`
	Pieces  []GoalPiece `json:"pieces"`
}

// GoalPieceRow is a piece as the store reads it: whose yes stands (AgreedBy), who gave one for it and the run that yes
// was spent on, its newest run, its waiting one, and what blocks it.
type GoalPieceRow struct {
	TicketID, Developer              string
	Done, GoalDone                   bool
	AgreedBy, GiverID, ItemID        string
	TrailID, TrailPlayID, StarterID  string
	TrailState                       TrailState
	QueueItemID, QueuePlayID, Reason string
	QueuePersonID                    string
	BlockedBy                        []string
}

// DueGoalPiece is a piece whose run may be queued now, on the one person who agreed to it.
type DueGoalPiece struct {
	TicketID, ProjectID, GoalID, PlayID, PlayLabel, WorkspaceID, PersonID string
	// Standing is a run from the person's standing opt-in, which no press stands behind.
	Standing bool
	// OnPiece is a yes given on the piece itself, after reading it, not in an approval's bulk tick.
	OnPiece bool
}

// GoalAgreement is one person's yes to running one piece with one play.
type GoalAgreement struct {
	TicketID, GoalID, PlayID, PersonID string
	OnPiece                            bool
	At                                 time.Time
}

// QueuedGoalPiece is what the front of the queue asks of a piece's run.
type QueuedGoalPiece struct {
	MaxParallel, Going      int
	Standing, Done, Blocked bool
	GoalDone                bool
}

// GoalRepo persists the approvals of split goals and who agreed to run which piece (ADR 0344).
type GoalRepo interface {
	// Approval is the goal's approval, ErrNotFound while it has none.
	Approval(ctx context.Context, goalID string) (*GoalApproval, error)
	Pieces(ctx context.Context, goalID string) ([]GoalPieceRow, error)
	// Approve saves the approval, ends every yes to another play, and saves what agreed answers for the pieces as they
	// stand inside the write.
	Approve(ctx context.Context, a *GoalApproval, agreed func([]GoalPieceRow) []GoalAgreement, evts ...eventbus.OutboxEvent) error
	// Withdraw deletes the approval with every agreement under it and returns the runs still queued for the goal.
	Withdraw(ctx context.Context, goalID string, evts ...eventbus.OutboxEvent) ([]*QueueItem, error)
	// Agree saves the yes when check passes on the piece as it stands inside the write, under an approval of the same play;
	// ErrConflict when that is gone.
	Agree(ctx context.Context, a GoalAgreement, check func(GoalPieceRow) error, evts ...eventbus.OutboxEvent) error
	// Refuse ends personID's yes to the piece and keeps their standing one off it.
	Refuse(ctx context.Context, goalID, ticketID, personID string, evts ...eventbus.OutboxEvent) error
	OptedIn(ctx context.Context, userID, playID string) (bool, error)
	// SetOptIn returns, when switching off, the runs the standing yes queued that have not started, whose yes ends with it.
	SetOptIn(ctx context.Context, userID, playID string, on bool, at time.Time, evts ...eventbus.OutboxEvent) ([]*QueueItem, error)
	// GoalsOfDeveloper are the goals approved with playID that have a piece userID is the developer of.
	GoalsOfDeveloper(ctx context.Context, userID, playID string) ([]GoalChangedEvent, error)
	Due(ctx context.Context) ([]DueGoalPiece, error)
	// WithoutYes are the queued runs whose yes, or whose goal's approval, has ended.
	WithoutYes(ctx context.Context) ([]*QueueItem, error)
	// Enqueue queues it for d and spends d's agreement on it, unless d stopped being due meanwhile; false then.
	Enqueue(ctx context.Context, it *QueueItem, d DueGoalPiece, evts ...eventbus.OutboxEvent) (bool, error)
	// Queued reads the piece behind a queued run, ErrNotFound once no approval, or no yes, stands behind it.
	Queued(ctx context.Context, itemID, ticketID string) (*QueuedGoalPiece, error)
}

// GoalChangedEvent is the play.goal_updated payload.
type GoalChangedEvent struct {
	GoalID      string `json:"goal_id"`
	ProjectID   string `json:"project_id"`
	WorkspaceID string `json:"workspace_id"`
}

var (
	errApproveGoalOnDevice = fmt.Errorf("%w: a person approves a goal's pieces for running, in Nexul's web app, signed in as themselves", apperrs.ErrForbidden)
	errGoalDone            = fmt.Errorf("%w: the goal is done; move it back to a column of open work first", apperrs.ErrConflict)
	errAgreePieceOnDevice  = fmt.Errorf("%w: only a person agrees to spend their own computer and tokens, in Nexul's web app, signed in as themselves", apperrs.ErrForbidden)
)

// goal reads goalID as the caller, who must read its project.
func (r *Runner) goal(ctx context.Context, goalID string) (tgt target, workspaceID string, err error) {
	if r.goals == nil || r.queue == nil {
		return target{}, "", fmt.Errorf("%w: goal runs are not available on this server", apperrs.ErrNotFound)
	}
	goalID = strings.TrimSpace(goalID)
	if goalID == "" {
		return target{}, "", fmt.Errorf("%w: goal id is required", apperrs.ErrInvalid)
	}
	if _, workspaceID, err = r.queueTarget(ctx, TargetTicket, goalID); err != nil {
		return target{}, "", err
	}
	tgt, err = r.readTarget(ctx, TargetTicket, goalID)
	return tgt, workspaceID, err
}

// GoalRuns reads a split goal's approval and where each piece's run stands. A run of a play the caller can't see is left
// out, as its trail is.
func (r *Runner) GoalRuns(ctx context.Context, goalID string) (*GoalRuns, error) {
	goalID = strings.TrimSpace(goalID)
	_, workspaceID, err := r.goal(ctx, goalID)
	if err != nil {
		return nil, err
	}
	out := &GoalRuns{Pieces: []GoalPiece{}}
	out.Approval, err = r.goals.Approval(ctx, goalID)
	if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		return nil, err
	}
	rows, err := r.goals.Pieces(ctx, goalID)
	if err != nil {
		return nil, err
	}
	playIDs := make([]string, 0, 2*len(rows))
	for _, p := range rows {
		playIDs = append(playIDs, p.TrailPlayID, p.QueuePlayID)
	}
	slices.Sort(playIDs)
	sees, err := playsWith(ctx, r.perm, identity.ActorID(ctx), workspaceID, permissions.PlaysRead, slices.Compact(playIDs))
	if err != nil {
		return nil, err
	}
	out.Pieces = goalPieces(rows, func(playID, starterID string) bool {
		return sees[playID] || starterID != "" && starterID == identity.ActorID(ctx)
	})
	if out.Approval != nil {
		if out.OptedIn, err = r.goals.OptedIn(ctx, identity.ActorID(ctx), out.Approval.PlayID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func goalPieces(rows []GoalPieceRow, sees func(playID, starterID string) bool) []GoalPiece {
	out := make([]GoalPiece, 0, len(rows))
	stuck := map[string]bool{}
	for _, row := range rows {
		p := GoalPiece{TicketID: row.TicketID, Developer: row.Developer, Blocked: len(row.BlockedBy) > 0, TicketDone: row.Done, AgreedBy: row.AgreedBy}
		if row.TrailID != "" && sees(row.TrailPlayID, row.StarterID) {
			p.State, p.TrailID = pieceState(row.TrailState), row.TrailID
		}
		if row.QueueItemID != "" && sees(row.QueuePlayID, row.QueuePersonID) {
			p.State, p.QueueItemID, p.Reason, p.AgreedBy = GoalPieceQueued, row.QueueItemID, row.Reason, row.QueuePersonID
		}
		stuck[row.TicketID] = !row.Done && (p.State == GoalPieceFailed || p.State == GoalPieceWaiting)
		out = append(out, p)
	}
	for i, row := range rows {
		for _, id := range row.BlockedBy {
			if stuck[id] {
				out[i].PausedBy = append(out[i].PausedBy, id)
			}
		}
	}
	return out
}

func pieceState(s TrailState) GoalPieceState {
	switch s {
	case TrailStarting, TrailRunning:
		return GoalPieceRunning
	case TrailWaiting:
		return GoalPieceWaiting
	case TrailDone:
		return GoalPieceDone
	}
	return GoalPieceFailed
}

// GoalApprovalInput is what a person approves: the play its pieces run, how many at once, and whether they agree to run
// the ones that are theirs to run.
type GoalApprovalInput struct {
	PlayID      string `json:"play_id"`
	MaxParallel int    `json:"max_parallel"`
	// Mine agrees, for the caller alone, to every open piece they are the developer of or that has none.
	Mine bool `json:"mine"`
}

// ApproveGoal lets the runs of a split goal's pieces be queued as each comes free, or changes an approval's play and
// limit. It starts nothing on anyone else: a piece runs only for a person who agreed to it (ADR 0344).
func (r *Runner) ApproveGoal(own identity.OwnDevice, goalID string, in GoalApprovalInput) (*GoalRuns, error) {
	ctx := own.Context()
	goalID = strings.TrimSpace(goalID)
	tgt, workspaceID, err := r.goal(ctx, goalID)
	if err != nil {
		return nil, err
	}
	if err := r.requireGoalWrite(ctx, workspaceID, tgt.projectID); err != nil {
		return nil, err
	}
	if in.MaxParallel == 0 {
		in.MaxParallel = DefaultGoalParallel
	}
	if in.MaxParallel < 1 || in.MaxParallel > MaxGoalParallel {
		return nil, fmt.Errorf("%w: max_parallel must be 1 to %d", apperrs.ErrInvalid, MaxGoalParallel)
	}
	if _, err := r.goalPlay(ctx, in.PlayID, tgt.projectID); err != nil {
		return nil, err
	}
	rows, err := r.goals.Pieces(ctx, goalID)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("%w: this ticket has no sub-tickets to run; split it first", apperrs.ErrInvalid)
	}
	if rows[0].GoalDone {
		return nil, errGoalDone
	}
	a := &GoalApproval{GoalID: goalID, PlayID: in.PlayID, MaxParallel: in.MaxParallel, ApprovedBy: identity.ActorID(ctx), ApprovedAt: r.now().UTC()}
	agreed := func([]GoalPieceRow) []GoalAgreement { return nil }
	if in.Mine {
		if agreed, err = r.agreedByApprover(ctx, a, rows); err != nil {
			return nil, err
		}
	}
	if err := r.goals.Approve(ctx, a, agreed, goalEvent(goalID, tgt.projectID, workspaceID)); err != nil {
		return nil, err
	}
	r.Kick()
	return r.GoalRuns(ctx, goalID)
}

// agreedByApprover is the approver's own yes to every open piece that is theirs to run, never anyone else's. It leaves out
// a piece a stranger wrote, which takes a yes on the piece itself.
func (r *Runner) agreedByApprover(ctx context.Context, a *GoalApproval, rows []GoalPieceRow) (func([]GoalPieceRow) []GoalAgreement, error) {
	ours := map[string]bool{}
	for _, p := range rows {
		f, err := r.facts.Facts(ctx, TargetTicket, p.TicketID)
		if err != nil {
			return nil, fmt.Errorf("get ticket %s: %w", p.TicketID, err)
		}
		ours[p.TicketID] = !f.Stranger
	}
	return func(now []GoalPieceRow) []GoalAgreement {
		var out []GoalAgreement
		for _, p := range now {
			if ours[p.TicketID] && p.freeFor(a.ApprovedBy) == nil {
				out = append(out, GoalAgreement{TicketID: p.TicketID, GoalID: a.GoalID, PlayID: a.PlayID, PersonID: a.ApprovedBy, At: a.ApprovedAt})
			}
		}
		return out
	}, nil
}

// WithdrawGoal takes a goal's approval back with every agreement under it, and cancels the runs still queued for its
// pieces. A run already going goes on; its starter stops it.
func (r *Runner) WithdrawGoal(ctx context.Context, goalID string) (*GoalRuns, error) {
	goalID = strings.TrimSpace(goalID)
	tgt, workspaceID, err := r.goal(ctx, goalID)
	if err != nil {
		return nil, err
	}
	if err := r.requireGoalWrite(ctx, workspaceID, tgt.projectID); err != nil {
		return nil, err
	}
	queued, err := r.goals.Withdraw(ctx, goalID, goalEvent(goalID, tgt.projectID, workspaceID))
	if err != nil {
		return nil, err
	}
	for _, it := range queued {
		r.logDecide(ctx, it, QueueQueued, QueueCancelled, "the goal's approval was withdrawn")
	}
	r.Kick()
	return r.GoalRuns(ctx, goalID)
}

// AgreeToPiece is the caller's yes to running one piece on their own computer once it is free; it starts one run. A piece
// with a developer takes only that person's yes.
func (r *Runner) AgreeToPiece(own identity.OwnDevice, goalID, ticketID string) (*GoalRuns, error) {
	ctx := own.Context()
	a, p, evt, err := r.goalPiece(ctx, goalID, ticketID)
	if err != nil {
		return nil, err
	}
	tgt, err := r.readTarget(ctx, TargetTicket, p.TicketID)
	if err != nil {
		return nil, err
	}
	if _, err := r.goalPlay(ctx, a.PlayID, tgt.projectID); err != nil {
		return nil, err
	}
	yes := GoalAgreement{TicketID: p.TicketID, GoalID: a.GoalID, PlayID: a.PlayID, PersonID: identity.ActorID(ctx), OnPiece: true, At: r.now().UTC()}
	if err := r.goals.Agree(ctx, yes, func(p GoalPieceRow) error { return p.freeFor(yes.PersonID) }, evt); err != nil {
		return nil, err
	}
	r.Kick()
	return r.GoalRuns(ctx, a.GoalID)
}

// freeFor refuses a piece that needs no run or is another person's to run.
func (p GoalPieceRow) freeFor(personID string) error {
	if p.GoalDone {
		return errGoalDone
	}
	if p.Done {
		return fmt.Errorf("%w: this piece is done", apperrs.ErrConflict)
	}
	if p.QueueItemID != "" || p.TrailState.Active() {
		return fmt.Errorf("%w: a run is already queued or going on this piece", apperrs.ErrConflict)
	}
	if p.Developer != "" && p.Developer != personID {
		return fmt.Errorf("%w: only this piece's developer agrees to run it", apperrs.ErrForbidden)
	}
	if p.AgreedBy != "" && p.AgreedBy != personID {
		return fmt.Errorf("%w: someone else already agreed to run this piece", apperrs.ErrConflict)
	}
	return nil
}

// WithdrawPiece takes the caller's yes to one piece back, their standing opt-in's included, and cancels its queued run.
func (r *Runner) WithdrawPiece(ctx context.Context, goalID, ticketID string) (*GoalRuns, error) {
	a, p, evt, err := r.goalPiece(ctx, goalID, ticketID)
	if err != nil {
		return nil, err
	}
	person := identity.ActorID(ctx)
	if p.QueueItemID != "" && p.QueueItemID == p.ItemID && p.GiverID == person {
		if _, err := r.CancelQueued(ctx, p.QueueItemID); err != nil {
			return nil, err
		}
		return r.GoalRuns(ctx, a.GoalID)
	}
	if person == "" || p.AgreedBy != person && p.GiverID != person {
		return nil, fmt.Errorf("%w: you have not agreed to run this piece", apperrs.ErrConflict)
	}
	if err := r.goals.Refuse(ctx, a.GoalID, p.TicketID, person, evt); err != nil {
		return nil, err
	}
	return r.GoalRuns(ctx, a.GoalID)
}

// SetGoalOptIn turns on or off the caller's standing yes to one play on the pieces they are the developer of, on any goal
// approved with it. Off until they turn it on.
func (r *Runner) SetGoalOptIn(own identity.OwnDevice, playID string, on bool) error {
	ctx := own.Context()
	if r.goals == nil {
		return fmt.Errorf("%w: goal runs are not available on this server", apperrs.ErrNotFound)
	}
	play, err := r.plays.Get(ctx, strings.TrimSpace(playID))
	if err != nil {
		return fmt.Errorf("get play %s: %w", playID, err)
	}
	if on && (play.Type != TypeTicket || !r.perm.HasPermission(ctx, identity.ActorID(ctx), play.WorkspaceID, permissions.PlaysRun, resourceTypePlay, play.ID)) {
		return fmt.Errorf("get play %s: %w", playID, apperrs.ErrNotFound)
	}
	goals, err := r.goals.GoalsOfDeveloper(ctx, identity.ActorID(ctx), play.ID)
	if err != nil {
		return err
	}
	evts := make([]eventbus.OutboxEvent, 0, len(goals))
	for _, g := range goals {
		evts = append(evts, goalEvent(g.GoalID, g.ProjectID, g.WorkspaceID))
	}
	queued, err := r.goals.SetOptIn(ctx, identity.ActorID(ctx), play.ID, on, r.now().UTC(), evts...)
	if err != nil {
		return err
	}
	for _, it := range queued {
		r.logDecide(ctx, it, QueueQueued, QueueCancelled, "its person switched off always running this play")
	}
	r.Kick()
	return nil
}

func (r *Runner) requireGoalWrite(ctx context.Context, workspaceID, projectID string) error {
	return allowed(ctx, r.perm, identity.ActorID(ctx), workspaceID, permissions.TicketsWrite, resourceTypeProject, projectID, fmt.Errorf("%w: %s required", apperrs.ErrForbidden, permissions.TicketsWrite))
}

// goalPlay is a ticket play the caller may run in the project.
func (r *Runner) goalPlay(ctx context.Context, playID, projectID string) (*Play, error) {
	play, err := r.plays.Get(ctx, strings.TrimSpace(playID))
	if err != nil {
		return nil, fmt.Errorf("get play %s: %w", playID, err)
	}
	if play.Type != TypeTicket {
		return nil, fmt.Errorf("%w: %q is a %s play; a goal's pieces run a ticket play", apperrs.ErrInvalid, play.Label, play.Type)
	}
	return play, r.checkPlay(ctx, identity.ActorID(ctx), play, projectID)
}

// goalPiece reads an approved goal's piece as the caller, with the event a change to it sends.
func (r *Runner) goalPiece(ctx context.Context, goalID, ticketID string) (*GoalApproval, GoalPieceRow, eventbus.OutboxEvent, error) {
	goalID, ticketID = strings.TrimSpace(goalID), strings.TrimSpace(ticketID)
	fail := func(err error) (*GoalApproval, GoalPieceRow, eventbus.OutboxEvent, error) {
		return nil, GoalPieceRow{}, eventbus.OutboxEvent{}, err
	}
	tgt, workspaceID, err := r.goal(ctx, goalID)
	if err != nil {
		return fail(err)
	}
	a, err := r.goals.Approval(ctx, goalID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return fail(fmt.Errorf("%w: nobody has approved this goal's pieces for running", apperrs.ErrConflict))
	}
	if err != nil {
		return fail(err)
	}
	rows, err := r.goals.Pieces(ctx, goalID)
	if err != nil {
		return fail(err)
	}
	i := slices.IndexFunc(rows, func(p GoalPieceRow) bool { return p.TicketID == ticketID })
	if i < 0 {
		return fail(fmt.Errorf("%w: ticket %s is no sub-ticket of this goal", apperrs.ErrNotFound, ticketID))
	}
	return a, rows[i], goalEvent(goalID, tgt.projectID, workspaceID), nil
}

func goalEvent(goalID, projectID, workspaceID string) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicGoalUpdated, Payload: GoalChangedEvent{GoalID: goalID, ProjectID: projectID, WorkspaceID: workspaceID}}
}

// noYes is why a goal piece's queued run is dropped.
const noYes = "no approval of the goal, or no yes to running this piece, stands behind it any more"

// queueGoalPieces drops the queued runs whose yes has ended and queues the run of every piece that came free, each as the person who agreed to it. The dispatcher calls
// it before each pass, so whatever freed a piece, a restart included, it is found.
func (r *Runner) queueGoalPieces(ctx context.Context, pass *queuePass) error {
	if r.goals == nil {
		return nil
	}
	ended, err := r.goals.WithoutYes(ctx)
	if err != nil {
		return err
	}
	for _, it := range ended {
		r.logDecide(ctx, it, QueueQueued, QueueSkipped, noYes)
	}
	due, err := r.goals.Due(ctx)
	if err != nil {
		return fmt.Errorf("list the goal pieces to queue: %w", err)
	}
	for _, d := range due {
		now := r.now().UTC()
		it := &QueueItem{
			ID: ids.New(), WorkspaceID: d.WorkspaceID, ProjectID: d.ProjectID, TargetType: TargetTicket, TargetID: d.TicketID, GoalID: d.GoalID,
			PlayID: d.PlayID, PlayLabel: d.PlayLabel, PersonID: d.PersonID, RunOn: RunOnCauser, Moment: MomentTicketAssigned,
			Priority: LevelNormal, Status: QueueQueued, Via: ViaWeb, QueuedAt: now, NotBefore: now,
			// A yes given on the piece is its person's press made ahead of time, so it may start on a stranger's ticket; a
			// standing one or an approval's bulk tick is not (ADR 0281).
			OwnDevice: d.OnPiece,
		}
		if _, err := r.goals.Enqueue(ctx, it, d, r.queueEvent(TopicQueued, it)); err != nil {
			r.log.Error("plays: queue the run of a goal piece", "ticket", d.TicketID, "goal", d.GoalID, "error", err)
			pass.wakeAt(pass.now.Add(heldRetry))
		}
	}
	return nil
}

// goalHeld checks a piece's run at the front of the queue: it is decided once no approval or no yes stands behind it or the
// piece is done, and held while something blocks the piece again or the goal has as many runs going as it may.
func (r *Runner) goalHeld(ctx context.Context, it *QueueItem) (standing, stop bool) {
	if it.GoalID == "" {
		return false, false
	}
	p, err := r.goals.Queued(ctx, it.ID, it.TargetID)
	if errors.Is(err, apperrs.ErrNotFound) {
		r.logDecide(ctx, it, QueueQueued, QueueSkipped, noYes)
		return false, true
	}
	if err != nil {
		r.stepFailed("plays: check a goal piece's queued run", "item", it.ID, "error", err)
		return false, true
	}
	if p.GoalDone {
		r.logDecide(ctx, it, QueueQueued, QueueSkipped, "the goal is done")
		return false, true
	}
	if p.Done {
		r.logDecide(ctx, it, QueueQueued, QueueSkipped, "the piece is done")
		return false, true
	}
	if p.Blocked {
		r.hold(ctx, it, ReasonBlocked)
		return false, true
	}
	if p.Going >= p.MaxParallel {
		r.hold(ctx, it, ReasonGoalLimit)
		return false, true
	}
	return p.Standing, false
}
