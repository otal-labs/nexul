-- A workspace's caps on automatic runs (ADR 0242); no row, or 0, caps nothing, so an upgrade changes no play.
CREATE TABLE IF NOT EXISTS auto_run_caps (
    workspace_id  TEXT    PRIMARY KEY REFERENCES workspaces(id) ON DELETE CASCADE,
    monthly_runs  INTEGER NOT NULL DEFAULT 0,
    breaker_runs  INTEGER NOT NULL DEFAULT 0,
    updated_by    TEXT    NOT NULL DEFAULT '',
    updated_at    INTEGER NOT NULL,
    -- The highest share of the monthly cap already told, and the month it was told in, so each notice goes out once.
    noticed_percent INTEGER NOT NULL DEFAULT 0,
    noticed_at      INTEGER NOT NULL DEFAULT 0
);

-- One play's loop breaker on one target: tripped stops its automatic runs there until a person resets it.
CREATE TABLE IF NOT EXISTS play_breakers (
    id           TEXT    PRIMARY KEY,
    workspace_id TEXT    NOT NULL,
    project_id   TEXT    NOT NULL,
    play_id      TEXT    NOT NULL REFERENCES plays(id) ON DELETE CASCADE,
    play_label   TEXT    NOT NULL,
    target_type  TEXT    NOT NULL,
    target_id    TEXT    NOT NULL,
    tripped      INTEGER NOT NULL DEFAULT 0,
    reason       TEXT    NOT NULL DEFAULT '',
    tripped_at   INTEGER NOT NULL,
    reset_by     TEXT    NOT NULL DEFAULT '',
    reset_at     INTEGER NOT NULL DEFAULT 0,
    UNIQUE (play_id, target_type, target_id)
);
-- Serves a target's tripped breakers on its Plays section.
CREATE INDEX IF NOT EXISTS idx_play_breakers_target ON play_breakers(target_type, target_id) WHERE tripped = 1;

-- Serves the monthly cap's count of a workspace's started automatic runs.
CREATE INDEX IF NOT EXISTS idx_play_queue_started ON play_queue(workspace_id, decided_at) WHERE status = 'started';
