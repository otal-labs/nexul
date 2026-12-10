-- A project's one token its CI sends test reports with (ADR 0280); only its SHA-256 is kept, and no row means reports are off.
CREATE TABLE IF NOT EXISTS ci_report_tokens (
    project_id TEXT    PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    token_hash TEXT    NOT NULL UNIQUE,
    created_by TEXT    NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL
);

-- Each suite's newest report on a commit, by its counts and failed tests only; a project keeps its newest 500.
CREATE TABLE IF NOT EXISTS ci_reports (
    id           TEXT    PRIMARY KEY,
    project_id   TEXT    NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    repository   TEXT    NOT NULL,
    commit_sha   TEXT    NOT NULL,
    branch       TEXT    NOT NULL DEFAULT '',
    suite        TEXT    NOT NULL,
    tests        INTEGER NOT NULL,
    passed       INTEGER NOT NULL,
    failed       INTEGER NOT NULL,
    skipped      INTEGER NOT NULL,
    pending      INTEGER NOT NULL,
    other        INTEGER NOT NULL,
    duration_ms  INTEGER NOT NULL DEFAULT 0,
    run_url      TEXT    NOT NULL DEFAULT '',
    failed_tests TEXT    NOT NULL DEFAULT '[]',
    created_at   INTEGER NOT NULL,
    -- Serves the replace of a suite's report on a commit and the ticket's read by head (CIReportsOn).
    UNIQUE (project_id, repository, commit_sha, suite)
);
-- Serves the ticket's read by linked branch (CIReportsOn).
CREATE INDEX IF NOT EXISTS idx_ci_reports_branch ON ci_reports(project_id, repository, branch);
-- Serves the prune of a project's oldest reports (PruneCIReports).
CREATE INDEX IF NOT EXISTS idx_ci_reports_created ON ci_reports(project_id, created_at, id);
