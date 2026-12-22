-- Counts a ticket's changes, so a save naming the revision it read is refused after any later one, even in the same
-- second (ADR 0351). Every ticket there now starts at 1.
ALTER TABLE tickets ADD COLUMN revision INTEGER NOT NULL DEFAULT 1;
