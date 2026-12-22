-- name: CreateStackJob :exec
INSERT INTO stack_jobs (id, stack_id, name, cron, timezone, service, command, enabled, next_run_at, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetStackJob :one
SELECT * FROM stack_jobs WHERE id = ?;

-- name: ListStackJobs :many
SELECT * FROM stack_jobs WHERE stack_id = ? ORDER BY created_at, id;

-- name: UpdateStackJob :execrows
UPDATE stack_jobs SET name = ?, cron = ?, timezone = ?, service = ?, command = ?, enabled = ?, next_run_at = ?, updated_at = ?
WHERE id = ?;

-- name: DeleteStackJob :execrows
DELETE FROM stack_jobs WHERE id = ?;

-- name: DueStackJobs :many
SELECT sqlc.embed(j), EXISTS (
    SELECT 1 FROM stacks s JOIN projects p ON p.id = s.project_id JOIN workspaces w ON w.id = p.workspace_id
    WHERE s.id = j.stack_id AND w.archived_at IS NOT NULL) AS workspace_archived
FROM stack_jobs j WHERE j.enabled = 1 AND j.next_run_at <= ? ORDER BY j.next_run_at, j.id;

-- name: NextStackJobDue :one
SELECT MIN(next_run_at) FROM stack_jobs WHERE enabled = 1 AND next_run_at > ?;

-- name: InsertStackJobRun :exec
INSERT INTO stack_job_runs (id, stack_id, job_id, job_name, service, status, error, started_at, ended_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: StackJobIsRunning :one
SELECT EXISTS (SELECT 1 FROM stack_job_runs WHERE job_id = ? AND status = 'running');

-- name: FinishStackJobRun :execrows
UPDATE stack_job_runs SET status = ?, exit_code = ?, error = ?, output = ?, duration_ms = ?, ended_at = ?
WHERE id = ? AND status = 'running';

-- name: DropOldStackJobOutput :exec
UPDATE stack_job_runs SET output = '' WHERE stack_job_runs.job_id = sqlc.arg(job_id) AND output <> '' AND started_at < (
    SELECT r.started_at FROM stack_job_runs r WHERE r.job_id = sqlc.arg(job_id) ORDER BY r.started_at DESC, r.id DESC LIMIT 1 OFFSET sqlc.arg(keep)
);

-- name: ListRunningStackJobRuns :many
SELECT id, stack_id, job_id, job_name, service, status, exit_code, error, duration_ms, started_at, ended_at
FROM stack_job_runs WHERE status = 'running' AND started_at < ? ORDER BY started_at, id;

-- name: RunningStackJobRunIDs :many
SELECT id FROM stack_job_runs WHERE status = 'running' AND stack_id = ?;

-- name: GetStackJobRun :one
SELECT * FROM stack_job_runs WHERE id = ?;

-- name: ListStackJobRuns :many
SELECT id, stack_id, job_id, job_name, service, status, exit_code, error, duration_ms, started_at, ended_at
FROM stack_job_runs WHERE stack_id = ? ORDER BY started_at DESC, id DESC LIMIT ? OFFSET ?;

-- name: CountStackJobRuns :one
SELECT COUNT(*) FROM stack_job_runs WHERE stack_id = ?;

-- name: ListRunsOfStackJob :many
SELECT id, stack_id, job_id, job_name, service, status, exit_code, error, duration_ms, started_at, ended_at
FROM stack_job_runs WHERE stack_id = ? AND job_id = ? ORDER BY started_at DESC, id DESC LIMIT ? OFFSET ?;

-- name: CountRunsOfStackJob :one
SELECT COUNT(*) FROM stack_job_runs WHERE stack_id = ? AND job_id = ?;

-- name: LastRunsOfStackJobs :many
SELECT r.id, r.stack_id, r.job_id, r.job_name, r.service, r.status, r.exit_code, r.error, r.duration_ms, r.started_at, r.ended_at
FROM stack_jobs j JOIN stack_job_runs r ON r.id = (
    SELECT l.id FROM stack_job_runs l WHERE l.job_id = j.id ORDER BY l.started_at DESC, l.id DESC LIMIT 1
)
WHERE j.stack_id = ?;

-- name: PruneStackJobRuns :exec
DELETE FROM stack_job_runs WHERE started_at < ?;
