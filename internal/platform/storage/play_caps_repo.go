package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/plays"
)

func (r *PlayQueueRepo) RunCaps(ctx context.Context, workspaceID string) (plays.RunCaps, error) {
	row, err := r.q.GetAutoRunCaps(ctx, workspaceID)
	if errors.Is(err, sql.ErrNoRows) {
		return plays.RunCaps{WorkspaceID: workspaceID}, nil
	}
	if err != nil {
		return plays.RunCaps{}, fmt.Errorf("get the run caps of workspace %s: %w", workspaceID, err)
	}
	return plays.RunCaps{WorkspaceID: workspaceID, MonthlyRuns: int(row.MonthlyRuns), BreakerRuns: int(row.BreakerRuns), UpdatedBy: row.UpdatedBy}, nil
}

func (r *PlayQueueRepo) SetRunCaps(ctx context.Context, caps plays.RunCaps, at time.Time, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).UpsertAutoRunCaps(ctx, sqlcgen.UpsertAutoRunCapsParams{
			WorkspaceID: caps.WorkspaceID, MonthlyRuns: int64(caps.MonthlyRuns), BreakerRuns: int64(caps.BreakerRuns),
			UpdatedBy: caps.UpdatedBy, UpdatedAt: at.Unix(),
		})
		if err != nil {
			return fmt.Errorf("set the run caps of workspace %s: %w", caps.WorkspaceID, classifyWriteErr(err))
		}
		if caps.BreakerRuns == 0 {
			err := r.q.WithTx(tx).UntripWorkspacePlayBreakers(ctx, sqlcgen.UntripWorkspacePlayBreakersParams{ResetBy: caps.UpdatedBy, ResetAt: at.Unix(), WorkspaceID: caps.WorkspaceID})
			if err != nil {
				return fmt.Errorf("un-trip the loop breakers of workspace %s: %w", caps.WorkspaceID, classifyWriteErr(err))
			}
		}
		return enqueuePlaysOutbox(ctx, tx, evts)
	})
}

func (r *PlayQueueRepo) NoteCapCrossed(ctx context.Context, workspaceID string, percent int, monthStart time.Time, evt eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).NoteAutoRunCapCrossed(ctx, sqlcgen.NoteAutoRunCapCrossedParams{
			Percent: int64(percent), At: monthStart.Unix(), WorkspaceID: workspaceID, MonthStart: monthStart.Unix(),
		})
		if err != nil || n == 0 {
			return err
		}
		return enqueuePlaysOutbox(ctx, tx, []eventbus.OutboxEvent{evt})
	})
}

func (r *PlayQueueRepo) CountStarted(ctx context.Context, workspaceID string, since time.Time) (int, error) {
	n, err := r.q.CountPlayQueueStartedInWorkspace(ctx, sqlcgen.CountPlayQueueStartedInWorkspaceParams{
		WorkspaceID: workspaceID, DecidedAt: sql.NullInt64{Int64: since.Unix(), Valid: true},
	})
	return int(n), err
}

func (r *PlayQueueRepo) CountStartedOnTarget(ctx context.Context, playID string, targetType plays.TargetType, targetID string, since time.Time) (int, error) {
	n, err := r.q.CountPlayQueueStartedOnTarget(ctx, sqlcgen.CountPlayQueueStartedOnTargetParams{
		TargetType: string(targetType), TargetID: targetID, PlayID: playID, DecidedAt: sql.NullInt64{Int64: since.Unix(), Valid: true},
	})
	return int(n), err
}

func (r *PlayQueueRepo) LastStartedOutcomes(ctx context.Context, playID string, targetType plays.TargetType, targetID string, since time.Time) ([]plays.Trail, error) {
	rows, err := r.q.ListPlayQueueStartedOutcomes(ctx, sqlcgen.ListPlayQueueStartedOutcomesParams{
		TargetType: string(targetType), TargetID: targetID, PlayID: playID, DecidedAt: sql.NullInt64{Int64: since.Unix(), Valid: true},
	})
	if err != nil {
		return nil, err
	}
	out := make([]plays.Trail, 0, len(rows))
	for _, row := range rows {
		out = append(out, plays.Trail{State: plays.TrailState(row.State), LastError: row.LastError})
	}
	return out, nil
}

func (r *PlayQueueRepo) GetBreaker(ctx context.Context, playID string, targetType plays.TargetType, targetID string) (*plays.Breaker, error) {
	row, err := r.q.GetPlayBreaker(ctx, sqlcgen.GetPlayBreakerParams{PlayID: playID, TargetType: string(targetType), TargetID: targetID})
	if err != nil {
		return nil, fmt.Errorf("get the loop breaker of play %s on %s %s: %w", playID, targetType, targetID, notFoundIfNoRows(err))
	}
	return toBreaker(row), nil
}

func (r *PlayQueueRepo) GetBreakerByID(ctx context.Context, id string) (*plays.Breaker, error) {
	row, err := r.q.GetPlayBreakerByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get loop breaker %s: %w", id, notFoundIfNoRows(err))
	}
	return toBreaker(row), nil
}

func (r *PlayQueueRepo) ListTrippedBreakers(ctx context.Context, targetType plays.TargetType, targetID string) ([]*plays.Breaker, error) {
	rows, err := r.q.ListTrippedPlayBreakersByTarget(ctx, sqlcgen.ListTrippedPlayBreakersByTargetParams{TargetType: string(targetType), TargetID: targetID})
	if err != nil {
		return nil, err
	}
	out := make([]*plays.Breaker, 0, len(rows))
	for _, row := range rows {
		out = append(out, toBreaker(row))
	}
	return out, nil
}

func (r *PlayQueueRepo) SaveBreaker(ctx context.Context, b *plays.Breaker, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		var resetAt int64
		if b.ResetAt != nil {
			resetAt = b.ResetAt.Unix()
		}
		err := r.q.WithTx(tx).UpsertPlayBreaker(ctx, sqlcgen.UpsertPlayBreakerParams{
			ID: b.ID, WorkspaceID: b.WorkspaceID, ProjectID: b.ProjectID, PlayID: b.PlayID, PlayLabel: b.PlayLabel,
			TargetType: string(b.TargetType), TargetID: b.TargetID, Tripped: boolToInt(b.Tripped), Reason: b.Reason,
			TrippedAt: b.TrippedAt.Unix(), ResetBy: b.ResetBy, ResetAt: resetAt,
		})
		if err != nil {
			return fmt.Errorf("save loop breaker %s: %w", b.ID, classifyWriteErr(err))
		}
		return enqueuePlaysOutbox(ctx, tx, evts)
	})
}

func toBreaker(row sqlcgen.PlayBreaker) *plays.Breaker {
	b := &plays.Breaker{
		ID: row.ID, WorkspaceID: row.WorkspaceID, ProjectID: row.ProjectID, PlayID: row.PlayID, PlayLabel: row.PlayLabel,
		TargetType: plays.TargetType(row.TargetType), TargetID: row.TargetID, Tripped: row.Tripped == 1, Reason: row.Reason,
		TrippedAt: time.Unix(row.TrippedAt, 0).UTC(), ResetBy: row.ResetBy,
	}
	if row.ResetAt > 0 {
		at := time.Unix(row.ResetAt, 0).UTC()
		b.ResetAt = &at
	}
	return b
}
