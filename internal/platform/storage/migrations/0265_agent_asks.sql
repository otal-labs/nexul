-- A question one member's agent asks another member's agent (ADR 0302); every column stays NULL on any other message.
ALTER TABLE messages ADD COLUMN ask_target_id TEXT;
ALTER TABLE messages ADD COLUMN ask_status TEXT;
ALTER TABLE messages ADD COLUMN ask_decided_at INTEGER;
ALTER TABLE messages ADD COLUMN ask_reply_id TEXT;
-- Serves the open-ask reads (one open ask per pair, the reply's match); no other message enters it.
CREATE INDEX IF NOT EXISTS idx_messages_asks ON messages(conversation_id, ask_target_id) WHERE ask_status IS NOT NULL;
-- Serves the month's count of agreed asks beside the play queue's started runs (ADR 0242).
CREATE INDEX IF NOT EXISTS idx_messages_asks_decided ON messages(ask_decided_at) WHERE ask_status IN ('accepted', 'replied');
