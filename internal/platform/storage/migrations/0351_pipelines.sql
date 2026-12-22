-- A workspace's pipelines: named, ordered lists of ticket plays and gates (ADR 0391). A workspace starts with none. rev
-- grows with each save, so a start names the list its person read.
CREATE TABLE IF NOT EXISTS pipelines (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name         TEXT NOT NULL COLLATE NOCASE,
    steps        TEXT NOT NULL,
    rev          INTEGER NOT NULL DEFAULT 1,
    updated_by   TEXT NOT NULL,
    updated_at   INTEGER NOT NULL,
    UNIQUE (workspace_id, name)
);

-- One pipeline going, or gone, on a ticket: its steps as they stood when a person started it, where it is, and what
-- happened to each. person_id is whose computer its plays run on; item_id the queued run of the step it is at; note what a
-- gate sent back with, for the next run; rev grows with each change, so two people never both decide one gate. yes_at is
-- when its person last said yes to running on the ticket as it then stood, and read_stranger whether a stranger had
-- written any of it.
CREATE TABLE IF NOT EXISTS pipeline_runs (
    id           TEXT PRIMARY KEY,
    pipeline_id  TEXT NOT NULL,
    name         TEXT NOT NULL,
    workspace_id TEXT NOT NULL,
    ticket_id    TEXT NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    person_id    TEXT NOT NULL,
    steps        TEXT NOT NULL,
    step         INTEGER NOT NULL DEFAULT 0,
    state        TEXT NOT NULL,
    reason       TEXT NOT NULL DEFAULT '',
    item_id      TEXT NOT NULL DEFAULT '',
    note         TEXT NOT NULL DEFAULT '',
    log          TEXT NOT NULL DEFAULT '[]',
    rev          INTEGER NOT NULL DEFAULT 1,
    yes_at       INTEGER NOT NULL,
    read_stranger INTEGER NOT NULL DEFAULT 0,
    started_at   INTEGER NOT NULL,
    ended_at     INTEGER
);
CREATE INDEX IF NOT EXISTS idx_pipeline_runs_ticket ON pipeline_runs(ticket_id, started_at);
CREATE UNIQUE INDEX IF NOT EXISTS idx_pipeline_runs_open ON pipeline_runs(ticket_id) WHERE state IN ('running', 'waiting', 'stopped');
CREATE INDEX IF NOT EXISTS idx_pipeline_runs_running ON pipeline_runs(id) WHERE state = 'running';

-- The pipeline run a queued run is a step of; empty for every other run, and for every run queued before this.
ALTER TABLE play_queue ADD COLUMN pipeline_run_id TEXT NOT NULL DEFAULT '';
