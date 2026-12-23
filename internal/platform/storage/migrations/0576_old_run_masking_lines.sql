-- rewrites rows: the one row of old_run_masking, a pass's place and counts, copied whole and sent back to work once if it had ended
-- The one-time masking (ADR 0573) also walks Nexul's own thread lines that repeat a failed run's error, as its stage 'lines'.
-- A CHECK can't be altered, so the one-row table is made again; an instance that had finished is taken up at that stage, once.
CREATE TABLE old_run_masking_with_lines (
    id             INTEGER PRIMARY KEY CHECK (id = 1),
    stage          TEXT    NOT NULL CHECK (stage IN ('runs', 'replies', 'lines', 'done')),
    after_id       TEXT    NOT NULL DEFAULT '',
    rows_checked   INTEGER NOT NULL DEFAULT 0,
    rows_changed   INTEGER NOT NULL DEFAULT 0,
    secrets_masked INTEGER NOT NULL DEFAULT 0,
    -- Rows that could not be written after a few tries, left as they were.
    rows_skipped   INTEGER NOT NULL DEFAULT 0,
    started_at     INTEGER NOT NULL,
    finished_at    INTEGER
);
INSERT INTO old_run_masking_with_lines SELECT * FROM old_run_masking;
DROP TABLE old_run_masking;
ALTER TABLE old_run_masking_with_lines RENAME TO old_run_masking;

INSERT OR IGNORE INTO old_run_masking (id, stage, started_at)
SELECT 1, 'lines', unixepoch() WHERE EXISTS (SELECT 1 FROM messages WHERE author_kind = 'system');
UPDATE old_run_masking SET stage = 'lines', finished_at = NULL
WHERE stage = 'done' AND EXISTS (SELECT 1 FROM messages WHERE author_kind = 'system');
