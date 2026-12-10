-- A doc folder published as a public site, addressed by a random site id that a new publish replaces. No folder is
-- published yet, so nothing to backfill. Deleting the folder unpublishes it.
CREATE TABLE IF NOT EXISTS doc_publications (
    folder_id    TEXT    PRIMARY KEY REFERENCES doc_folders(id) ON DELETE CASCADE,
    site         TEXT    NOT NULL UNIQUE,
    indexable    INTEGER NOT NULL DEFAULT 0,
    published_by TEXT    NOT NULL,
    published_at INTEGER NOT NULL
) WITHOUT ROWID;
