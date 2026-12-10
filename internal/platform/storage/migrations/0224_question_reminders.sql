-- A run waiting on its question reminds its starter once, then stops (ADR 0256); a run already waiting counts as reminded.
ALTER TABLE play_trails ADD COLUMN question_reminded_at INTEGER;
UPDATE play_trails SET question_reminded_at = CAST(strftime('%s', 'now') AS INTEGER) WHERE state = 'waiting';
-- Serves the question loop's read of waiting runs (ListWaitingPlayQuestions); no other run enters it.
CREATE INDEX IF NOT EXISTS idx_play_trails_waiting ON play_trails(state) WHERE state = 'waiting';
