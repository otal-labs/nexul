package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ deploy.LeftRepo = (*LeftCopiesRepo)(nil)

// LeftCopiesRepo backs deploy.LeftRepo: the left_stack_copies table.
type LeftCopiesRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *LeftCopiesRepo) NoteLeft(ctx context.Context, d *deploy.Deploy, slug string) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if err := q.DropLeftStackCopy(ctx, sqlcgen.DropLeftStackCopyParams{StackID: d.StackID, Machine: d.Target}); err != nil {
			return fmt.Errorf("forget the copy stack %s left on %s: %w", d.StackID, d.Target, err)
		}
		err := q.NoteLeftStackCopies(ctx, sqlcgen.NoteLeftStackCopiesParams{Slug: slug, DeployID: d.ID, Since: d.CreatedAt.Unix(), StackID: nullString(d.StackID), Target: d.Target})
		if err != nil {
			return fmt.Errorf("note what stack %s left behind: %w", d.StackID, err)
		}
		return nil
	})
}

func (r *LeftCopiesRepo) ListLeft(ctx context.Context) ([]deploy.LeftCopy, error) {
	rows, err := r.q.ListLeftStackCopies(ctx)
	if err != nil {
		return nil, fmt.Errorf("list what moved stacks left behind: %w", err)
	}
	out := make([]deploy.LeftCopy, 0, len(rows))
	for _, row := range rows {
		out = append(out, deploy.LeftCopy{StackID: row.StackID, Slug: row.Slug, Machine: row.Machine, DeployID: row.DeployID, Since: time.Unix(row.Since, 0).UTC()})
	}
	return out, nil
}

func (r *LeftCopiesRepo) DropLeft(ctx context.Context, stackID, machine string) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).DropLeftStackCopy(ctx, sqlcgen.DropLeftStackCopyParams{StackID: stackID, Machine: machine}); err != nil {
			return fmt.Errorf("forget the copy stack %s left on %s: %w", stackID, machine, err)
		}
		return nil
	})
}
