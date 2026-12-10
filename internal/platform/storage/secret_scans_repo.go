package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/redact"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/secretscan"
)

var _ secretscan.Repo = (*SecretScansRepo)(nil)

// SecretScansRepo stores each repository's secret scan and what it found.
type SecretScansRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *SecretScansRepo) GetSetting(ctx context.Context, owner, repo string) (secretscan.Setting, error) {
	row, err := r.q.GetSecretScan(ctx, sqlcgen.GetSecretScanParams{Owner: owner, Repo: repo})
	if err != nil {
		return secretscan.Setting{}, fmt.Errorf("get secret scan %s/%s: %w", owner, repo, notFoundIfNoRows(err))
	}
	return toSecretScan(row), nil
}

func (r *SecretScansRepo) ListSettings(ctx context.Context, projectID string) ([]secretscan.Setting, error) {
	rows, err := r.q.ListSecretScansByProject(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list secret scans of project %s: %w", projectID, err)
	}
	out := make([]secretscan.Setting, 0, len(rows))
	for _, row := range rows {
		out = append(out, toSecretScan(row))
	}
	return out, nil
}

func toSecretScan(row sqlcgen.SecretScan) secretscan.Setting {
	s := secretscan.Setting{
		ProjectID: row.ProjectID, Owner: row.Owner, Repo: row.Repo, Enabled: row.Enabled != 0,
		ScannedCommit: row.ScannedCommit, Skipped: int(row.Skipped), SkipReason: row.SkipReason,
	}
	if row.ScannedAt.Valid {
		at := time.Unix(row.ScannedAt.Int64, 0).UTC()
		s.ScannedAt = &at
	}
	return s
}

func (r *SecretScansRepo) PutSetting(ctx context.Context, s secretscan.Setting, by string, at time.Time, ev eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).PutSecretScan(ctx, sqlcgen.PutSecretScanParams{
			ProjectID: s.ProjectID, Owner: s.Owner, Repo: s.Repo, Enabled: int64(boolInt(s.Enabled)), ChangedBy: by, ChangedAt: at.Unix(),
		})
		if err != nil {
			return fmt.Errorf("put secret scan %s/%s: %w", s.Owner, s.Repo, classifyWriteErr(err))
		}
		return insertOutboxRow(ctx, tx, ev.ID, ev.Topic, ev.Payload)
	})
}

func (r *SecretScansRepo) Record(ctx context.Context, s secretscan.Setting, commit string, at time.Time, found []secretscan.Finding, ev func([]secretscan.Finding) eventbus.OutboxEvent) ([]secretscan.Finding, error) {
	var fresh []secretscan.Finding
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		fresh = fresh[:0]
		for _, f := range found {
			n, err := q.InsertSecretFinding(ctx, sqlcgen.InsertSecretFindingParams{
				ID: f.ID, ProjectID: f.ProjectID, Owner: f.Owner, Repo: f.Repo, CommitSha: f.Commit, Path: f.Path,
				Line: int64(f.Line), Kind: string(f.Kind), Held: int64(boolInt(f.Held)), Excerpt: f.Excerpt, FoundAt: f.FoundAt.Unix(),
			})
			if err != nil {
				return fmt.Errorf("record secret finding in %s/%s: %w", f.Owner, f.Repo, err)
			}
			if n > 0 {
				fresh = append(fresh, f)
			}
		}
		err := q.MarkSecretScanned(ctx, sqlcgen.MarkSecretScannedParams{
			ScannedCommit: commit, ScannedAt: sql.NullInt64{Int64: at.Unix(), Valid: true}, Owner: s.Owner, Repo: s.Repo,
		})
		if err != nil {
			return fmt.Errorf("mark %s/%s scanned: %w", s.Owner, s.Repo, err)
		}
		if len(fresh) == 0 {
			return nil
		}
		e := ev(fresh)
		return insertOutboxRow(ctx, tx, e.ID, e.Topic, e.Payload)
	})
	return fresh, err
}

func (r *SecretScansRepo) Skip(ctx context.Context, owner, repo, reason string) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).SkipSecretScan(ctx, sqlcgen.SkipSecretScanParams{SkipReason: reason, Owner: owner, Repo: repo}); err != nil {
			return fmt.Errorf("count a skipped secret scan of %s/%s: %w", owner, repo, err)
		}
		return nil
	})
}

func (r *SecretScansRepo) Findings(ctx context.Context, projectID, owner, repo string, dismissed bool, w paging.Window) ([]secretscan.Finding, int, error) {
	total, err := r.q.CountSecretFindings(ctx, sqlcgen.CountSecretFindingsParams{ProjectID: projectID, Owner: owner, Repo: repo, Dismissed: boolInt(dismissed)})
	if err != nil {
		return nil, 0, fmt.Errorf("count secret findings of %s/%s: %w", owner, repo, err)
	}
	rows, err := r.q.ListSecretFindings(ctx, sqlcgen.ListSecretFindingsParams{
		ProjectID: projectID, Owner: owner, Repo: repo, Dismissed: boolInt(dismissed), Lim: int64(w.Limit), Off: int64(w.Offset),
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list secret findings of %s/%s: %w", owner, repo, err)
	}
	out := make([]secretscan.Finding, 0, len(rows))
	for _, row := range rows {
		out = append(out, toSecretFinding(sqlcgen.SecretFinding{
			ID: row.ID, ProjectID: row.ProjectID, Owner: row.Owner, Repo: row.Repo, CommitSha: row.CommitSha, Path: row.Path,
			Line: row.Line, Kind: row.Kind, Held: row.Held, Excerpt: row.Excerpt, FoundAt: row.FoundAt,
			DismissedBy: row.DismissedBy, DismissReason: row.DismissReason, DismissedAt: row.DismissedAt,
		}, row.DismissedByLogin))
	}
	return out, int(total), nil
}

func toSecretFinding(row sqlcgen.SecretFinding, byLogin string) secretscan.Finding {
	f := secretscan.Finding{
		ID: row.ID, ProjectID: row.ProjectID, Owner: row.Owner, Repo: row.Repo, Commit: row.CommitSha, Path: row.Path,
		Line: int(row.Line), Kind: redact.Kind(row.Kind), Held: row.Held != 0, Excerpt: row.Excerpt, FoundAt: time.Unix(row.FoundAt, 0).UTC(),
	}
	if row.DismissedAt.Valid {
		f.Dismissed = &secretscan.Dismissal{ByID: row.DismissedBy, ByLogin: byLogin, Reason: row.DismissReason, At: time.Unix(row.DismissedAt.Int64, 0).UTC()}
	}
	return f
}

func (r *SecretScansRepo) OpenCounts(ctx context.Context, projectID string) (map[string]int, error) {
	rows, err := r.q.CountOpenSecretFindingsByProject(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("count open secret findings of project %s: %w", projectID, err)
	}
	out := make(map[string]int, len(rows))
	for _, row := range rows {
		out[row.Owner+"/"+row.Repo] = int(row.Open)
	}
	return out, nil
}

func (r *SecretScansRepo) GetFinding(ctx context.Context, id string) (secretscan.Finding, error) {
	row, err := r.q.GetSecretFinding(ctx, id)
	if err != nil {
		return secretscan.Finding{}, fmt.Errorf("get secret finding %s: %w", id, notFoundIfNoRows(err))
	}
	return toSecretFinding(sqlcgen.SecretFinding{
		ID: row.ID, ProjectID: row.ProjectID, Owner: row.Owner, Repo: row.Repo, CommitSha: row.CommitSha, Path: row.Path,
		Line: row.Line, Kind: row.Kind, Held: row.Held, Excerpt: row.Excerpt, FoundAt: row.FoundAt,
		DismissedBy: row.DismissedBy, DismissReason: row.DismissReason, DismissedAt: row.DismissedAt,
	}, row.DismissedByLogin), nil
}

func (r *SecretScansRepo) SetDismissal(ctx context.Context, id string, d *secretscan.Dismissal, ev eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		n, err := q.RestoreSecretFinding(ctx, id)
		if d != nil {
			n, err = q.DismissSecretFinding(ctx, sqlcgen.DismissSecretFindingParams{
				DismissedBy: d.ByID, DismissReason: d.Reason, DismissedAt: sql.NullInt64{Int64: d.At.Unix(), Valid: true}, ID: id,
			})
		}
		if err != nil {
			return fmt.Errorf("set dismissal of secret finding %s: %w", id, err)
		}
		if n == 0 {
			return fmt.Errorf("secret finding %s: %w", id, apperrs.ErrNotFound)
		}
		return insertOutboxRow(ctx, tx, ev.ID, ev.Topic, ev.Payload)
	})
}
