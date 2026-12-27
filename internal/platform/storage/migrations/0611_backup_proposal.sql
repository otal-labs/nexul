-- One change waiting for a person (ADR 0607); changes is JSON and unsealed, since its key is always a secret reference.
CREATE TABLE IF NOT EXISTS backup_proposal (
    id          INTEGER PRIMARY KEY CHECK (id = 1),
    proposal_id TEXT    NOT NULL,
    changes     TEXT    NOT NULL,
    proposed_by TEXT    NOT NULL,
    token_id    TEXT    NOT NULL DEFAULT '',
    token_name  TEXT    NOT NULL DEFAULT '',
    proposed_at INTEGER NOT NULL
);
