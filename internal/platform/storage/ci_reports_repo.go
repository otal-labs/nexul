package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/tickets"
)

var _ tickets.CIReportStore = (*TicketsRepo)(nil)

// CIReportsSince is when the project's report token was made.
func (r *TicketsRepo) CIReportsSince(ctx context.Context, projectID string) (time.Time, error) {
	at, err := r.q.CIReportTokenOfProject(ctx, projectID)
	if err != nil {
		return time.Time{}, fmt.Errorf("ci report token of project %s: %w", projectID, notFoundIfNoRows(err))
	}
	return time.Unix(at, 0).UTC(), nil
}

// SetCIReportToken replaces the project's token hash, or removes it when hash is empty.
func (r *TicketsRepo) SetCIReportToken(ctx context.Context, projectID, hash, by string, at time.Time) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if hash == "" {
			return q.DeleteCIReportToken(ctx, projectID)
		}
		err := q.UpsertCIReportToken(ctx, sqlcgen.UpsertCIReportTokenParams{ProjectID: projectID, TokenHash: hash, CreatedBy: by, CreatedAt: at.Unix()})
		if err != nil {
			return fmt.Errorf("set ci report token of project %s: %w", projectID, classifyWriteErr(err))
		}
		return nil
	})
}

// ProjectOfCIReportToken is the project whose token hashes to hash.
func (r *TicketsRepo) ProjectOfCIReportToken(ctx context.Context, hash string) (string, error) {
	id, err := r.q.ProjectOfCIReportToken(ctx, hash)
	if err != nil {
		return "", fmt.Errorf("project of ci report token: %w", notFoundIfNoRows(err))
	}
	return id, nil
}

// SaveCIReport replaces the suite's report on the commit, prunes the project past keep, and writes evts, in one transaction.
func (r *TicketsRepo) SaveCIReport(ctx context.Context, rep tickets.CIReport, keep int, evts ...eventbus.OutboxEvent) error {
	failed, err := json.Marshal(rep.FailedTests)
	if err != nil {
		return fmt.Errorf("encode ci report %s failed tests: %w", rep.ID, err)
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		err := q.UpsertCIReport(ctx, sqlcgen.UpsertCIReportParams{
			ID: rep.ID, ProjectID: rep.ProjectID, Repository: rep.Repository, CommitSha: rep.Commit, Branch: rep.Branch, Suite: rep.Suite,
			Tests: int64(rep.Tests), Passed: int64(rep.Passed), Failed: int64(rep.Failed), Skipped: int64(rep.Skipped),
			Pending: int64(rep.Pending), Other: int64(rep.Other), DurationMs: rep.DurationMS, RunUrl: rep.RunURL,
			FailedTests: string(failed), CreatedAt: rep.CreatedAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("save ci report %s: %w", rep.ID, classifyWriteErr(err))
		}
		if err := q.PruneCIReports(ctx, sqlcgen.PruneCIReportsParams{ProjectID: rep.ProjectID, Keep: int64(keep)}); err != nil {
			return fmt.Errorf("prune ci reports of project %s: %w", rep.ProjectID, err)
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

// CIReportsOn reads a project's reports on any of commits or branches of repositories, newest first.
func (r *TicketsRepo) CIReportsOn(ctx context.Context, projectID string, repositories, commits, branches []string) ([]tickets.CIReport, error) {
	rows, err := r.q.CIReportsOn(ctx, sqlcgen.CIReportsOnParams{
		ProjectID: projectID, Repositories: idsJSON(repositories), Commits: idsJSON(commits), Branches: idsJSON(branches),
	})
	if err != nil {
		return nil, fmt.Errorf("ci reports of project %s: %w", projectID, err)
	}
	out := make([]tickets.CIReport, 0, len(rows))
	for _, row := range rows {
		rep := tickets.CIReport{
			ID: row.ID, ProjectID: row.ProjectID, Repository: row.Repository, Commit: row.CommitSha, Branch: row.Branch, Suite: row.Suite,
			Tests: int(row.Tests), Passed: int(row.Passed), Failed: int(row.Failed), Skipped: int(row.Skipped), Pending: int(row.Pending),
			Other: int(row.Other), DurationMS: row.DurationMs, RunURL: row.RunUrl, CreatedAt: time.Unix(row.CreatedAt, 0).UTC(),
		}
		if err := json.Unmarshal([]byte(row.FailedTests), &rep.FailedTests); err != nil {
			return nil, fmt.Errorf("decode ci report %s failed tests: %w", row.ID, err)
		}
		out = append(out, rep)
	}
	return out, nil
}

// TicketsOnRepository names a project's tickets with a live pull request on repository whose head is commit, and those
// linked to branch on it.
func (r *TicketsRepo) TicketsOnRepository(ctx context.Context, projectID, repository, commit, branch string) (byHead, byBranch []string, err error) {
	byHead, err = r.q.TicketsWithPRHeadAt(ctx, sqlcgen.TicketsWithPRHeadAtParams{ProjectID: nullString(projectID), Repository: repository, CommitSha: commit})
	if err != nil {
		return nil, nil, fmt.Errorf("tickets with pull requests on %s@%s: %w", repository, commit, err)
	}
	if branch == "" {
		return byHead, nil, nil
	}
	byBranch, err = r.q.TicketsWithBranchOnRepository(ctx, sqlcgen.TicketsWithBranchOnRepositoryParams{ProjectID: nullString(projectID), Repository: repository, Branch: branch})
	if err != nil {
		return nil, nil, fmt.Errorf("tickets on branch %s of %s: %w", branch, repository, err)
	}
	return byHead, byBranch, nil
}
