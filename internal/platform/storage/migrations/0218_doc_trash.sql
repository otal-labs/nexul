-- A deleted doc waits in the trash, whole, until restored or purged (ADR 0238); NULL is a live doc, so every doc stays live.
ALTER TABLE docs ADD COLUMN deleted_at INTEGER;
ALTER TABLE docs ADD COLUMN deleted_by TEXT NOT NULL DEFAULT '';
-- Serves the trash list and the retention sweep's purge (DocsRepo.Page with Trash, ListTrashedDocsBefore); live docs never enter it.
CREATE INDEX IF NOT EXISTS idx_docs_trash ON docs(deleted_at, id) WHERE deleted_at IS NOT NULL;
