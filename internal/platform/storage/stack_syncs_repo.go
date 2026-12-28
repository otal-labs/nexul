package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/stacksync"
)

var _ stacksync.Repo = (*StackSyncsRepo)(nil)

// StackSyncsRepo stores the file each project's stacks are compared with.
type StackSyncsRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *StackSyncsRepo) Get(ctx context.Context, projectID string) (stacksync.Sync, error) {
	row, err := r.q.GetStackSync(ctx, projectID)
	if err != nil {
		return stacksync.Sync{}, fmt.Errorf("get stack sync of project %s: %w", projectID, notFoundIfNoRows(err))
	}
	return toStackSync(row), nil
}

func toStackSync(row sqlcgen.StackSync) stacksync.Sync {
	s := stacksync.Sync{
		ProjectID: row.ProjectID, Owner: row.Owner, Repo: row.Repo, Path: row.Path, Enabled: row.Enabled != 0, EnabledBy: row.EnabledBy,
		UpdatedAt: time.UnixMilli(row.UpdatedAt).UTC(), Commit: row.CommitSha, Differences: int(row.Differences), Error: row.LastError, Asked: row.Asked,
	}
	if row.ComparedAt.Valid {
		at := time.Unix(row.ComparedAt.Int64, 0).UTC()
		s.ComparedAt = &at
	}
	return s
}

// write runs do and stores ev with it.
func (r *StackSyncsRepo) write(ctx context.Context, what, projectID string, ev eventbus.OutboxEvent, do func(q *sqlcgen.Queries) error) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := do(r.q.WithTx(tx)); err != nil {
			return fmt.Errorf("%s stack sync of project %s: %w", what, projectID, classifyWriteErr(err))
		}
		return insertOutboxRow(ctx, tx, ev.ID, ev.Topic, ev.Payload)
	})
}

func (r *StackSyncsRepo) Put(ctx context.Context, s stacksync.Sync, ev eventbus.OutboxEvent) error {
	return r.write(ctx, "save", s.ProjectID, ev, func(q *sqlcgen.Queries) error {
		return q.PutStackSync(ctx, sqlcgen.PutStackSyncParams{
			ProjectID: s.ProjectID, Owner: s.Owner, Repo: s.Repo, Path: s.Path, Enabled: boolToInt(s.Enabled), EnabledBy: s.EnabledBy, UpdatedAt: s.UpdatedAt.UnixMilli(),
		})
	})
}

func (r *StackSyncsRepo) Delete(ctx context.Context, projectID string, ev eventbus.OutboxEvent) error {
	return r.write(ctx, "delete", projectID, ev, func(q *sqlcgen.Queries) error { return q.DeleteStackSync(ctx, projectID) })
}

func (r *StackSyncsRepo) Pushed(ctx context.Context, owner, repo, commit string) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).AskStackSync(ctx, sqlcgen.AskStackSyncParams{CommitSha: commit, Owner: owner, Repo: repo}); err != nil {
			return fmt.Errorf("note push to %s/%s: %w", owner, repo, err)
		}
		return nil
	})
}

func (r *StackSyncsRepo) Waiting(ctx context.Context) ([]stacksync.Sync, error) {
	rows, err := r.q.ListWaitingStackSyncs(ctx)
	if err != nil {
		return nil, fmt.Errorf("list waiting stack syncs: %w", err)
	}
	out := make([]stacksync.Sync, 0, len(rows))
	for _, row := range rows {
		out = append(out, toStackSync(row))
	}
	return out, nil
}

// Compared matches the settings s was read with: an outcome of a file since swapped for another says nothing of the new one,
// so it is neither stored nor announced.
func (r *StackSyncsRepo) Compared(ctx context.Context, s stacksync.Sync, at time.Time, differences int, failure string, ev eventbus.OutboxEvent) error {
	return r.whenUnchanged(ctx, "record", s.ProjectID, ev, func(q *sqlcgen.Queries) (int64, error) {
		return q.RecordStackSync(ctx, recorded(s, at, differences, failure))
	})
}

// Applied is Compared for stacks that were changed, which is announced whatever became of the settings meanwhile.
func (r *StackSyncsRepo) Applied(ctx context.Context, s stacksync.Sync, at time.Time, differences int, ev eventbus.OutboxEvent) error {
	return r.write(ctx, "record", s.ProjectID, ev, func(q *sqlcgen.Queries) error {
		_, err := q.RecordStackSync(ctx, recorded(s, at, differences, ""))
		return err
	})
}

func recorded(s stacksync.Sync, at time.Time, differences int, failure string) sqlcgen.RecordStackSyncParams {
	return sqlcgen.RecordStackSyncParams{
		Asked: s.Asked, At: sql.NullInt64{Int64: at.Unix(), Valid: true}, Differences: int64(differences), LastError: failure,
		ProjectID: s.ProjectID, UpdatedAt: s.UpdatedAt.UnixMilli(), EnabledBy: s.EnabledBy,
	}
}

func (r *StackSyncsRepo) Stop(ctx context.Context, s stacksync.Sync, why string, ev eventbus.OutboxEvent) error {
	return r.whenUnchanged(ctx, "stop", s.ProjectID, ev, func(q *sqlcgen.Queries) (int64, error) {
		return q.StopStackSync(ctx, sqlcgen.StopStackSyncParams{LastError: why, ProjectID: s.ProjectID, UpdatedAt: s.UpdatedAt.UnixMilli(), EnabledBy: s.EnabledBy})
	})
}

// whenUnchanged runs do and stores ev only when it matched the row, whose settings somebody may have changed since they were read.
func (r *StackSyncsRepo) whenUnchanged(ctx context.Context, what, projectID string, ev eventbus.OutboxEvent, do func(q *sqlcgen.Queries) (int64, error)) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := do(r.q.WithTx(tx))
		if err != nil {
			return fmt.Errorf("%s stack sync of project %s: %w", what, projectID, classifyWriteErr(err))
		}
		if n == 0 {
			return nil
		}
		return insertOutboxRow(ctx, tx, ev.ID, ev.Topic, ev.Payload)
	})
}
