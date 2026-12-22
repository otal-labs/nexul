-- The file a project's stacks are compared with, off until a person switches it on (ADR 0450); it goes with the
-- repository's attachment. asked counts what asked for a comparison, compared what the last one had seen of it.
CREATE TABLE IF NOT EXISTS stack_syncs (
    project_id  TEXT    PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    owner       TEXT    NOT NULL,
    repo        TEXT    NOT NULL,
    path        TEXT    NOT NULL,
    enabled     INTEGER NOT NULL DEFAULT 0,
    enabled_by  TEXT    NOT NULL DEFAULT '',
    updated_at  INTEGER NOT NULL,
    commit_sha  TEXT    NOT NULL DEFAULT '',
    asked       INTEGER NOT NULL DEFAULT 0,
    compared    INTEGER NOT NULL DEFAULT 0,
    compared_at INTEGER,
    differences INTEGER NOT NULL DEFAULT 0,
    last_error  TEXT    NOT NULL DEFAULT '',
    FOREIGN KEY (owner, repo) REFERENCES project_repos(owner, name) ON DELETE CASCADE
);
-- Serves the attachment's cascade and a push finding the sync that reads it.
CREATE INDEX IF NOT EXISTS idx_stack_syncs_repo ON stack_syncs(owner, repo);
