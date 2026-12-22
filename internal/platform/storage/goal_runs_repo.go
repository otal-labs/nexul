package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/plays"
)

var _ plays.GoalRepo = (*GoalRunsRepo)(nil)

// GoalRunsRepo persists approvals to run a split goal's pieces and who agreed to run which (ADR 0344).
type GoalRunsRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *GoalRunsRepo) Approval(ctx context.Context, goalID string) (*plays.GoalApproval, error) {
	row, err := r.q.GetGoalRun(ctx, goalID)
	if err != nil {
		return nil, fmt.Errorf("get the approval of goal %s: %w", goalID, notFoundIfNoRows(err))
	}
	return &plays.GoalApproval{GoalID: row.GoalID, PlayID: row.PlayID, MaxParallel: int(row.MaxParallel), ApprovedBy: row.ApprovedBy,
		ApprovedAt: time.Unix(row.ApprovedAt, 0).UTC()}, nil
}

func (r *GoalRunsRepo) Pieces(ctx context.Context, goalID string) ([]plays.GoalPieceRow, error) {
	rows, err := r.q.ListGoalPieces(ctx, goalID)
	if err != nil {
		return nil, fmt.Errorf("list the pieces of goal %s: %w", goalID, err)
	}
	out := make([]plays.GoalPieceRow, 0, len(rows))
	for _, row := range rows {
		p := plays.GoalPieceRow{
			TicketID: row.TicketID, Developer: row.Developer, Done: row.Done != 0, DeveloperOptedIn: row.DeveloperOptedIn != 0,
			PersonID: row.PersonID, AgreedPlayID: row.AgreedPlayID, ItemID: row.ItemID, Withdrawn: row.Withdrawn != 0,
			TrailID: row.TrailID, TrailPlayID: row.TrailPlayID, StarterID: row.TrailStarterID, TrailState: plays.TrailState(row.TrailState),
			QueueItemID: row.QueueItemID, QueuePlayID: row.QueuePlayID, QueuePersonID: row.QueuePersonID, Reason: row.QueueReason,
		}
		if err := json.Unmarshal([]byte(row.BlockedBy), &p.BlockedBy); err != nil {
			return nil, fmt.Errorf("read what blocks ticket %s: %w", row.TicketID, err)
		}
		out = append(out, p)
	}
	return out, nil
}

func (r *GoalRunsRepo) Approve(ctx context.Context, a *plays.GoalApproval, agreed []plays.GoalAgreement, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if err := q.UpsertGoalRun(ctx, sqlcgen.UpsertGoalRunParams{GoalID: a.GoalID, PlayID: a.PlayID, MaxParallel: int64(a.MaxParallel),
			ApprovedBy: a.ApprovedBy, ApprovedAt: a.ApprovedAt.Unix()}); err != nil {
			return fmt.Errorf("approve goal %s: %w", a.GoalID, classifyWriteErr(err))
		}
		for _, g := range agreed {
			if err := agree(ctx, q, g); err != nil {
				return err
			}
		}
		return enqueuePlaysOutbox(ctx, tx, evts)
	})
}

func agree(ctx context.Context, q *sqlcgen.Queries, g plays.GoalAgreement) error {
	if err := q.UpsertGoalPiece(ctx, sqlcgen.UpsertGoalPieceParams{TicketID: g.TicketID, GoalID: g.GoalID, PlayID: g.PlayID, PersonID: g.PersonID,
		Withdrawn: boolToInt(g.Withdrawn), AgreedAt: g.At.Unix()}); err != nil {
		return fmt.Errorf("save who runs goal piece %s: %w", g.TicketID, classifyWriteErr(err))
	}
	return nil
}

func (r *GoalRunsRepo) Withdraw(ctx context.Context, goalID string, evts ...eventbus.OutboxEvent) ([]*plays.QueueItem, error) {
	var queued []*plays.QueueItem
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		n, err := q.DeleteGoalRun(ctx, goalID)
		if err != nil {
			return fmt.Errorf("withdraw goal %s: %w", goalID, classifyWriteErr(err))
		}
		if n == 0 {
			return nil
		}
		rows, err := q.ListQueuedOfGoal(ctx, goalID)
		if err != nil {
			return fmt.Errorf("list the queued runs of goal %s: %w", goalID, err)
		}
		queued = toQueueItems(rows)
		return enqueuePlaysOutbox(ctx, tx, evts)
	})
	return queued, err
}

func (r *GoalRunsRepo) Agree(ctx context.Context, g plays.GoalAgreement, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := agree(ctx, r.q.WithTx(tx), g); err != nil {
			return err
		}
		return enqueuePlaysOutbox(ctx, tx, evts)
	})
}

func (r *GoalRunsRepo) OptedIn(ctx context.Context, userID, playID string) (bool, error) {
	on, err := r.q.HasGoalOptIn(ctx, sqlcgen.HasGoalOptInParams{UserID: userID, PlayID: playID})
	if err != nil {
		return false, fmt.Errorf("read the goal opt-in of %s: %w", userID, err)
	}
	return on, nil
}

func (r *GoalRunsRepo) SetOptIn(ctx context.Context, userID, playID string, on bool, at time.Time, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		save := func() error {
			return q.DeleteGoalOptIn(ctx, sqlcgen.DeleteGoalOptInParams{UserID: userID, PlayID: playID})
		}
		if on {
			save = func() error {
				return q.InsertGoalOptIn(ctx, sqlcgen.InsertGoalOptInParams{UserID: userID, PlayID: playID, CreatedAt: at.Unix()})
			}
		}
		if err := save(); err != nil {
			return fmt.Errorf("save the goal opt-in of %s: %w", userID, classifyWriteErr(err))
		}
		return enqueuePlaysOutbox(ctx, tx, evts)
	})
}

func (r *GoalRunsRepo) GoalsOfDeveloper(ctx context.Context, userID, playID string) ([]plays.GoalChangedEvent, error) {
	rows, err := r.q.ListGoalsOfDeveloper(ctx, sqlcgen.ListGoalsOfDeveloperParams{PlayID: playID, PersonID: userID})
	if err != nil {
		return nil, fmt.Errorf("list the goals of developer %s: %w", userID, err)
	}
	out := make([]plays.GoalChangedEvent, 0, len(rows))
	for _, row := range rows {
		out = append(out, plays.GoalChangedEvent{GoalID: row.GoalID, ProjectID: row.ProjectID, WorkspaceID: row.WorkspaceID})
	}
	return out, nil
}

func (r *GoalRunsRepo) Due(ctx context.Context) ([]plays.DueGoalPiece, error) {
	return dueGoalPieces(ctx, r.q, "")
}

func dueGoalPieces(ctx context.Context, q *sqlcgen.Queries, ticketID string) ([]plays.DueGoalPiece, error) {
	rows, err := q.ListDueGoalPieces(ctx, ticketID)
	if err != nil {
		return nil, fmt.Errorf("list due goal pieces: %w", err)
	}
	out := make([]plays.DueGoalPiece, 0, len(rows))
	for _, row := range rows {
		out = append(out, plays.DueGoalPiece{TicketID: row.TicketID, ProjectID: row.ProjectID.String, GoalID: row.GoalID, PlayID: row.PlayID,
			PlayLabel: row.PlayLabel, WorkspaceID: row.WorkspaceID, PersonID: row.PersonID, Standing: row.Standing != 0})
	}
	return out, nil
}

func (r *GoalRunsRepo) Enqueue(ctx context.Context, it *plays.QueueItem, d plays.DueGoalPiece, evts ...eventbus.OutboxEvent) (bool, error) {
	queued := false
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		// Read again where it is written: a yes taken back since the list was read must not start a run.
		still, err := dueGoalPieces(ctx, q, d.TicketID)
		if err != nil || !slices.Contains(still, d) {
			return err
		}
		n, err := insertAssigned(ctx, q, it)
		if err != nil || n == 0 {
			return err
		}
		if err := q.MarkQueueItemOfGoal(ctx, sqlcgen.MarkQueueItemOfGoalParams{GoalID: d.GoalID, ID: it.ID}); err != nil {
			return fmt.Errorf("mark queue item %s of goal %s: %w", it.ID, d.GoalID, classifyWriteErr(err))
		}
		if err := q.UpsertGoalPiece(ctx, sqlcgen.UpsertGoalPieceParams{TicketID: d.TicketID, GoalID: d.GoalID, PlayID: d.PlayID, PersonID: d.PersonID,
			Standing: boolToInt(d.Standing), ItemID: it.ID, AgreedAt: it.QueuedAt.Unix()}); err != nil {
			return fmt.Errorf("spend the agreement on goal piece %s: %w", d.TicketID, classifyWriteErr(err))
		}
		queued = true
		return enqueuePlaysOutbox(ctx, tx, evts)
	})
	return queued, err
}

func (r *GoalRunsRepo) Queued(ctx context.Context, itemID, ticketID string) (*plays.QueuedGoalPiece, error) {
	row, err := r.q.GetQueuedGoalPiece(ctx, sqlcgen.GetQueuedGoalPieceParams{ItemID: itemID, TicketID: ticketID})
	if err != nil {
		return nil, fmt.Errorf("get the goal piece of queue item %s: %w", itemID, notFoundIfNoRows(err))
	}
	return &plays.QueuedGoalPiece{MaxParallel: int(row.MaxParallel), Going: int(row.Going), Developer: row.Developer, Standing: row.Standing != 0,
		Done: row.Done != 0, Blocked: row.Blocked}, nil
}
