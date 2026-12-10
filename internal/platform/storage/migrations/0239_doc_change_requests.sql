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

-- Serves the cap on one proposer's open requests in a workspace, counted on every proposal.
CREATE INDEX IF NOT EXISTS idx_doc_change_requests_proposer ON doc_change_requests(proposed_by) WHERE state = 'open';

-- An import started by a person in their own web session writes as that person's act into a folder that requires
-- review; one started with a token does not. Imports made before this started from either, so none counts as one.
ALTER TABLE imports ADD COLUMN from_session INTEGER NOT NULL DEFAULT 0;
