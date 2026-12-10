-- One export of one project to a zip, written in the background as the person who started it, who alone downloads it
-- until expires_at; the loop then deletes the file and keeps the row as history (ADR 0233). The counts are what the
-- zip holds, and size its bytes.
CREATE TABLE IF NOT EXISTS project_exports (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    project_id   TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    state        TEXT NOT NULL CHECK (state IN ('queued', 'completed', 'failed', 'expired')),
    created_by   TEXT NOT NULL,
    tickets      INTEGER NOT NULL DEFAULT 0,
    comments     INTEGER NOT NULL DEFAULT 0,
    docs         INTEGER NOT NULL DEFAULT 0,
    files        INTEGER NOT NULL DEFAULT 0,
    size         INTEGER NOT NULL DEFAULT 0,
    error        TEXT NOT NULL DEFAULT '',
    created_at   INTEGER NOT NULL,
    updated_at   INTEGER NOT NULL,
    expires_at   INTEGER
);

-- Serves the Export page's list: a workspace's exports, newest first.
CREATE INDEX IF NOT EXISTS idx_project_exports_workspace ON project_exports(workspace_id, created_at, id);

-- A workspace runs one export at a time, so a second start conflicts instead of queueing a copy.
CREATE UNIQUE INDEX IF NOT EXISTS idx_project_exports_open ON project_exports(workspace_id) WHERE state = 'queued';

-- Serves the loop's pass: the exports still to write and the files still to expire.
CREATE INDEX IF NOT EXISTS idx_project_exports_live ON project_exports(created_at, id) WHERE state IN ('queued', 'completed');
