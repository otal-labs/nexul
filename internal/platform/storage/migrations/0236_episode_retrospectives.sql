-- An episode's retrospective doc (ADR 0271), on the episode's own row like its acknowledgement; '' is none, and a doc
-- since trashed or deleted counts as none. No episode had one before, so nothing to backfill.
ALTER TABLE service_outages ADD COLUMN retrospective_doc_id TEXT NOT NULL DEFAULT '';
ALTER TABLE error_rate_episodes ADD COLUMN retrospective_doc_id TEXT NOT NULL DEFAULT '';
