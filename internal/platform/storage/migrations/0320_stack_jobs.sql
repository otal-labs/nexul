-- A stack's cron jobs and their runs (ADR 0361). A job starts switched off, and this migration creates none.
CREATE TABLE IF NOT EXISTS stack_jobs (
    id           TEXT    PRIMARY KEY,
    stack_id     TEXT    NOT NULL REFERENCES stacks(id) ON DELETE CASCADE,
    name         TEXT    NOT NULL,
    cron         TEXT    NOT NULL,
    timezone     TEXT    NOT NULL,
    service      TEXT    NOT NULL,
    command      TEXT    NOT NULL,
    enabled      INTEGER NOT NULL DEFAULT 0,
    -- next_run_at is when it is due, NULL while it is off.
    next_run_at  INTEGER,
    created_at   INTEGER NOT NULL,
    updated_at   INTEGER NOT NULL
);

-- Serves a stack's jobs, oldest first.
CREATE INDEX IF NOT EXISTS idx_stack_jobs_stack ON stack_jobs(stack_id, created_at, id);
-- Serves the scheduler's soonest due job and the due batch; only switched-on jobs are ever due.
CREATE INDEX IF NOT EXISTS idx_stack_jobs_due ON stack_jobs(next_run_at, id) WHERE enabled = 1;

-- Each run keeps its job's name, so a deleted job's history still says whose it is; the stack's deletion takes it.
CREATE TABLE IF NOT EXISTS stack_job_runs (
    id           TEXT    PRIMARY KEY,
    stack_id     TEXT    NOT NULL REFERENCES stacks(id) ON DELETE CASCADE,
    job_id       TEXT    NOT NULL,
    job_name     TEXT    NOT NULL,
    service      TEXT    NOT NULL,
    status       TEXT    NOT NULL CHECK (status IN ('running', 'succeeded', 'failed')),
    -- exit_code is NULL while it runs and when the command never ended by itself; error then says why.
    exit_code    INTEGER,
    error        TEXT    NOT NULL DEFAULT '',
    output       TEXT    NOT NULL DEFAULT '',
    duration_ms  INTEGER NOT NULL DEFAULT 0,
    started_at   INTEGER NOT NULL,
    ended_at     INTEGER
);

-- Serves a stack's runs, newest first.
CREATE INDEX IF NOT EXISTS idx_stack_job_runs_stack ON stack_job_runs(stack_id, started_at, id);
-- Serves one job's runs newest first, its last run, and dropping the output of its older ones.
CREATE INDEX IF NOT EXISTS idx_stack_job_runs_job ON stack_job_runs(job_id, started_at, id);
-- Serves dropping the runs past 30 days.
CREATE INDEX IF NOT EXISTS idx_stack_job_runs_started ON stack_job_runs(started_at);
-- Serves finding what is running: a job's overlap, a deleted stack's, and what a restart cut off.
CREATE INDEX IF NOT EXISTS idx_stack_job_runs_running ON stack_job_runs(job_id, started_at) WHERE status = 'running';
