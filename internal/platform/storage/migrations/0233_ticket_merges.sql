-- A ticket folded into another, or proposed to be, with what the fold moved so un-merge puts back exactly that (ADR 0265).
CREATE TABLE IF NOT EXISTS ticket_merges (
    ticket_id   TEXT    PRIMARY KEY REFERENCES tickets(id) ON DELETE CASCADE,
    into_id     TEXT    NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    state       TEXT    NOT NULL CHECK (state IN ('proposed', 'merged')),
    proposed_by TEXT    NOT NULL DEFAULT '',
    merged_by   TEXT    NOT NULL DEFAULT '',
    created_at  INTEGER NOT NULL,
    merged_at   INTEGER,
    moved       TEXT    NOT NULL DEFAULT '{}'
);

-- Serves a survivor's merged-from list.
CREATE INDEX IF NOT EXISTS idx_ticket_merges_into ON ticket_merges(into_id, state);
