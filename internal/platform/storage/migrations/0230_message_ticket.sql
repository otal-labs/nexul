-- The ticket made from a message (ADR 0262); deleting the ticket clears it, and the index keeps that delete from scanning messages.
ALTER TABLE messages ADD COLUMN ticket_id TEXT REFERENCES tickets(id) ON DELETE SET NULL;
CREATE UNIQUE INDEX idx_messages_ticket ON messages(ticket_id) WHERE ticket_id IS NOT NULL;
