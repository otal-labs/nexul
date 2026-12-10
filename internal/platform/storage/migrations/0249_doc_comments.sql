-- A doc comment is a doc-thread message quoting the text it is about; a reply names its comment (ADR 0286).
ALTER TABLE messages ADD COLUMN anchor TEXT;
ALTER TABLE messages ADD COLUMN reply_to TEXT;
ALTER TABLE messages ADD COLUMN resolved_at INTEGER;
ALTER TABLE messages ADD COLUMN resolved_by TEXT;
CREATE INDEX idx_messages_comments ON messages(conversation_id, created_at) WHERE anchor IS NOT NULL OR reply_to IS NOT NULL;
