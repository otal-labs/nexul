package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/plays"
)

var _ plays.AttemptRepo = (*PlayAttemptsRepo)(nil)

// PlayAttemptsRepo persists presses that asked for several attempts at a ticket (ADR 0402).
type PlayAttemptsRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *PlayAttemptsRepo) Create(ctx context.Context, a *plays.Attempts, it *plays.QueueItem, evts ...eventbus.OutboxEvent) (bool, error) {
	press, err := json.Marshal(a.Press)
	if err != nil {
		return false, fmt.Errorf("encode what attempts %s start with: %w", a.ID, err)
	}
	queued := false
	err = r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		why, err := q.WhyTicketTakesNoAttempts(ctx, a.TicketID)
		if err != nil {
			return fmt.Errorf("read ticket %s: %w", a.TicketID, notFoundIfNoRows(err))
		}
		if why.Done != 0 {
			return plays.ErrAttemptsOnDone
		}
		if why.Pipeline != 0 {
			return plays.ErrAttemptsInPipeline
		}
		n, err := insertAssigned(ctx, tx, q, it)
		if err != nil || n == 0 {
			return err
		}
		if err := q.InsertPlayAttempts(ctx, sqlcgen.InsertPlayAttemptsParams{
			ID: a.ID, WorkspaceID: a.WorkspaceID, TicketID: a.TicketID, PlayID: a.PlayID, PlayLabel: a.PlayLabel, PersonID: a.PersonID, Via: string(a.Via),
			OwnDevice: boolToInt(a.OwnDevice), HeldTo: strings.Join(a.HeldTo, ","), Branch: a.Branch, Press: string(press), Wanted: int64(a.Wanted), CreatedAt: a.CreatedAt.Unix(),
		}); err != nil {
			return fmt.Errorf("save attempts %s: %w", a.ID, classifyWriteErr(err))
		}
		queued = true
		if err := countAttempt(ctx, q, it); err != nil {
			return err
		}
		return enqueuePlaysOutbox(ctx, tx, evts)
	})
	return queued && err == nil, err
}

// countAttempt ties a queued run to its press and counts it there.
func countAttempt(ctx context.Context, q *sqlcgen.Queries, it *plays.QueueItem) error {
	if err := q.MarkQueueItemOfAttempts(ctx, sqlcgen.MarkQueueItemOfAttemptsParams{AttemptsID: it.AttemptsID, Attempt: int64(it.Attempt), ID: it.ID}); err != nil {
		return fmt.Errorf("mark queue item %s as attempt %d: %w", it.ID, it.Attempt, classifyWriteErr(err))
	}
	n, err := q.CountPlayAttemptQueued(ctx, sqlcgen.CountPlayAttemptQueuedParams{ID: it.AttemptsID, Queued: int64(it.Attempt - 1)})
	return affectedOne(n, err, "count attempt %d of %s", it.Attempt, it.AttemptsID)
}

func (r *PlayAttemptsRepo) Get(ctx context.Context, id string) (*plays.Attempts, error) {
	row, err := r.q.GetPlayAttempts(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get attempts %s: %w", id, notFoundIfNoRows(err))
	}
	out, err := r.withRuns(ctx, []sqlcgen.PlayAttempt{row})
	if err != nil {
		return nil, err
	}
	return out[0], nil
}

func (r *PlayAttemptsRepo) ListByTicket(ctx context.Context, ticketID string, limit int) ([]*plays.Attempts, error) {
	rows, err := r.q.ListPlayAttemptsByTicket(ctx, sqlcgen.ListPlayAttemptsByTicketParams{TicketID: ticketID, Lim: int64(limit)})
	if err != nil {
		return nil, fmt.Errorf("list the attempts at ticket %s: %w", ticketID, err)
	}
	return r.withRuns(ctx, rows)
}

// withRuns reads each press with its attempts: every one wanted, with the queued run and the run it has so far.
func (r *PlayAttemptsRepo) withRuns(ctx context.Context, rows []sqlcgen.PlayAttempt) ([]*plays.Attempts, error) {
	out := make([]*plays.Attempts, 0, len(rows))
	byID := map[string]*plays.Attempts{}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		a, err := toAttempts(row)
		if err != nil {
			return nil, err
		}
		out, byID[a.ID], ids = append(out, a), a, append(ids, a.ID)
	}
	if len(ids) == 0 {
		return out, nil
	}
	items, err := r.q.ListPlayAttemptItems(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("list the queued runs of attempts: %w", err)
	}
	for _, it := range items {
		a := byID[it.AttemptsID]
		if it.Attempt < 1 || int(it.Attempt) > len(a.Attempts) {
			continue
		}
		at := &a.Attempts[it.Attempt-1]
		at.QueueItemID, at.State, at.Reason = it.ItemID, it.Status, it.Reason
	}
	runs, err := r.q.ListPlayAttemptTrails(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("list the runs of attempts: %w", err)
	}
	for _, run := range runs {
		a := byID[run.AttemptsID]
		if run.Attempt < 1 || int(run.Attempt) > len(a.Attempts) {
			continue
		}
		at := &a.Attempts[run.Attempt-1]
		started := time.Unix(run.StartedAt, 0).UTC()
		at.TrailID, at.State, at.Reason, at.StartedAt, at.EndedAt, at.Archived = run.TrailID, run.State, run.LastError, &started, unixPtrFromNull(run.EndedAt), run.Archived != 0
	}
	return out, nil
}

func toAttempts(row sqlcgen.PlayAttempt) (*plays.Attempts, error) {
	a := &plays.Attempts{
		ID: row.ID, WorkspaceID: row.WorkspaceID, TicketID: row.TicketID, PlayID: row.PlayID, PlayLabel: row.PlayLabel, PersonID: row.PersonID, Wanted: int(row.Wanted),
		CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), KeptTrailID: row.KeptTrailID, Via: plays.Via(row.Via), OwnDevice: row.OwnDevice != 0, HeldTo: splitHeldTo(row.HeldTo),
		Branch: row.Branch, Queued: int(row.Queued), Open: row.Open != 0, Attempts: make([]plays.Attempt, 0, row.Wanted),
	}
	if err := json.Unmarshal([]byte(row.Press), &a.Press); err != nil {
		return nil, fmt.Errorf("decode what attempts %s start with: %w", row.ID, err)
	}
	for n := range a.Wanted {
		a.Attempts = append(a.Attempts, plays.Attempt{Number: n + 1, Branch: plays.AttemptBranch(row.Branch, n+1)})
	}
	return a, nil
}

func (r *PlayAttemptsRepo) Due(ctx context.Context) ([]*plays.Attempts, error) {
	return dueAttempts(ctx, r.q, "")
}

func dueAttempts(ctx context.Context, q *sqlcgen.Queries, id string) ([]*plays.Attempts, error) {
	rows, err := q.ListDuePlayAttempts(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list the attempts to queue: %w", err)
	}
	out := make([]*plays.Attempts, 0, len(rows))
	for _, row := range rows {
		a, err := toAttempts(row.PlayAttempt)
		if err != nil {
			return nil, err
		}
		a.ProjectID = row.ProjectID
		out = append(out, a)
	}
	return out, nil
}

func (r *PlayAttemptsRepo) Spent(ctx context.Context) ([]*plays.Attempts, error) {
	rows, err := r.q.ListSpentPlayAttempts(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the attempts that start no more: %w", err)
	}
	out := make([]*plays.Attempts, 0, len(rows))
	for _, row := range rows {
		a, err := toAttempts(row.PlayAttempt)
		if err != nil {
			return nil, err
		}
		a.ProjectID = row.ProjectID
		out = append(out, a)
	}
	return out, nil
}

func (r *PlayAttemptsRepo) LeftOn(ctx context.Context, ticketID string) (bool, error) {
	left, err := r.q.AttemptsLeftOnTicket(ctx, ticketID)
	if err != nil {
		return false, fmt.Errorf("read the attempts left on ticket %s: %w", ticketID, err)
	}
	return left != 0, nil
}

func (r *PlayAttemptsRepo) Enqueue(ctx context.Context, it *plays.QueueItem, evts ...eventbus.OutboxEvent) (bool, error) {
	queued := false
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		// Read again where it is written: one kept or stopped since the list was read must not start another.
		still, err := dueAttempts(ctx, q, it.AttemptsID)
		if err != nil || len(still) == 0 || still[0].Queued != it.Attempt-1 {
			return err
		}
		n, err := insertAssigned(ctx, tx, q, it)
		if err != nil || n == 0 {
			return err
		}
		queued = true
		if err := countAttempt(ctx, q, it); err != nil {
			return err
		}
		return enqueuePlaysOutbox(ctx, tx, evts)
	})
	return queued && err == nil, err
}

func (r *PlayAttemptsRepo) End(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).EndPlayAttempts(ctx, id); err != nil {
			return fmt.Errorf("end attempts %s: %w", id, classifyWriteErr(err))
		}
		return enqueuePlaysOutbox(ctx, tx, evts)
	})
}

func (r *PlayAttemptsRepo) Keep(ctx context.Context, id, trailID string, evts ...eventbus.OutboxEvent) (int, error) {
	rev := 0
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).KeepPlayAttempt(ctx, sqlcgen.KeepPlayAttemptParams{TrailID: trailID, ID: id})
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: one is kept already", apperrs.ErrConflict)
		}
		if err != nil {
			return fmt.Errorf("keep an attempt of %s: %w", id, classifyWriteErr(err))
		}
		rev = int(n)
		return r.archive(ctx, tx, id, trailID, evts)
	})
	return rev, err
}

func (r *PlayAttemptsRepo) Unkeep(ctx context.Context, id string, evts ...eventbus.OutboxEvent) (int, []plays.AttemptPR, error) {
	rev := 0
	var closed []plays.AttemptPR
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		row, err := r.q.WithTx(tx).UnkeepPlayAttempt(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: none is kept", apperrs.ErrConflict)
		}
		if err != nil {
			return fmt.Errorf("take back the attempt kept of %s: %w", id, classifyWriteErr(err))
		}
		if err := json.Unmarshal([]byte(row.ClosedPrs), &closed); err != nil {
			return fmt.Errorf("decode the pull requests attempts %s closed: %w", id, err)
		}
		rev = int(row.Rev)
		return r.archive(ctx, tx, id, "", evts)
	})
	return rev, closed, err
}

// archive puts away the runs of every attempt but the kept one, or brings them all back when none is, and has the ticket's
// thread go on in the newest left.
func (r *PlayAttemptsRepo) archive(ctx context.Context, tx *sql.Tx, id, kept string, evts []eventbus.OutboxEvent) error {
	if err := r.q.WithTx(tx).ArchivePlayAttemptTrails(ctx, sqlcgen.ArchivePlayAttemptTrailsParams{Kept: kept, AttemptsID: id}); err != nil {
		return fmt.Errorf("archive the runs of attempts %s: %w", id, classifyWriteErr(err))
	}
	if err := followAttempt(ctx, r.q.WithTx(tx), id); err != nil {
		return err
	}
	return enqueuePlaysOutbox(ctx, tx, evts)
}

// followAttempt has the ticket's thread go on in the agent session of the newest attempt that is not put away.
func followAttempt(ctx context.Context, q *sqlcgen.Queries, id string) error {
	to, err := q.NewestAttemptSession(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read the session of the attempt left of %s: %w", id, err)
	}
	if err := q.MoveThreadToAttempt(ctx, sqlcgen.MoveThreadToAttemptParams{SessionID: to.HarnessSessionID, ConversationID: to.ConversationID, AttemptsID: id}); err != nil {
		return fmt.Errorf("move the ticket's thread to the attempt left of %s: %w", id, classifyWriteErr(err))
	}
	return nil
}

func (r *PlayAttemptsRepo) RecordClosedPRs(ctx context.Context, id string, rev int, prs []plays.AttemptPR) (bool, error) {
	raw, err := json.Marshal(append([]plays.AttemptPR{}, prs...))
	if err != nil {
		return false, fmt.Errorf("encode the pull requests attempts %s closed: %w", id, err)
	}
	still := false
	err = r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).SetPlayAttemptsClosedPRs(ctx, sqlcgen.SetPlayAttemptsClosedPRsParams{ClosedPrs: string(raw), ID: id, Rev: int64(rev)})
		if err != nil {
			return fmt.Errorf("record the pull requests attempts %s closed: %w", id, classifyWriteErr(err))
		}
		still = n == 1
		return nil
	})
	return still, err
}
