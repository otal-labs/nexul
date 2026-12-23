-- An event an automation could not read is a failed event of that automation's alone (ADR 0586): the row's id is its own, and
-- event_id names the event. Both are '' on an event the bus gave up on, whose id is the event's.
ALTER TABLE dead_letters ADD COLUMN automation_id TEXT NOT NULL DEFAULT '';
ALTER TABLE dead_letters ADD COLUMN event_id TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_dead_letters_event ON dead_letters(event_id) WHERE event_id <> '';

-- 1 from the first event skipped until one is handled, so its people are told once.
ALTER TABLE automation_cursors ADD COLUMN skipping INTEGER NOT NULL DEFAULT 0;

-- A skipped event someone replayed, handed to that automation alone, ahead of what its cursor has not reached.
CREATE TABLE IF NOT EXISTS automation_replays (
    automation_id TEXT NOT NULL REFERENCES automations(id) ON DELETE CASCADE,
    event_id      TEXT NOT NULL,
    created_at    INTEGER NOT NULL,
    PRIMARY KEY (automation_id, event_id)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS idx_automation_replays_event ON automation_replays(event_id);
