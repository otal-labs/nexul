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

var _ deploy.CheckRepo = (*StackChecksRepo)(nil)

// StackChecksRepo backs deploy.CheckRepo: the stack_checks table, one row per check with its newest results.
type StackChecksRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *StackChecksRepo) CreateCheck(ctx context.Context, c *deploy.Check, evts ...eventbus.OutboxEvent) error {
	history, err := json.Marshal(c.History)
	if err != nil {
		return fmt.Errorf("encode history of check %s: %w", c.ID, err)
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).CreateStackCheck(ctx, sqlcgen.CreateStackCheckParams{
			ID: c.ID, StackID: c.StackID, Kind: string(c.Kind), Name: c.Name, Hostname: c.Hostname, Path: c.Path,
			TokenHash: c.TokenHash, IntervalSeconds: int64(c.IntervalSeconds), GraceSeconds: int64(c.GraceSeconds),
			Enabled: boolToInt(c.Enabled), Status: string(c.Status), NextRunAt: nullUnixPtr(c.NextRunAt), History: string(history),
			CreatedAt: c.CreatedAt.Unix(), UpdatedAt: c.UpdatedAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("insert check %s: %w", c.ID, classifyWriteErr(err))
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *StackChecksRepo) GetCheck(ctx context.Context, id string) (*deploy.Check, error) {
	row, err := r.q.GetStackCheck(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get check %s: %w", id, notFoundIfNoRows(err))
	}
	return toCheck(row)
}

func (r *StackChecksRepo) CheckByToken(ctx context.Context, hash string) (*deploy.Check, error) {
	row, err := r.q.GetStackCheckByToken(ctx, hash)
	if err != nil {
		return nil, fmt.Errorf("get check by token: %w", notFoundIfNoRows(err))
	}
	return toCheck(row)
}

func (r *StackChecksRepo) ListChecks(ctx context.Context, stackID string) ([]*deploy.Check, error) {
	rows, err := r.q.ListStackChecks(ctx, stackID)
	if err != nil {
		return nil, fmt.Errorf("list checks of stack %s: %w", stackID, err)
	}
	return toChecks(rows)
}

func (r *StackChecksRepo) CountChecksInWorkspace(ctx context.Context, workspaceID string) (int, error) {
	n, err := r.q.CountStackChecksInWorkspace(ctx, workspaceID)
	if err != nil {
		return 0, fmt.Errorf("count checks of workspace %s: %w", workspaceID, err)
	}
	return int(n), nil
}

func (r *StackChecksRepo) UpdateCheck(ctx context.Context, id string, change func(*deploy.Check) ([]eventbus.OutboxEvent, error)) (*deploy.Check, error) {
	var out *deploy.Check
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		row, err := q.GetStackCheck(ctx, id)
		if err != nil {
			return fmt.Errorf("get check %s: %w", id, notFoundIfNoRows(err))
		}
		c, err := toCheck(row)
		if err != nil {
			return err
		}
		evts, err := change(c)
		if err != nil {
			return err
		}
		history, err := json.Marshal(c.History)
		if err != nil {
			return fmt.Errorf("encode history of check %s: %w", id, err)
		}
		if _, err := q.UpdateStackCheck(ctx, sqlcgen.UpdateStackCheckParams{
			Name: c.Name, Path: c.Path, TokenHash: c.TokenHash, IntervalSeconds: int64(c.IntervalSeconds),
			GraceSeconds: int64(c.GraceSeconds), Enabled: boolToInt(c.Enabled), Status: string(c.Status), StatusCode: int64(c.StatusCode),
			CheckedAt: nullUnixPtr(c.CheckedAt), NextRunAt: nullUnixPtr(c.NextRunAt), FailStreak: int64(c.FailStreak),
			OkStreak: int64(c.OkStreak), FailingSince: nullUnixPtr(c.FailingSince), EpisodeID: c.EpisodeID,
			CertExpiresAt: nullUnixPtr(c.CertExpiresAt), CertWarned: int64(c.CertWarned), History: string(history),
			UpdatedAt: c.UpdatedAt.Unix(), ID: id,
		}); err != nil {
			return fmt.Errorf("update check %s: %w", id, classifyWriteErr(err))
		}
		if err := keepClosedEpisode(ctx, q, row, c); err != nil {
			return err
		}
		out = c
		return insertOutboxRows(ctx, tx, evts)
	})
	if errors.Is(err, deploy.ErrCheckUnchanged) {
		return out, nil
	}
	return out, err
}

func (r *StackChecksRepo) DeleteCheck(ctx context.Context, id string, at time.Time, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		row, err := q.GetStackCheck(ctx, id)
		if err != nil {
			return fmt.Errorf("delete check %s: %w", id, notFoundIfNoRows(err))
		}
		if err := keepEpisode(ctx, q, row, at.Unix()); err != nil {
			return err
		}
		n, err := q.DeleteStackCheck(ctx, id)
		if err := affectedOne(n, err, "delete check %s", id); err != nil {
			return err
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *StackChecksRepo) DueChecks(ctx context.Context, now time.Time, limit int) ([]*deploy.Check, error) {
	rows, err := r.q.DueStackChecks(ctx, sqlcgen.DueStackChecksParams{NextRunAt: sql.NullInt64{Int64: now.Unix(), Valid: true}, Limit: int64(limit)})
	if err != nil {
		return nil, fmt.Errorf("list due checks: %w", err)
	}
	out := make([]*deploy.Check, 0, len(rows))
	for _, row := range rows {
		c, err := toCheck(row.StackCheck)
		if err != nil {
			return nil, err
		}
		c.WorkspaceArchived = row.WorkspaceArchived
		out = append(out, c)
	}
	return out, nil
}

func (r *StackChecksRepo) NextCheckDue(ctx context.Context) (time.Time, bool, error) {
	v, err := r.q.NextStackCheckDue(ctx)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("next due check: %w", err)
	}
	n, ok, err := optionalInt(v)
	if err != nil || !ok {
		return time.Time{}, false, err
	}
	return time.Unix(n, 0).UTC(), true, nil
}

func (r *StackChecksRepo) ResumeChecks(ctx context.Context, now time.Time) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).ResumeStackChecks(ctx, now.Unix()); err != nil {
			return fmt.Errorf("resume checks: %w", err)
		}
		return nil
	})
}

func (r *StackChecksRepo) ReplanChecks(ctx context.Context, now time.Time) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).ReplanStackChecks(ctx, now.Unix()); err != nil {
			return fmt.Errorf("replan checks: %w", err)
		}
		return nil
	})
}

func (r *StackChecksRepo) UptimeReach(ctx context.Context) ([]deploy.CheckReach, error) {
	rows, err := r.q.ListUptimeReach(ctx)
	if err != nil {
		return nil, fmt.Errorf("list uptime checks' newest results: %w", err)
	}
	out := make([]deploy.CheckReach, 0, len(rows))
	for _, row := range rows {
		out = append(out, deploy.CheckReach{
			CheckID: row.ID, StackID: row.StackID, Machine: row.Machine, Hostname: row.Hostname, Status: deploy.CheckStatus(row.Status),
			FailStreak: int(row.FailStreak), Failing: row.FailingSince.Valid,
		})
	}
	return out, nil
}

func (r *StackChecksRepo) CheckPause(ctx context.Context) (*deploy.CheckPause, error) {
	row, err := r.q.GetStackCheckPause(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get the checks' pause: %w", err)
	}
	return &deploy.CheckPause{Since: time.Unix(row.PausedAt, 0).UTC(), EndedAt: unixPtrFromNull(row.EndedAt)}, nil
}

func (r *StackChecksRepo) SetCheckPause(ctx context.Context, p *deploy.CheckPause, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		write := q.ClearStackCheckPause
		if p != nil {
			write = func(ctx context.Context) error {
				return q.SetStackCheckPause(ctx, sqlcgen.SetStackCheckPauseParams{PausedAt: p.Since.Unix(), EndedAt: nullUnixPtr(p.EndedAt)})
			}
		}
		if err := write(ctx); err != nil {
			return fmt.Errorf("set the checks' pause: %w", err)
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func toChecks(rows []sqlcgen.StackCheck) ([]*deploy.Check, error) {
	out := make([]*deploy.Check, 0, len(rows))
	for _, row := range rows {
		c, err := toCheck(row)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

func toCheck(row sqlcgen.StackCheck) (*deploy.Check, error) {
	c := &deploy.Check{
		ID: row.ID, StackID: row.StackID, Kind: deploy.CheckKind(row.Kind), Name: row.Name, Hostname: row.Hostname, Path: row.Path,
		TokenHash: row.TokenHash, IntervalSeconds: int(row.IntervalSeconds), GraceSeconds: int(row.GraceSeconds),
		Enabled: row.Enabled != 0, Status: deploy.CheckStatus(row.Status), StatusCode: int(row.StatusCode),
		CheckedAt: unixPtrFromNull(row.CheckedAt), NextRunAt: unixPtrFromNull(row.NextRunAt), FailStreak: int(row.FailStreak),
		OkStreak: int(row.OkStreak), FailingSince: unixPtrFromNull(row.FailingSince), EpisodeID: row.EpisodeID,
		CertExpiresAt: unixPtrFromNull(row.CertExpiresAt), CertWarned: int(row.CertWarned),
		CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC(),
	}
	if err := json.Unmarshal([]byte(row.History), &c.History); err != nil {
		return nil, fmt.Errorf("decode history of check %s: %w", row.ID, err)
	}
	return c, nil
}

// keepClosedEpisode keeps an episode the change ended, by a recovery or by switching the check off, since the row
// forgets it and a status page's history reads it (ADR 0270). It ends at the check's last result.
func keepClosedEpisode(ctx context.Context, q *sqlcgen.Queries, before sqlcgen.StackCheck, after *deploy.Check) error {
	if after.EpisodeID == before.EpisodeID {
		return nil
	}
	ended := before.FailingSince.Int64
	if after.CheckedAt != nil && after.CheckedAt.Unix() > ended {
		ended = after.CheckedAt.Unix()
	}
	return keepEpisode(ctx, q, before, ended)
}

// keepEpisode keeps the open episode of row, if it has one, as ended at ended; a deleted check's ends at its delete,
// so its incident stays in a status page's history with the line an Owner wrote for it.
func keepEpisode(ctx context.Context, q *sqlcgen.Queries, row sqlcgen.StackCheck, ended int64) error {
	if !row.FailingSince.Valid || row.EpisodeID == "" {
		return nil
	}
	err := q.InsertCheckEpisode(ctx, sqlcgen.InsertCheckEpisodeParams{
		ID: row.EpisodeID, CheckID: row.ID, StackID: row.StackID, StartedAt: row.FailingSince.Int64, EndedAt: max(ended, row.FailingSince.Int64),
	})
	if err != nil {
		return fmt.Errorf("keep episode %s of check %s: %w", row.EpisodeID, row.ID, err)
	}
	return nil
}
