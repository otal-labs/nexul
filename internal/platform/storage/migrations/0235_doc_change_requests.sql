-- A doc folder can require review: an agent's edit to one of its docs becomes a change request a person accepts.
-- Existing folders keep saving as before.
ALTER TABLE doc_folders ADD COLUMN review_required INTEGER NOT NULL DEFAULT 0;

-- A change request is doc_update's find/replace edits held apart from the doc until a person accepts or declines it.
-- Nothing to backfill.
CREATE TABLE IF NOT EXISTS doc_change_requests (
    id           TEXT    PRIMARY KEY,
    doc_id       TEXT    NOT NULL REFERENCES docs(id) ON DELETE CASCADE,
    edits        TEXT    NOT NULL,
    base_version INTEGER NOT NULL,
    state        TEXT    NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'accepted', 'declined')),
    proposed_by  TEXT    NOT NULL,
    proposed_via TEXT    NOT NULL DEFAULT '',
    proposed_at  INTEGER NOT NULL,
    decided_by   TEXT    NOT NULL DEFAULT '',
    decided_at   INTEGER,
    version      INTEGER
);

-- Serves a doc's open list, its count, and the cap's count.
CREATE INDEX IF NOT EXISTS idx_doc_change_requests_open ON doc_change_requests(doc_id, proposed_at) WHERE state = 'open';
