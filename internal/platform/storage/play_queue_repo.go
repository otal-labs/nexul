package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/jsonx"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/tickets"
)

var _ plays.QueueRepo = (*PlayQueueRepo)(nil)

// PlayQueueRepo persists the run queue of auto plays (ADR 0132).
type PlayQueueRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

var levelPriority = map[plays.Level]int64{plays.LevelLow: 0, plays.LevelNormal: 1, plays.LevelHigh: 2}

func (r *PlayQueueRepo) EnqueueRun(ctx context.Context, it *plays.QueueItem, evts ...eventbus.OutboxEvent) (bool, error) {
	inserted := false
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).InsertPlayQueueItem(ctx, sqlcgen.InsertPlayQueueItemParams{
			ID: it.ID, WorkspaceID: it.WorkspaceID, ProjectID: it.ProjectID, TargetType: string(it.TargetType), TargetID: it.TargetID,
			PlayID: it.PlayID, PlayLabel: it.PlayLabel, AutoPlayID: it.AutoPlayID, AutomationID: it.AutomationID, PersonID: it.PersonID, RunOn: string(it.RunOn),
			Moment: string(it.Moment), Via: string(it.Via), Priority: levelPriority[it.Priority], Status: string(it.Status),
			Reason: it.Reason, TrailID: it.TrailID, QueuedAt: it.QueuedAt.Unix(), DecidedAt: nullUnixPtr(it.DecidedAt),
			NotBefore: it.NotBefore.Unix(),
			Service:   it.Service, OutageID: it.OutageID,
			SweepID: it.SweepID, SweepPosition: int64(it.SweepPosition), StartBy: nullUnixPtr(it.StartBy), LockKey: it.LockKey, Repository: it.Repository,
			PullRequest: int64(it.PullRequest), HeadSha: it.HeadSHA, Wake: it.Wake, HeldTo: strings.Join(it.HeldTo, ","), DeployID: it.DeployID,
		})
		if err != nil {
			return fmt.Errorf("insert queue item %s: %w", it.ID, classifyWriteErr(err))
		}
		if n == 0 {
			return nil
		}
		inserted = true
		return enqueuePlaysOutbox(ctx, tx, evts)
	})
	return inserted, err
}

// EnqueueAssigned queues an assigned run unless a run waits or goes on its ticket or a live claim is held there; false when
// it did not go in (ADR 0281).
func (r *PlayQueueRepo) EnqueueAssigned(ctx context.Context, it *plays.QueueItem, evts ...eventbus.OutboxEvent) (bool, error) {
	inserted := false
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := insertAssigned(ctx, tx, r.q.WithTx(tx), it)
		if err != nil || n == 0 {
			return err
		}
		inserted = true
		return enqueuePlaysOutbox(ctx, tx, evts)
	})
	return inserted, err
}

// insertAssigned also takes a lapsed claim off the ticket, so its holder can't renew it beside the run (ADR 0281).
func insertAssigned(ctx context.Context, tx *sql.Tx, q *sqlcgen.Queries, it *plays.QueueItem) (int64, error) {
	n, err := q.InsertAssignedQueueItem(ctx, sqlcgen.InsertAssignedQueueItemParams{
		ID: it.ID, WorkspaceID: it.WorkspaceID, ProjectID: it.ProjectID, TargetID: it.TargetID, PlayID: it.PlayID, PlayLabel: it.PlayLabel,
		PersonID: it.PersonID, RunOn: string(it.RunOn), Moment: string(it.Moment), Via: string(it.Via), Priority: levelPriority[it.Priority],
		QueuedAt: it.QueuedAt.Unix(), HeldTo: strings.Join(it.HeldTo, ","), Wake: it.Wake, OwnDevice: int64(boolInt(it.OwnDevice)), AttemptsID: it.AttemptsID,
	})
	if err != nil {
		return 0, fmt.Errorf("insert assigned queue item %s: %w", it.ID, classifyWriteErr(err))
	}
	if n == 0 {
		return 0, nil
	}
	return n, releaseLapsed(ctx, tx, q, it.TargetID)
}

func releaseLapsed(ctx context.Context, tx *sql.Tx, q *sqlcgen.Queries, ticketID string) error {
	row, err := q.GetTicket(ctx, ticketID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read ticket %s: %w", ticketID, err)
	}
	t := toTicket(row)
	if t.Claim == nil {
		return nil
	}
	if _, err := q.ReleaseTicketClaim(ctx, ticketID); err != nil {
		return fmt.Errorf("release the lapsed claim on ticket %s: %w", ticketID, err)
	}
	return enqueueTicketsOutbox(ctx, tx, []eventbus.OutboxEvent{{ID: ids.New(), Topic: tickets.TopicClaimReleased, Payload: tickets.ClaimEvent{Ticket: *t, Claim: *t.Claim, Actor: tickets.ActorOf(ctx)}}})
}

func (r *PlayQueueRepo) GetQueueItem(ctx context.Context, id string) (*plays.QueueItem, error) {
	row, err := r.q.GetPlayQueueItem(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get queue item %s: %w", id, notFoundIfNoRows(err))
	}
	return toQueueItem(row), nil
}

func (r *PlayQueueRepo) MoveQueueItem(ctx context.Context, it *plays.QueueItem, from plays.QueueStatus, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		waitingOn, err := jsonx.Marshal(it.WaitingOn)
		if err != nil {
			return fmt.Errorf("encode what queue item %s waits on: %w", it.ID, err)
		}
		n, err := r.q.WithTx(tx).UpdatePlayQueueItem(ctx, sqlcgen.UpdatePlayQueueItemParams{
			Status: string(it.Status), Reason: it.Reason, WaitingOn: string(waitingOn), TrailID: it.TrailID, DecidedAt: nullUnixPtr(it.DecidedAt),
			NotBefore: it.NotBefore.Unix(), ID: it.ID, FromStatus: string(from), PersonID: it.PersonID,
		})
		if err != nil {
			return fmt.Errorf("update queue item %s: %w", it.ID, classifyWriteErr(err))
		}
		if n == 0 {
			return fmt.Errorf("update queue item %s: no longer %s on %s: %w", it.ID, from, it.PersonID, apperrs.ErrConflict)
		}
		return enqueuePlaysOutbox(ctx, tx, evts)
	})
}

func (r *PlayQueueRepo) RepointQueueItem(ctx context.Context, it *plays.QueueItem, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).RepointPlayQueueItem(ctx, sqlcgen.RepointPlayQueueItemParams{
			PersonID: it.PersonID, NotBefore: it.NotBefore.Unix(), ID: it.ID,
		})
		if err != nil {
			return fmt.Errorf("repoint queue item %s: %w", it.ID, classifyWriteErr(err))
		}
		if n == 0 {
			return fmt.Errorf("repoint queue item %s: no longer %s: %w", it.ID, plays.QueueQueued, apperrs.ErrConflict)
		}
		return enqueuePlaysOutbox(ctx, tx, evts)
	})
}

func (r *PlayQueueRepo) ListQueueByTarget(ctx context.Context, targetType plays.TargetType, targetID string) ([]*plays.QueueItem, error) {
	rows, err := r.q.ListPlayQueueByTarget(ctx, sqlcgen.ListPlayQueueByTargetParams{TargetType: string(targetType), TargetID: targetID})
	if err != nil {
		return nil, fmt.Errorf("list queue of %s %s: %w", targetType, targetID, err)
	}
	return toQueueItems(rows), nil
}

func (r *PlayQueueRepo) QueuePlaysOnTarget(ctx context.Context, targetType plays.TargetType, targetID string) ([]string, error) {
	ids, err := r.q.ListPlayQueuePlaysByTarget(ctx, sqlcgen.ListPlayQueuePlaysByTargetParams{TargetType: string(targetType), TargetID: targetID})
	if err != nil {
		return nil, fmt.Errorf("list the plays queued on %s %s: %w", targetType, targetID, err)
	}
	return ids, nil
}

func (r *PlayQueueRepo) PageQueueByTarget(ctx context.Context, targetType plays.TargetType, targetID string, playIDs []string, onlyOf string, w paging.Window) ([]*plays.QueueItem, int, error) {
	total, err := r.q.CountPlayQueueByTarget(ctx, sqlcgen.CountPlayQueueByTargetParams{TargetType: string(targetType), TargetID: targetID, PlayIds: idsJSON(playIDs), OnlyOf: onlyOf})
	if err != nil {
		return nil, 0, fmt.Errorf("count the queue of %s %s: %w", targetType, targetID, err)
	}
	if total <= int64(w.Offset) {
		return []*plays.QueueItem{}, int(total), nil
	}
	rows, err := r.q.PagePlayQueueByTarget(ctx, sqlcgen.PagePlayQueueByTargetParams{TargetType: string(targetType), TargetID: targetID, PlayIds: idsJSON(playIDs), OnlyOf: onlyOf,
		Off: int64(w.Offset), Lim: int64(w.Limit)})
	if err != nil {
		return nil, 0, fmt.Errorf("page the queue of %s %s: %w", targetType, targetID, err)
	}
	return toQueueItems(rows), int(total), nil
}

func (r *PlayQueueRepo) ListQueuedByTargets(ctx context.Context, targetType plays.TargetType, targetIDs []string) ([]*plays.QueueItem, error) {
	if len(targetIDs) == 0 {
		return []*plays.QueueItem{}, nil
	}
	rows, err := r.q.ListQueuedPlayQueueByTargets(ctx, sqlcgen.ListQueuedPlayQueueByTargetsParams{TargetType: string(targetType), Ids: targetIDs})
	if err != nil {
		return nil, fmt.Errorf("list the queued runs on %s: %w", targetType, err)
	}
	return toQueueItems(rows), nil
}

func (r *PlayQueueRepo) ListQueuedByPlay(ctx context.Context, playID string, scope plays.ProjectScope) ([]*plays.QueueItem, error) {
	rows, err := r.q.ListQueuedPlayQueueByPlay(ctx, sqlcgen.ListQueuedPlayQueueByPlayParams{
		PlayID: playID, AllProjects: scope.All, ProjectIds: idsJSON(scope.ProjectIDs),
	})
	if err != nil {
		return nil, fmt.Errorf("list the queued runs of play %s: %w", playID, err)
	}
	return toQueueItems(rows), nil
}

func (r *PlayQueueRepo) ListQueuedByWorkspace(ctx context.Context, workspaceID string, scope plays.ProjectScope) ([]*plays.QueueItem, error) {
	rows, err := r.q.ListQueuedPlayQueueByWorkspace(ctx, sqlcgen.ListQueuedPlayQueueByWorkspaceParams{
		WorkspaceID: workspaceID, AllProjects: scope.All, ProjectIds: idsJSON(scope.ProjectIDs),
	})
	if err != nil {
		return nil, fmt.Errorf("list the queued runs of workspace %s: %w", workspaceID, err)
	}
	return toQueueItems(rows), nil
}

func (r *PlayQueueRepo) QueuedPeople(ctx context.Context, now time.Time) ([]string, error) {
	return r.q.ListPlayQueuePeople(ctx, now.Unix())
}

func (r *PlayQueueRepo) ListDue(ctx context.Context, personID string, now time.Time) ([]*plays.QueueItem, error) {
	rows, err := r.q.ListDuePlayQueue(ctx, sqlcgen.ListDuePlayQueueParams{PersonID: personID, NotBefore: now.Unix()})
	if err != nil {
		return nil, fmt.Errorf("list the due queue of %s: %w", personID, err)
	}
	return toQueueItems(rows), nil
}

func (r *PlayQueueRepo) NextNotBefore(ctx context.Context, after time.Time) (time.Time, bool, error) {
	v, err := r.q.NextPlayQueueNotBefore(ctx, after.Unix())
	if err != nil {
		return time.Time{}, false, err
	}
	n, ok, err := optionalInt(v)
	if err != nil || !ok {
		return time.Time{}, false, err
	}
	return time.Unix(n, 0).UTC(), true, nil
}

func (r *PlayQueueRepo) QueuedSince(ctx context.Context, autoPlayID string, targetType plays.TargetType, targetID string, since time.Time) (bool, error) {
	return r.q.PlayQueueQueuedSince(ctx, sqlcgen.PlayQueueQueuedSinceParams{
		TargetType: string(targetType), TargetID: targetID, QueuedAt: since.Unix(), AutoPlayID: autoPlayID,
	})
}

func (r *PlayQueueRepo) WakePerson(ctx context.Context, personID string, now time.Time) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		return r.q.WithTx(tx).WakePlayQueuePerson(ctx, sqlcgen.WakePlayQueuePersonParams{Now: now.Unix(), PersonID: personID})
	})
}

func (r *PlayQueueRepo) WakePlay(ctx context.Context, playID string, now time.Time) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		return r.q.WithTx(tx).WakePlayQueuePlay(ctx, sqlcgen.WakePlayQueuePlayParams{Now: now.Unix(), PlayID: playID})
	})
}

func (r *PlayQueueRepo) RecoverDispatching(ctx context.Context) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		return r.q.WithTx(tx).RecoverDispatchingPlayQueue(ctx)
	})
}

func toQueueItems(rows []sqlcgen.PlayQueue) []*plays.QueueItem {
	out := make([]*plays.QueueItem, 0, len(rows))
	for _, row := range rows {
		out = append(out, toQueueItem(row))
	}
	return out
}

func toQueueItem(row sqlcgen.PlayQueue) *plays.QueueItem {
	level := plays.LevelNormal
	for l, p := range levelPriority {
		if p == row.Priority {
			level = l
		}
	}
	return &plays.QueueItem{
		ID: row.ID, WorkspaceID: row.WorkspaceID, ProjectID: row.ProjectID, TargetType: plays.TargetType(row.TargetType),
		TargetID: row.TargetID, PlayID: row.PlayID, PlayLabel: row.PlayLabel, AutoPlayID: row.AutoPlayID, AutomationID: row.AutomationID, PersonID: row.PersonID,
		RunOn: plays.RunOn(row.RunOn), Moment: plays.Moment(row.Moment), Priority: level, Status: plays.QueueStatus(row.Status),
		Reason: row.Reason, TrailID: row.TrailID, Via: plays.Via(row.Via), QueuedAt: time.Unix(row.QueuedAt, 0).UTC(),
		DecidedAt: unixPtrFromNull(row.DecidedAt), NotBefore: time.Unix(row.NotBefore, 0).UTC(),
		ComputerIDs: []string{}, Service: row.Service, OutageID: row.OutageID, WaitingOn: decodePassedOver(row.WaitingOn),
		SweepID: row.SweepID, SweepPosition: int(row.SweepPosition), StartBy: unixPtrFromNull(row.StartBy), LockKey: row.LockKey, Repository: row.Repository,
		PullRequest: int(row.PullRequest), HeadSHA: row.HeadSha, Wake: row.Wake, HeldTo: splitHeldTo(row.HeldTo), DeployID: row.DeployID, OwnDevice: row.OwnDevice != 0, GoalID: row.GoalID, PipelineRunID: row.PipelineRunID,
		AttemptsID: row.AttemptsID, Attempt: int(row.Attempt),
	}
}
