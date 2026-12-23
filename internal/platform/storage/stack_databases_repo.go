package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ deploy.DatabaseRepo = (*StackDatabasesRepo)(nil)

// StackDatabasesRepo backs deploy.DatabaseRepo: a database stack's backup settings, its dumps and its restores.
type StackDatabasesRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *StackDatabasesRepo) Settings(ctx context.Context, stackID string) (*deploy.DatabaseSettings, error) {
	return stackDatabase(ctx, r.q, stackID)
}

func stackDatabase(ctx context.Context, q *sqlcgen.Queries, stackID string) (*deploy.DatabaseSettings, error) {
	row, err := q.GetStackDatabase(ctx, stackID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get database of stack %s: %w", stackID, err)
	}
	return toDatabaseSettings(row)
}

func upsertStackDatabase(ctx context.Context, q *sqlcgen.Queries, s *deploy.DatabaseSettings) error {
	leftovers, err := encodeList(s.Leftovers)
	if err != nil {
		return err
	}
	err = q.UpsertStackDatabase(ctx, sqlcgen.UpsertStackDatabaseParams{
		Retried: boolToInt(s.Retried), Tidy: boolToInt(s.Untidy), Leftovers: leftovers,
		StackID: s.StackID, Engine: s.Engine, Service: s.Service, Enabled: boolToInt(s.Enabled), Keep: int64(s.Keep),
		NextRunAt: nullUnixPtr(s.NextRunAt), MissedRunAt: nullUnixPtr(s.MissedRunAt), Failing: boolToInt(s.Failing), UpdatedAt: s.UpdatedAt.Unix(),
	})
	if err != nil {
		return fmt.Errorf("save database of stack %s: %w", s.StackID, classifyWriteErr(err))
	}
	return nil
}

func (r *StackDatabasesRepo) ChangeSettings(ctx context.Context, fresh deploy.DatabaseSettings, change func(*deploy.DatabaseSettings) (*deploy.Dump, []eventbus.OutboxEvent, error)) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		s, err := stackDatabase(ctx, q, fresh.StackID)
		if err != nil {
			return err
		}
		if s == nil {
			s = &fresh
		}
		dump, evts, err := change(s)
		if err != nil {
			return err
		}
		if err := upsertStackDatabase(ctx, q, s); err != nil {
			return err
		}
		if dump != nil {
			if err := insertDump(ctx, q, dump); err != nil {
				return err
			}
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func insertDump(ctx context.Context, q *sqlcgen.Queries, d *deploy.Dump) error {
	err := q.InsertStackDatabaseDump(ctx, sqlcgen.InsertStackDatabaseDumpParams{
		ID: d.ID, StackID: d.StackID, Engine: d.Engine, Machine: d.Machine, Slug: d.Slug, File: d.File, Origin: string(d.Origin),
		Status: string(d.Status), Error: d.Error, StartedBy: d.StartedBy, StartedAt: d.StartedAt.Unix(), EndedAt: nullUnixPtr(d.EndedAt),
	})
	if err != nil {
		return fmt.Errorf("insert dump %s: %w", d.ID, classifyWriteErr(err))
	}
	return nil
}

func (r *StackDatabasesRepo) Due(ctx context.Context, now time.Time) ([]*deploy.DatabaseSettings, error) {
	rows, err := r.q.DueStackDatabases(ctx, nullUnixPtr(&now))
	if err != nil {
		return nil, fmt.Errorf("list due database backups: %w", err)
	}
	return toAllDatabaseSettings(rows)
}

func (r *StackDatabasesRepo) Untidy(ctx context.Context) ([]*deploy.DatabaseSettings, error) {
	rows, err := r.q.UntidyStackDatabases(ctx)
	if err != nil {
		return nil, fmt.Errorf("list databases to tidy: %w", err)
	}
	return toAllDatabaseSettings(rows)
}

func toAllDatabaseSettings(rows []sqlcgen.StackDatabase) ([]*deploy.DatabaseSettings, error) {
	out := make([]*deploy.DatabaseSettings, 0, len(rows))
	for _, row := range rows {
		s, err := toDatabaseSettings(row)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

func (r *StackDatabasesRepo) NextDue(ctx context.Context, now time.Time) (time.Time, bool, error) {
	v, err := r.q.NextStackDatabaseDue(ctx, nullUnixPtr(&now))
	if err != nil {
		return time.Time{}, false, fmt.Errorf("next due database backup: %w", err)
	}
	n, ok, err := optionalInt(v)
	if err != nil || !ok {
		return time.Time{}, false, err
	}
	return time.Unix(n, 0).UTC(), true, nil
}

func (r *StackDatabasesRepo) SaveDump(ctx context.Context, d *deploy.Dump, change func(*deploy.DatabaseSettings) []eventbus.OutboxEvent) error {
	says, err := encodeList(d.Says)
	if err != nil {
		return err
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if _, err := q.UpdateStackDatabaseDump(ctx, sqlcgen.UpdateStackDatabaseDumpParams{
			Object: d.Object, BucketError: d.BucketError, Status: string(d.Status), Error: d.Error, Says: says, SizeBytes: d.SizeBytes, DataBytes: d.DataBytes,
			Sha256: d.SHA256, Tables: int64(d.Tables), EndedAt: nullUnixPtr(d.EndedAt), ID: d.ID,
		}); err != nil {
			return fmt.Errorf("update dump %s: %w", d.ID, classifyWriteErr(err))
		}
		s, err := stackDatabase(ctx, q, d.StackID)
		if err != nil || s == nil {
			return err
		}
		evts := change(s)
		if err := upsertStackDatabase(ctx, q, s); err != nil {
			return err
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *StackDatabasesRepo) GetDump(ctx context.Context, id string) (*deploy.Dump, error) {
	row, err := r.q.GetStackDatabaseDump(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get dump %s: %w", id, notFoundIfNoRows(err))
	}
	return toDump(row)
}

func (r *StackDatabasesRepo) ListDumps(ctx context.Context, stackID string, limit int) ([]*deploy.Dump, error) {
	rows, err := r.q.ListStackDatabaseDumps(ctx, sqlcgen.ListStackDatabaseDumpsParams{StackID: stackID, Limit: int64(limit)})
	return toDumps(rows, err)
}

func (r *StackDatabasesRepo) RunningDumps(ctx context.Context) ([]*deploy.Dump, error) {
	rows, err := r.q.ListRunningStackDatabaseDumps(ctx)
	return toDumps(rows, err)
}

func (r *StackDatabasesRepo) DeleteDump(ctx context.Context, id string) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).DeleteStackDatabaseDump(ctx, id); err != nil {
			return fmt.Errorf("delete dump %s: %w", id, err)
		}
		return nil
	})
}

func (r *StackDatabasesRepo) ExpiredDumps(ctx context.Context, now, orphansUntil time.Time) ([]*deploy.Dump, error) {
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		return r.q.WithTx(tx).ExpireOrphanedStackDatabaseDumps(ctx, nullUnixPtr(&orphansUntil))
	})
	if err != nil {
		return nil, fmt.Errorf("date the dumps of deleted stacks: %w", err)
	}
	rows, err := r.q.ListExpiredStackDatabaseDumps(ctx, nullUnixPtr(&now))
	return toDumps(rows, err)
}

func (r *StackDatabasesRepo) StartRestore(ctx context.Context, x *deploy.DatabaseRestore, keep int, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if err := q.InsertStackDatabaseRestore(ctx, sqlcgen.InsertStackDatabaseRestoreParams{
			ID: x.ID, StackID: x.StackID, DumpID: x.DumpID, DumpAt: x.DumpAt.Unix(), Step: x.Step, Status: string(x.Status),
			StartedBy: x.StartedBy, StartedAt: x.StartedAt.Unix(),
		}); err != nil {
			return fmt.Errorf("insert restore %s: %w", x.ID, classifyWriteErr(err))
		}
		if err := q.MarkStackDatabaseUntidy(ctx, x.StackID); err != nil {
			return fmt.Errorf("mark the database of stack %s to tidy: %w", x.StackID, err)
		}
		if err := q.DropOldStackDatabaseRestores(ctx, sqlcgen.DropOldStackDatabaseRestoresParams{StackID: x.StackID, Keep: int64(keep)}); err != nil {
			return fmt.Errorf("drop old restores of stack %s: %w", x.StackID, err)
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *StackDatabasesRepo) SaveRestore(ctx context.Context, x *deploy.DatabaseRestore, evts ...eventbus.OutboxEvent) error {
	says, err := encodeList(x.Says)
	if err != nil {
		return err
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).UpdateStackDatabaseRestore(ctx, sqlcgen.UpdateStackDatabaseRestoreParams{
			BeforeDumpID: x.BeforeDumpID, Step: x.Step, Status: string(x.Status), Error: x.Error, Says: says, EndedAt: nullUnixPtr(x.EndedAt), ID: x.ID,
		})
		if err != nil {
			return fmt.Errorf("update restore %s: %w", x.ID, classifyWriteErr(err))
		}
		if n == 0 {
			return nil
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *StackDatabasesRepo) LastRestore(ctx context.Context, stackID string) (*deploy.DatabaseRestore, error) {
	row, err := r.q.LastStackDatabaseRestore(ctx, stackID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("last restore of stack %s: %w", stackID, err)
	}
	return toDatabaseRestore(row)
}

func (r *StackDatabasesRepo) RunningRestores(ctx context.Context) ([]*deploy.DatabaseRestore, error) {
	rows, err := r.q.ListRunningStackDatabaseRestores(ctx)
	if err != nil {
		return nil, fmt.Errorf("list running restores: %w", err)
	}
	out := make([]*deploy.DatabaseRestore, 0, len(rows))
	for _, row := range rows {
		x, err := toDatabaseRestore(row)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, nil
}

func encodeList[T any](list []T) (string, error) {
	if len(list) == 0 {
		return "", nil
	}
	b, err := json.Marshal(list)
	return string(b), err
}

func decodeList[T any](text string) (out []T, err error) {
	if text == "" {
		return nil, nil
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		return nil, fmt.Errorf("%w: a list kept for a database cannot be read: %w", apperrs.ErrInvalid, err)
	}
	return out, nil
}

func toDatabaseSettings(row sqlcgen.StackDatabase) (*deploy.DatabaseSettings, error) {
	leftovers, err := decodeList[deploy.DatabaseLeftover](row.Leftovers)
	return &deploy.DatabaseSettings{
		Retried: row.Retried != 0, Untidy: row.Tidy != 0, Leftovers: leftovers,
		StackID: row.StackID, Engine: row.Engine, Service: row.Service, Enabled: row.Enabled != 0, Keep: int(row.Keep),
		NextRunAt: unixPtrFromNull(row.NextRunAt), MissedRunAt: unixPtrFromNull(row.MissedRunAt), Failing: row.Failing != 0,
		UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC(),
	}, err
}

func toDump(row sqlcgen.StackDatabaseDump) (*deploy.Dump, error) {
	says, err := decodeList[string](row.Says)
	return &deploy.Dump{
		ID: row.ID, StackID: row.StackID, Engine: row.Engine, Machine: row.Machine, Slug: row.Slug, File: row.File, Object: row.Object,
		BucketError: row.BucketError, Origin: deploy.DumpOrigin(row.Origin), Status: deploy.DumpStatus(row.Status), Error: row.Error, Says: says,
		SizeBytes: row.SizeBytes, DataBytes: row.DataBytes, SHA256: row.Sha256, Tables: int(row.Tables), StartedBy: row.StartedBy,
		StartedAt: time.Unix(row.StartedAt, 0).UTC(), EndedAt: unixPtrFromNull(row.EndedAt), ExpiresAt: unixPtrFromNull(row.ExpiresAt),
	}, err
}

func toDumps(rows []sqlcgen.StackDatabaseDump, err error) ([]*deploy.Dump, error) {
	if err != nil {
		return nil, fmt.Errorf("list dumps: %w", err)
	}
	out := make([]*deploy.Dump, 0, len(rows))
	for _, row := range rows {
		d, err := toDump(row)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

func toDatabaseRestore(row sqlcgen.StackDatabaseRestore) (*deploy.DatabaseRestore, error) {
	says, err := decodeList[string](row.Says)
	return &deploy.DatabaseRestore{
		ID: row.ID, StackID: row.StackID, DumpID: row.DumpID, DumpAt: time.Unix(row.DumpAt, 0).UTC(), BeforeDumpID: row.BeforeDumpID,
		Step: row.Step, Status: deploy.DumpStatus(row.Status), Error: row.Error, Says: says, StartedBy: row.StartedBy,
		StartedAt: time.Unix(row.StartedAt, 0).UTC(), EndedAt: unixPtrFromNull(row.EndedAt),
	}, err
}
