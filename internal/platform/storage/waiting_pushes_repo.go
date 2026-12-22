package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

// KeepPush implements deploy.Repo; it replaces the stack's older one.
func (r *DeploysRepo) KeepPush(ctx context.Context, p deploy.WaitingPush, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).KeepWaitingPush(ctx, sqlcgen.KeepWaitingPushParams{StackID: p.StackID, Ref: p.Ref, RuleName: p.RuleName, DeployID: p.DeployID, CreatedAt: time.Now().Unix()})
		if err != nil {
			return fmt.Errorf("keep the waiting push of stack %s: %w", p.StackID, classifyWriteErr(err))
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *DeploysRepo) WaitingPush(ctx context.Context, stackID string) (*deploy.WaitingPush, error) {
	row, err := r.q.GetWaitingPush(ctx, stackID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("waiting push of stack %s: %w", stackID, apperrs.ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("get the waiting push of stack %s: %w", stackID, err)
	}
	p := row.WaitingPush
	return &deploy.WaitingPush{StackID: p.StackID, Ref: p.Ref, RuleName: p.RuleName, DeployID: p.DeployID, Since: time.Unix(p.CreatedAt, 0).UTC(), Missed: p.Missed != 0, WorkspaceArchived: row.WorkspaceArchived}, nil
}

func (r *DeploysRepo) StacksWithWaitingPush(ctx context.Context) ([]string, error) {
	ids, err := r.q.ListWaitingPushStacks(ctx)
	if err != nil {
		return nil, fmt.Errorf("list waiting pushes: %w", err)
	}
	return ids, nil
}

func (r *DeploysRepo) DropPush(ctx context.Context, stackID string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).DropWaitingPush(ctx, stackID); err != nil {
			return fmt.Errorf("drop the waiting push of stack %s: %w", stackID, err)
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}
