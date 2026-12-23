-- rewrites rows: none; every DELETE and UPDATE below is inside a trigger and touches only the two tables this file adds.
-- Search by meaning (ADR 0550): the one address that turns text into vectors, set by the Owner. No row means off. The key
-- is sealed, or a secret reference as typed. generation names this address and model, so a vector made by another one is
-- never compared with them; problem is why the address last failed, empty while it answers.
CREATE TABLE IF NOT EXISTS search_index_settings (
    id         INTEGER PRIMARY KEY CHECK (id = 1),
    url        TEXT    NOT NULL,
    model      TEXT    NOT NULL,
    api_key    TEXT    NOT NULL DEFAULT '',
    generation TEXT    NOT NULL,
    dims       INTEGER NOT NULL,
    problem    TEXT    NOT NULL DEFAULT '',
    updated_by TEXT    NOT NULL DEFAULT '',
    updated_at INTEGER NOT NULL
);

-- The vectors of one ticket or doc, one per part of its text, end to end in vector. Every row is of the settings'
-- generation: saving another address or model empties the table in the same write.
CREATE TABLE IF NOT EXISTS search_vectors (
    kind    TEXT    NOT NULL CHECK (kind IN ('ticket', 'doc')),
    item_id TEXT    NOT NULL,
    parts   INTEGER NOT NULL,
    vector  BLOB    NOT NULL,
    PRIMARY KEY (kind, item_id)
);

-- Serves the count of parts the index holds against its limit, without reading a vector.
CREATE INDEX IF NOT EXISTS idx_search_vectors_parts ON search_vectors(parts);

-- The tickets and docs whose text waits to be sent, at most one row each. refused is why the address would not take that
-- text; the row then waits for the text or the settings to change. held is how many vectors the item had when its text
-- changed: a full index keeps that room for it.
CREATE TABLE IF NOT EXISTS search_index_queue (
    kind    TEXT    NOT NULL CHECK (kind IN ('ticket', 'doc')),
    item_id TEXT    NOT NULL,
    due_at  INTEGER NOT NULL,
    refused TEXT    NOT NULL DEFAULT '',
    held    INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (kind, item_id)
);

-- Serves the next batch to send, the longest due first and the newest of those first.
CREATE INDEX IF NOT EXISTS idx_search_index_queue_due ON search_index_queue(due_at, item_id DESC) WHERE refused = '';

-- Serves the room kept in a full index for items whose text changed.
CREATE INDEX IF NOT EXISTS idx_search_index_queue_held ON search_index_queue(held) WHERE refused = '' AND held > 0;

-- The triggers keep vectors to the text as it is, inside the write that changes it. A changed text waits 30 seconds, so
-- one being typed is sent once it rests.
CREATE TRIGGER IF NOT EXISTS search_index_tickets_ai AFTER INSERT ON tickets
WHEN EXISTS (SELECT 1 FROM search_index_settings) BEGIN
    INSERT INTO search_index_queue (kind, item_id, due_at) VALUES ('ticket', new.id, unixepoch())
    ON CONFLICT (kind, item_id) DO UPDATE SET due_at = excluded.due_at, refused = '';
END;

CREATE TRIGGER IF NOT EXISTS search_index_tickets_au AFTER UPDATE OF title, body ON tickets
WHEN (old.title <> new.title OR old.body <> new.body) AND EXISTS (SELECT 1 FROM search_index_settings) BEGIN
    INSERT INTO search_index_queue (kind, item_id, due_at, held)
    VALUES ('ticket', new.id, unixepoch() + 30, COALESCE((SELECT parts FROM search_vectors WHERE kind = 'ticket' AND item_id = new.id), 0))
    ON CONFLICT (kind, item_id) DO UPDATE SET due_at = excluded.due_at, refused = '', held = max(held, excluded.held);
    DELETE FROM search_vectors WHERE kind = 'ticket' AND item_id = new.id;
END;

CREATE TRIGGER IF NOT EXISTS search_index_tickets_ad AFTER DELETE ON tickets BEGIN
    DELETE FROM search_vectors WHERE kind = 'ticket' AND item_id = old.id;
    DELETE FROM search_index_queue WHERE kind = 'ticket' AND item_id = old.id;
END;

CREATE TRIGGER IF NOT EXISTS search_index_docs_ai AFTER INSERT ON docs
WHEN new.deleted_at IS NULL AND new.archived = 0 AND EXISTS (SELECT 1 FROM search_index_settings) BEGIN
    INSERT INTO search_index_queue (kind, item_id, due_at) VALUES ('doc', new.id, unixepoch())
    ON CONFLICT (kind, item_id) DO UPDATE SET due_at = excluded.due_at, refused = '';
END;

-- A doc archived or put in the trash leaves the index, and comes back to it when it is restored.
CREATE TRIGGER IF NOT EXISTS search_index_docs_au AFTER UPDATE OF title, body_md, archived, deleted_at ON docs
WHEN (old.title <> new.title OR old.body_md <> new.body_md OR old.archived <> new.archived OR old.deleted_at IS NOT new.deleted_at)
    AND EXISTS (SELECT 1 FROM search_index_settings) BEGIN
    INSERT INTO search_index_queue (kind, item_id, due_at, held)
    VALUES ('doc', new.id, unixepoch() + 30, COALESCE((SELECT parts FROM search_vectors WHERE kind = 'doc' AND item_id = new.id), 0))
    ON CONFLICT (kind, item_id) DO UPDATE SET due_at = excluded.due_at, refused = '', held = max(held, excluded.held);
    DELETE FROM search_vectors WHERE kind = 'doc' AND item_id = new.id;
    DELETE FROM search_index_queue WHERE kind = 'doc' AND item_id = new.id AND (new.deleted_at IS NOT NULL OR new.archived = 1);
END;

CREATE TRIGGER IF NOT EXISTS search_index_docs_ad AFTER DELETE ON docs BEGIN
    DELETE FROM search_vectors WHERE kind = 'doc' AND item_id = old.id;
    DELETE FROM search_index_queue WHERE kind = 'doc' AND item_id = old.id;
END;
