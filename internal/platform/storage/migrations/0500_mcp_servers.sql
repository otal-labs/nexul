-- MCP servers outside Nexul that a workspace's plays may use through it (ADR 0530); url and secret are sealed. tools is
-- what the server offers beside what a person last read of it.
CREATE TABLE IF NOT EXISTS mcp_servers (
    id           TEXT    PRIMARY KEY,
    workspace_id TEXT    NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name         TEXT    NOT NULL,
    url          TEXT    NOT NULL,
    header       TEXT    NOT NULL,
    secret       TEXT    NOT NULL DEFAULT '',
    enabled      INTEGER NOT NULL DEFAULT 1,
    tools        TEXT    NOT NULL DEFAULT '[]',
    left_out     INTEGER NOT NULL DEFAULT 0,
    last_error   TEXT    NOT NULL DEFAULT '',
    checked_at   INTEGER NOT NULL DEFAULT 0,
    added_by     TEXT    NOT NULL,
    created_at   INTEGER NOT NULL,
    updated_at   INTEGER NOT NULL,
    UNIQUE (workspace_id, name)
);

-- The servers each play lists. A removed server's row stays, with its name, so the play's next run says it is missing.
CREATE TABLE IF NOT EXISTS play_mcp_servers (
    play_id     TEXT NOT NULL REFERENCES plays(id) ON DELETE CASCADE,
    server_id   TEXT NOT NULL,
    server_name TEXT NOT NULL,
    PRIMARY KEY (play_id, server_id)
);
CREATE INDEX IF NOT EXISTS idx_play_mcp_servers_server ON play_mcp_servers(server_id);

-- The servers a run started with; none for a run from before them, or of a play that lists none.
ALTER TABLE play_trails ADD COLUMN mcp_server_ids TEXT NOT NULL DEFAULT '[]';

-- What a run called and how it ended, never what was sent or answered.
CREATE TABLE IF NOT EXISTS play_trail_mcp_calls (
    id          INTEGER PRIMARY KEY,
    trail_id    TEXT    NOT NULL REFERENCES play_trails(id) ON DELETE CASCADE,
    server_name TEXT    NOT NULL,
    tool        TEXT    NOT NULL,
    outcome     TEXT    NOT NULL,
    duration_ms INTEGER NOT NULL,
    called_at   INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_play_trail_mcp_calls_trail ON play_trail_mcp_calls(trail_id, id);
