package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ deploy.SleepRepo = (*StackSleepRepo)(nil)

// StackSleepRepo backs deploy.SleepRepo: the stack_sleep table.
type StackSleepRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *StackSleepRepo) CopiesOn(ctx context.Context, machine string) ([]deploy.CopyState, error) {
	rows, err := r.q.ListCopiesOnMachine(ctx, machine)
	if err != nil {
		return nil, fmt.Errorf("list branch copies on %s: %w", machine, err)
	}
	out := make([]deploy.CopyState, 0, len(rows))
	for _, row := range rows {
		out = append(out, toCopyState(row))
	}
	return out, nil
}

func (r *StackSleepRepo) CopiesOfContainers(ctx context.Context, containerIDs []string) (map[string]deploy.CopyState, error) {
	rows, err := r.q.ListCopySleepsByContainer(ctx, idsJSON(containerIDs))
	if err != nil {
		return nil, fmt.Errorf("list the copies of %d containers: %w", len(containerIDs), err)
	}
	out := make(map[string]deploy.CopyState, len(rows))
	for _, row := range rows {
		out[row.ContainerID] = toCopyState(sqlcgen.ListCopiesOnMachineRow{
			ID: row.ID, DerivedFrom: row.DerivedFrom, Branch: row.Branch, RequireLogin: row.RequireLogin, LastRequestAt: row.LastRequestAt, AsleepAt: row.AsleepAt, WakingAt: row.WakingAt, WakeError: row.WakeError,
		})
	}
	return out, nil
}

func (r *StackSleepRepo) StrayRoutesToClose(ctx context.Context, machine string, routes []deploy.GatewayRoute) ([]string, error) {
	//nolint:errcheck // A slice of structs of strings cannot fail to marshal.
	asked, _ := json.Marshal(routes)
	ids, err := r.q.ListStrayRoutesToClose(ctx, sqlcgen.ListStrayRoutesToCloseParams{Routes: string(asked), Machine: machine})
	if err != nil {
		return nil, fmt.Errorf("list the routes on %s that lead to no known container: %w", machine, err)
	}
	return ids, nil
}

func (r *StackSleepRepo) ClosedCopyNamed(ctx context.Context, name string) (bool, error) {
	n, err := r.q.CountClosedCopiesNamed(ctx, name)
	if err != nil {
		return false, fmt.Errorf("find a closed copy named %s: %w", name, err)
	}
	return n > 0, nil
}

func toCopyState(row sqlcgen.ListCopiesOnMachineRow) deploy.CopyState {
	c := deploy.CopyState{StackID: row.ID, BaseID: row.DerivedFrom, Branch: row.Branch, RequireLogin: row.RequireLogin != 0}
	if row.LastRequestAt.Valid {
		c.SleepState = toSleepState(row.LastRequestAt.Int64, row.AsleepAt, row.WakingAt, row.WakeError)
	}
	return c
}

func (r *StackSleepRepo) SleepOf(ctx context.Context, stackID string) (*deploy.SleepState, error) {
	row, err := r.q.GetStackSleep(ctx, stackID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the sleep of stack %s: %w", stackID, err)
	}
	return toSleepState(row.LastRequestAt, row.AsleepAt, row.WakingAt, row.WakeError), nil
}

func (r *StackSleepRepo) AsleepAmong(ctx context.Context, stackIDs []string) (map[string]bool, error) {
	ids, err := r.q.ListAsleepStacks(ctx, idsJSON(stackIDs))
	if err != nil {
		return nil, fmt.Errorf("list sleeping stacks: %w", err)
	}
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

func (r *StackSleepRepo) NoteRequests(ctx context.Context, stackIDs []string, at time.Time) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		for _, id := range stackIDs {
			if err := q.NoteStackRequest(ctx, sqlcgen.NoteStackRequestParams{StackID: id, At: at.Unix()}); err != nil {
				return fmt.Errorf("note a request to stack %s: %w", id, classifyWriteErr(err))
			}
		}
		return nil
	})
}

func (r *StackSleepRepo) FallAsleep(ctx context.Context, stackID string, idleSince, at time.Time, evts ...eventbus.OutboxEvent) (bool, error) {
	return r.change(ctx, stackID, evts, func(q *sqlcgen.Queries) (int64, error) {
		return q.PutStackToSleep(ctx, sqlcgen.PutStackToSleepParams{StackID: stackID, At: nullUnixPtr(&at), IdleSince: idleSince.Unix()})
	})
}

func (r *StackSleepRepo) StartWaking(ctx context.Context, stackID string, at, stale, retry time.Time) (bool, error) {
	return r.change(ctx, stackID, nil, func(q *sqlcgen.Queries) (int64, error) {
		return q.StartWakingStack(ctx, sqlcgen.StartWakingStackParams{StackID: stackID, At: nullUnixPtr(&at), Stale: nullUnixPtr(&stale), Retry: nullUnixPtr(&retry)})
	})
}

func (r *StackSleepRepo) WakeFailed(ctx context.Context, stackID, why string, evts ...eventbus.OutboxEvent) (bool, error) {
	return r.change(ctx, stackID, evts, func(q *sqlcgen.Queries) (int64, error) {
		return q.FailStackWake(ctx, sqlcgen.FailStackWakeParams{StackID: stackID, WakeError: why})
	})
}

func (r *StackSleepRepo) Awake(ctx context.Context, stackID string, at time.Time, evts ...eventbus.OutboxEvent) (bool, error) {
	return r.change(ctx, stackID, evts, func(q *sqlcgen.Queries) (int64, error) {
		n, err := q.WakeStackUp(ctx, sqlcgen.WakeStackUpParams{StackID: stackID, At: at.Unix()})
		if err != nil || n == 0 {
			return n, err
		}
		return n, q.RestartStackHeartbeats(ctx, sqlcgen.RestartStackHeartbeatsParams{StackID: stackID, Now: at.Unix()})
	})
}

func (r *StackSleepRepo) ForgetAwake(ctx context.Context, baseID string) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).ForgetAwakeCopies(ctx, baseID); err != nil {
			return fmt.Errorf("restart the idle time of %s's copies: %w", baseID, err)
		}
		return nil
	})
}

// change runs one guarded write; its events go out only when it found the row as it expected.
func (r *StackSleepRepo) change(ctx context.Context, stackID string, evts []eventbus.OutboxEvent, write func(*sqlcgen.Queries) (int64, error)) (changed bool, err error) {
	err = r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := write(r.q.WithTx(tx))
		if err != nil {
			return fmt.Errorf("change the sleep of stack %s: %w", stackID, classifyWriteErr(err))
		}
		if changed = n > 0; !changed {
			return nil
		}
		return insertOutboxRows(ctx, tx, evts)
	})
	return changed, err
}

func toSleepState(last int64, asleep, waking sql.NullInt64, wakeError string) *deploy.SleepState {
	return &deploy.SleepState{LastRequestAt: time.Unix(last, 0).UTC(), AsleepAt: unixPtrFromNull(asleep), WakingAt: unixPtrFromNull(waking), Error: wakeError}
}
