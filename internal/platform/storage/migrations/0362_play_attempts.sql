-- A press that asked for several attempts at a ticket (ADR 0402): the play, whose runs they are, what the press picked, and
-- how many were queued so far of those wanted. open is 1 while another may still be queued. closed_prs are the pull requests
-- keeping one closes, written before the first is; rev grows with each keep and each take back, so an older one stops.
CREATE TABLE play_attempts (
    id            TEXT PRIMARY KEY,
    workspace_id  TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    ticket_id     TEXT NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    play_id       TEXT NOT NULL,
    play_label    TEXT NOT NULL,
    person_id     TEXT NOT NULL,
    via           TEXT NOT NULL,
    own_device    INTEGER NOT NULL DEFAULT 0,
    held_to       TEXT NOT NULL DEFAULT '',
    branch        TEXT NOT NULL,
    press         TEXT NOT NULL DEFAULT '{}',
    wanted        INTEGER NOT NULL,
    queued        INTEGER NOT NULL DEFAULT 0,
    open          INTEGER NOT NULL DEFAULT 1,
    created_at    INTEGER NOT NULL,
    kept_trail_id TEXT NOT NULL DEFAULT '',
    closed_prs    TEXT NOT NULL DEFAULT '[]',
    rev           INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX idx_play_attempts_ticket ON play_attempts(ticket_id, created_at, id);
CREATE INDEX idx_play_attempts_workspace ON play_attempts(workspace_id);
CREATE INDEX idx_play_attempts_open ON play_attempts(ticket_id) WHERE open = 1;

-- Which attempt of which press a queued run and a run are; empty and 0 for every other, and for all from before this.
ALTER TABLE play_queue ADD COLUMN attempts_id TEXT NOT NULL DEFAULT '';
ALTER TABLE play_queue ADD COLUMN attempt INTEGER NOT NULL DEFAULT 0;
CREATE INDEX idx_play_queue_attempts ON play_queue(attempts_id) WHERE attempts_id != '';
ALTER TABLE play_trails ADD COLUMN attempts_id TEXT NOT NULL DEFAULT '';
ALTER TABLE play_trails ADD COLUMN attempt INTEGER NOT NULL DEFAULT 0;
-- A run put away when another attempt was kept; its steps stay, and it can be brought back.
ALTER TABLE play_trails ADD COLUMN archived INTEGER NOT NULL DEFAULT 0;
CREATE INDEX idx_play_trails_attempts ON play_trails(attempts_id) WHERE attempts_id != '';
