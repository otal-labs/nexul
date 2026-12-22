package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ deploy.JobRepo = (*StackJobsRepo)(nil)

// StackJobsRepo backs deploy.JobRepo: the stack_jobs and stack_job_runs tables.
type StackJobsRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *StackJobsRepo) CreateJob(ctx context.Context, j *deploy.StackJob, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).CreateStackJob(ctx, sqlcgen.CreateStackJobParams{
			ID: j.ID, StackID: j.StackID, Name: j.Name, Cron: j.Cron, Timezone: j.Timezone, Service: j.Service, Command: j.Command,
			Enabled: boolToInt(j.Enabled), NextRunAt: nullUnixPtr(j.NextRunAt), CreatedAt: j.CreatedAt.Unix(), UpdatedAt: j.UpdatedAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("insert job %s: %w", j.ID, classifyWriteErr(err))
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *StackJobsRepo) GetJob(ctx context.Context, id string) (*deploy.StackJob, error) {
	row, err := r.q.GetStackJob(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get job %s: %w", id, notFoundIfNoRows(err))
	}
	return toStackJob(row), nil
}

func (r *StackJobsRepo) ListJobs(ctx context.Context, stackID string) ([]*deploy.StackJob, error) {
	rows, err := r.q.ListStackJobs(ctx, stackID)
	if err != nil {
		return nil, fmt.Errorf("list jobs of stack %s: %w", stackID, err)
	}
	last, err := r.q.LastRunsOfStackJobs(ctx, stackID)
	if err != nil {
		return nil, fmt.Errorf("list last runs of stack %s: %w", stackID, err)
	}
	byJob := make(map[string]*deploy.JobRun, len(last))
	for _, row := range last {
		byJob[row.JobID] = toJobRun(sqlcgen.ListStackJobRunsRow(row))
	}
	out := make([]*deploy.StackJob, 0, len(rows))
	for _, row := range rows {
		j := toStackJob(row)
		j.LastRun = byJob[j.ID]
		out = append(out, j)
	}
	return out, nil
}

func (r *StackJobsRepo) UpdateJob(ctx context.Context, id string, change func(*deploy.StackJob, bool) (*deploy.JobRun, []eventbus.OutboxEvent, error)) (*deploy.StackJob, error) {
	var out *deploy.StackJob
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		row, err := q.GetStackJob(ctx, id)
		if err != nil {
			return fmt.Errorf("get job %s: %w", id, notFoundIfNoRows(err))
		}
		running, err := q.StackJobIsRunning(ctx, id)
		if err != nil {
			return fmt.Errorf("is job %s running: %w", id, err)
		}
		j := toStackJob(row)
		run, evts, err := change(j, running)
		if err != nil {
			return err
		}
		if _, err := q.UpdateStackJob(ctx, sqlcgen.UpdateStackJobParams{
			Name: j.Name, Cron: j.Cron, Timezone: j.Timezone, Service: j.Service, Command: j.Command, Enabled: boolToInt(j.Enabled),
			NextRunAt: nullUnixPtr(j.NextRunAt), UpdatedAt: j.UpdatedAt.Unix(), ID: id,
		}); err != nil {
			return fmt.Errorf("update job %s: %w", id, classifyWriteErr(err))
		}
		if run != nil {
			if err := q.InsertStackJobRun(ctx, sqlcgen.InsertStackJobRunParams{
				ID: run.ID, StackID: run.StackID, JobID: run.JobID, JobName: run.JobName, Service: run.Service,
				Status: string(run.Status), StartedAt: run.StartedAt.Unix(),
			}); err != nil {
				return fmt.Errorf("insert run of job %s: %w", id, classifyWriteErr(err))
			}
		}
		out = j
		return insertOutboxRows(ctx, tx, evts)
	})
	if errors.Is(err, deploy.ErrJobUnchanged) {
		return out, nil
	}
	return out, err
}

func (r *StackJobsRepo) DeleteJob(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).DeleteStackJob(ctx, id)
		if err := affectedOne(n, err, "delete job %s", id); err != nil {
			return err
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *StackJobsRepo) DueJobs(ctx context.Context, now time.Time) ([]*deploy.StackJob, error) {
	rows, err := r.q.DueStackJobs(ctx, nullUnixPtr(&now))
	if err != nil {
		return nil, fmt.Errorf("list due jobs: %w", err)
	}
	out := make([]*deploy.StackJob, 0, len(rows))
	for _, row := range rows {
		j := toStackJob(row.StackJob)
		j.WorkspaceArchived = row.WorkspaceArchived
		out = append(out, j)
	}
	return out, nil
}

func (r *StackJobsRepo) NextJobDue(ctx context.Context, now time.Time) (time.Time, bool, error) {
	v, err := r.q.NextStackJobDue(ctx, nullUnixPtr(&now))
	if err != nil {
		return time.Time{}, false, fmt.Errorf("next due job: %w", err)
	}
	n, ok, err := optionalInt(v)
	if err != nil || !ok {
		return time.Time{}, false, err
	}
	return time.Unix(n, 0).UTC(), true, nil
}

func (r *StackJobsRepo) FinishRun(ctx context.Context, run *deploy.JobRun, keepOutputs int, evts ...eventbus.OutboxEvent) error {
	var exit sql.NullInt64
	if run.ExitCode != nil {
		exit = sql.NullInt64{Int64: int64(*run.ExitCode), Valid: true}
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		n, err := q.FinishStackJobRun(ctx, sqlcgen.FinishStackJobRunParams{
			Status: string(run.Status), ExitCode: exit, Error: run.Error, Output: run.Output, DurationMs: run.DurationMS,
			EndedAt: nullUnixPtr(run.EndedAt), ID: run.ID,
		})
		if err != nil {
			return fmt.Errorf("finish run %s: %w", run.ID, classifyWriteErr(err))
		}
		if n == 0 {
			return nil
		}
		if err := q.DropOldStackJobOutput(ctx, sqlcgen.DropOldStackJobOutputParams{JobID: run.JobID, Keep: int64(keepOutputs - 1)}); err != nil {
			return fmt.Errorf("drop old output of job %s: %w", run.JobID, err)
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *StackJobsRepo) GetRun(ctx context.Context, id string) (*deploy.JobRun, error) {
	row, err := r.q.GetStackJobRun(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get job run %s: %w", id, notFoundIfNoRows(err))
	}
	run := toJobRun(sqlcgen.ListStackJobRunsRow{
		ID: row.ID, StackID: row.StackID, JobID: row.JobID, JobName: row.JobName, Service: row.Service,
		Status: row.Status, ExitCode: row.ExitCode, Error: row.Error, DurationMs: row.DurationMs, StartedAt: row.StartedAt, EndedAt: row.EndedAt,
	})
	run.Output = row.Output
	return run, nil
}

func (r *StackJobsRepo) ListRuns(ctx context.Context, stackID, jobID string, w paging.Window) ([]*deploy.JobRun, int, error) {
	if jobID != "" {
		return r.runsOfJob(ctx, stackID, jobID, w)
	}
	rows, err := r.q.ListStackJobRuns(ctx, sqlcgen.ListStackJobRunsParams{StackID: stackID, Limit: int64(w.Limit), Offset: int64(w.Offset)})
	if err != nil {
		return nil, 0, fmt.Errorf("list job runs of stack %s: %w", stackID, err)
	}
	total, err := r.q.CountStackJobRuns(ctx, stackID)
	if err != nil {
		return nil, 0, fmt.Errorf("count job runs of stack %s: %w", stackID, err)
	}
	out := make([]*deploy.JobRun, 0, len(rows))
	for _, row := range rows {
		out = append(out, toJobRun(row))
	}
	return out, int(total), nil
}

func (r *StackJobsRepo) runsOfJob(ctx context.Context, stackID, jobID string, w paging.Window) ([]*deploy.JobRun, int, error) {
	rows, err := r.q.ListRunsOfStackJob(ctx, sqlcgen.ListRunsOfStackJobParams{StackID: stackID, JobID: jobID, Limit: int64(w.Limit), Offset: int64(w.Offset)})
	if err != nil {
		return nil, 0, fmt.Errorf("list runs of job %s: %w", jobID, err)
	}
	total, err := r.q.CountRunsOfStackJob(ctx, sqlcgen.CountRunsOfStackJobParams{StackID: stackID, JobID: jobID})
	if err != nil {
		return nil, 0, fmt.Errorf("count runs of job %s: %w", jobID, err)
	}
	out := make([]*deploy.JobRun, 0, len(rows))
	for _, row := range rows {
		out = append(out, toJobRun(sqlcgen.ListStackJobRunsRow(row)))
	}
	return out, int(total), nil
}

func (r *StackJobsRepo) RunningBefore(ctx context.Context, at time.Time) ([]*deploy.JobRun, error) {
	rows, err := r.q.ListRunningStackJobRuns(ctx, at.Unix())
	if err != nil {
		return nil, fmt.Errorf("list running job runs: %w", err)
	}
	out := make([]*deploy.JobRun, 0, len(rows))
	for _, row := range rows {
		out = append(out, toJobRun(sqlcgen.ListStackJobRunsRow(row)))
	}
	return out, nil
}

func (r *StackJobsRepo) RunningOf(ctx context.Context, stackID string) ([]string, error) {
	runIDs, err := r.q.RunningStackJobRunIDs(ctx, stackID)
	if err != nil {
		return nil, fmt.Errorf("list running job runs of stack %s: %w", stackID, err)
	}
	return runIDs, nil
}

func (r *StackJobsRepo) PruneRuns(ctx context.Context, before time.Time) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).PruneStackJobRuns(ctx, before.Unix()); err != nil {
			return fmt.Errorf("prune job runs: %w", err)
		}
		return nil
	})
}

func toStackJob(row sqlcgen.StackJob) *deploy.StackJob {
	return &deploy.StackJob{
		ID: row.ID, StackID: row.StackID, Name: row.Name, Cron: row.Cron, Timezone: row.Timezone, Service: row.Service, Command: row.Command,
		Enabled: row.Enabled != 0, NextRunAt: unixPtrFromNull(row.NextRunAt), CreatedAt: time.Unix(row.CreatedAt, 0).UTC(),
		UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC(),
	}
}

func toJobRun(row sqlcgen.ListStackJobRunsRow) *deploy.JobRun {
	return &deploy.JobRun{
		ID: row.ID, StackID: row.StackID, JobID: row.JobID, JobName: row.JobName, Service: row.Service,
		Status: deploy.JobRunStatus(row.Status), ExitCode: optionalIntPtr(row.ExitCode), Error: row.Error, DurationMS: row.DurationMs,
		StartedAt: time.Unix(row.StartedAt, 0).UTC(), EndedAt: unixPtrFromNull(row.EndedAt),
	}
}
