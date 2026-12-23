-- The hostname a computer's machine gave when it enrolled, and when it did, so one that never reports facts still shows
-- what enrolled it (ADR 0567). Empty for a computer enrolled before this.
ALTER TABLE pairing_computers ADD COLUMN enrolled_hostname TEXT NOT NULL DEFAULT '';
ALTER TABLE pairing_computers ADD COLUMN enrolled_at INTEGER NOT NULL DEFAULT 0;
