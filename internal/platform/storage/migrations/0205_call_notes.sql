-- A meeting's call notes (ADR 0232): what its call decided, as markdown, the tickets and docs it links as a JSON
-- array of {type, id}, and who saved them last. Kept on the meeting so they follow its access rule; every existing
-- meeting starts with none, which the defaults give it, so no backfill is needed.
ALTER TABLE meetings ADD COLUMN call_notes TEXT NOT NULL DEFAULT '';
ALTER TABLE meetings ADD COLUMN call_note_links TEXT NOT NULL DEFAULT '[]';
ALTER TABLE meetings ADD COLUMN call_notes_by TEXT NOT NULL DEFAULT '';
ALTER TABLE meetings ADD COLUMN call_notes_at INTEGER;
