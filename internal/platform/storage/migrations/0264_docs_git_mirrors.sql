-- A project's docs written as files to a path in one of its repositories (ADR 0301); no row or enabled 0 means off.
CREATE TABLE IF NOT EXISTS docs_git_mirrors (
    project_id  TEXT    PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    repository  TEXT    NOT NULL,
    path        TEXT    NOT NULL,
    enabled     INTEGER NOT NULL DEFAULT 0,
    -- The hash of the last file set tried, so a pass with nothing new pushes nothing; empty asks for a push.
    tried_hash  TEXT    NOT NULL DEFAULT '',
    pushed_at   INTEGER NOT NULL DEFAULT 0,
    pushed_docs INTEGER NOT NULL DEFAULT 0,
    last_error  TEXT    NOT NULL DEFAULT '',
    updated_by  TEXT    NOT NULL DEFAULT '',
    updated_at  INTEGER NOT NULL
);
