-- The rules the runs Nexul starts are held to (ADR 0510); none until someone adds one, so an upgrade changes no run. A
-- rule with no project_id holds every project of its workspace.
CREATE TABLE IF NOT EXISTS run_rules (
    id           TEXT    PRIMARY KEY,
    workspace_id TEXT    NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    project_id   TEXT    REFERENCES projects(id) ON DELETE CASCADE,
    kind         TEXT    NOT NULL,
    pattern      TEXT    NOT NULL,
    created_by   TEXT    NOT NULL,
    created_at   INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_run_rules_workspace ON run_rules(workspace_id);
CREATE INDEX IF NOT EXISTS idx_run_rules_project ON run_rules(project_id) WHERE project_id IS NOT NULL;

-- The agent sessions held to rules right now, so a computer that connects again drops the copies of those that ended.
CREATE TABLE IF NOT EXISTS run_holds (
    computer_id TEXT    NOT NULL REFERENCES pairing_computers(id) ON DELETE CASCADE,
    session_id  TEXT    NOT NULL,
    held_at     INTEGER NOT NULL,
    -- Its copy should be gone, but the computer was away when that was asked.
    ended       INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (computer_id, session_id)
) WITHOUT ROWID;
