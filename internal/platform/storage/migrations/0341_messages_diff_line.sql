-- A line comment is a ticket-thread message naming the line of a linked pull request's diff it is about, as JSON (ADR 0381).
ALTER TABLE messages ADD COLUMN diff_line TEXT;
CREATE INDEX idx_messages_diff_line ON messages(conversation_id, created_at) WHERE diff_line IS NOT NULL;
