-- rewrites rows: none; the index of 0080 is built again with the author at its end.
-- Still serves message_list, a conversation's live messages newest first, and their count. Now also serves UnreadCounts,
-- which leaves out a person's own messages and read each unread message's row to learn who wrote it. Widened, not joined
-- by a second index, so saving a message writes to as many indexes as before.
DROP INDEX IF EXISTS idx_messages_live;
CREATE INDEX IF NOT EXISTS idx_messages_live ON messages(conversation_id, created_at, id, author_id) WHERE deleted_at IS NULL;
