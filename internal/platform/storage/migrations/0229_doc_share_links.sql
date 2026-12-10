-- A doc's read-only link for anyone who holds it (ADR 0261): only the SHA-256 of its secret is kept, every link
-- expires, and last_used_on is a day, written at most once a day. No doc is shared yet, so nothing to backfill.
CREATE TABLE IF NOT EXISTS doc_share_links (
    id           TEXT    PRIMARY KEY,
    doc_id       TEXT    NOT NULL REFERENCES docs(id) ON DELETE CASCADE,
    token_hash   BLOB    NOT NULL UNIQUE,
    created_by   TEXT    NOT NULL,
    created_at   INTEGER NOT NULL,
    expires_at   INTEGER NOT NULL,
    last_used_on TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_doc_share_links_doc ON doc_share_links (doc_id, expires_at);
