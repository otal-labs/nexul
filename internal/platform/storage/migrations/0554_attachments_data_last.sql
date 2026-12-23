-- rewrites rows: every file is copied once, unchanged, into a table that keeps its bytes in the last column (ADR 0582).
-- SQLite reaches a column by walking through the ones before it, so listing a ticket's files read all of their bytes to
-- get to who uploaded them and when. No row, value or index changes, only the order of the columns.
DROP TRIGGER IF EXISTS ticket_notes_fts_message_ai;
CREATE TABLE attachments_new (
    id              TEXT PRIMARY KEY,
    doc_id          TEXT REFERENCES docs(id) ON DELETE CASCADE,
    ticket_id       TEXT REFERENCES tickets(id) ON DELETE CASCADE,
    conversation_id TEXT REFERENCES conversations(id) ON DELETE CASCADE,
    memory_id       TEXT REFERENCES memories(id) ON DELETE CASCADE,
    name            TEXT NOT NULL,
    content_type    TEXT NOT NULL,
    size            INTEGER NOT NULL,
    uploaded_by     TEXT NOT NULL DEFAULT '',
    created_at      INTEGER NOT NULL,
    -- Stays last: a column added after it is read through every byte of the file.
    data            BLOB NOT NULL,
    CHECK ((doc_id IS NOT NULL) + (ticket_id IS NOT NULL) + (conversation_id IS NOT NULL) + (memory_id IS NOT NULL) = 1)
);
INSERT INTO attachments_new (id, doc_id, ticket_id, conversation_id, memory_id, name, content_type, size, uploaded_by, created_at, data)
SELECT id, doc_id, ticket_id, conversation_id, memory_id, name, content_type, size, uploaded_by, created_at, data FROM attachments;
DROP TABLE attachments;
ALTER TABLE attachments_new RENAME TO attachments;
-- Each serves ListAttachmentsByOwner for one kind of owner, and its delete's cascade.
CREATE INDEX IF NOT EXISTS idx_attachments_doc ON attachments(doc_id) WHERE doc_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_attachments_ticket ON attachments(ticket_id) WHERE ticket_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_attachments_conversation ON attachments(conversation_id) WHERE conversation_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_attachments_memory ON attachments(memory_id) WHERE memory_id IS NOT NULL;

-- The three triggers of 0058, which went with the old table or name it.
CREATE TRIGGER IF NOT EXISTS ticket_notes_fts_message_ai AFTER INSERT ON messages WHEN new.attachment_id IS NOT NULL AND new.deleted_at IS NULL BEGIN
    INSERT INTO ticket_notes_fts(ticket_id, attachment_id, body)
    SELECT c.ticket_id, a.id, CAST(a.data AS TEXT) FROM attachments a JOIN conversations c ON c.id = new.conversation_id
    WHERE a.id = new.attachment_id AND c.ticket_id IS NOT NULL;
END;
CREATE TRIGGER IF NOT EXISTS ticket_notes_fts_file_au AFTER UPDATE OF data ON attachments WHEN new.conversation_id IS NOT NULL BEGIN
    UPDATE ticket_notes_fts SET body = CAST(new.data AS TEXT) WHERE attachment_id = new.id;
END;
CREATE TRIGGER IF NOT EXISTS ticket_notes_fts_file_ad AFTER DELETE ON attachments WHEN old.conversation_id IS NOT NULL BEGIN
    DELETE FROM ticket_notes_fts WHERE attachment_id = old.id;
END;
