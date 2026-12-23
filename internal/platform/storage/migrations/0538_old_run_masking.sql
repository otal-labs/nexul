-- How far the one-time masking of secrets in runs saved before masking (ADR 0573) has come: one row, only on an instance
-- that had runs or agent replies when it upgraded. after_id is the last row of stage's table that is done.
CREATE TABLE IF NOT EXISTS old_run_masking (
    id             INTEGER PRIMARY KEY CHECK (id = 1),
    stage          TEXT    NOT NULL CHECK (stage IN ('runs', 'replies', 'done')),
    after_id       TEXT    NOT NULL DEFAULT '',
    rows_checked   INTEGER NOT NULL DEFAULT 0,
    rows_changed   INTEGER NOT NULL DEFAULT 0,
    secrets_masked INTEGER NOT NULL DEFAULT 0,
    -- Rows that could not be written after a few tries, left as they were.
    rows_skipped   INTEGER NOT NULL DEFAULT 0,
    started_at     INTEGER NOT NULL,
    finished_at    INTEGER
);

INSERT INTO old_run_masking (id, stage, started_at)
SELECT 1, 'runs', unixepoch() WHERE EXISTS (SELECT 1 FROM play_trails) OR EXISTS (SELECT 1 FROM messages WHERE author_kind = 'agent');
