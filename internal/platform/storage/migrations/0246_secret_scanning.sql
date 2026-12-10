-- A repository's secret scan, off until an Owner turns it on (ADR 0283); it goes with the repository's attachment.
CREATE TABLE IF NOT EXISTS secret_scans (
    project_id     TEXT    NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    owner          TEXT    NOT NULL,
    repo           TEXT    NOT NULL,
    enabled        INTEGER NOT NULL DEFAULT 0,
    changed_by     TEXT    NOT NULL DEFAULT '',
    changed_at     INTEGER NOT NULL,
    scanned_commit TEXT    NOT NULL DEFAULT '',
    scanned_at     INTEGER,
    skipped        INTEGER NOT NULL DEFAULT 0,
    skip_reason    TEXT    NOT NULL DEFAULT '',
    UNIQUE (owner, repo),
    FOREIGN KEY (owner, repo) REFERENCES project_repos(owner, name) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_secret_scans_project ON secret_scans(project_id);

-- What a scan found, never the value: one row per repository, commit, file, line and kind, so a dismissed one stays so.
CREATE TABLE IF NOT EXISTS secret_findings (
    id             TEXT    PRIMARY KEY,
    project_id     TEXT    NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    owner          TEXT    NOT NULL,
    repo           TEXT    NOT NULL,
    commit_sha     TEXT    NOT NULL,
    path           TEXT    NOT NULL,
    line           INTEGER NOT NULL,
    kind           TEXT    NOT NULL,
    held           INTEGER NOT NULL DEFAULT 0,
    excerpt        TEXT    NOT NULL DEFAULT '',
    found_at       INTEGER NOT NULL,
    dismissed_by   TEXT    NOT NULL DEFAULT '',
    dismiss_reason TEXT    NOT NULL DEFAULT '',
    dismissed_at   INTEGER,
    UNIQUE (owner, repo, commit_sha, path, line, kind)
);
-- Serves a repository's open findings, newest first, and the count project_get shows.
CREATE INDEX IF NOT EXISTS idx_secret_findings_repo ON secret_findings(project_id, owner, repo, dismissed_at, found_at DESC);
