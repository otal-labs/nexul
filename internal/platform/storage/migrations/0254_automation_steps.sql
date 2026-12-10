-- A durable step's stored result, keyed by the event it ran for, so a redelivered event skips what already finished
-- (ADR 0291); times are in milliseconds so steps within one second keep their order.
CREATE TABLE IF NOT EXISTS automation_steps (
    automation_id TEXT    NOT NULL,
    event_id      TEXT    NOT NULL,
    name          TEXT    NOT NULL,
    run_id        TEXT    NOT NULL,
    status        TEXT    NOT NULL,
    result        TEXT    NOT NULL DEFAULT '',
    error         TEXT    NOT NULL DEFAULT '',
    attempts      INTEGER NOT NULL DEFAULT 1,
    started_at    INTEGER NOT NULL,
    finished_at   INTEGER NOT NULL,
    PRIMARY KEY (automation_id, event_id, name)
);
CREATE INDEX IF NOT EXISTS idx_automation_steps_finished ON automation_steps(finished_at);
