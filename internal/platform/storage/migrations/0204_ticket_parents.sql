-- One parent per ticket; also serves DeleteTicketParent, and ListTicketSubProgress, which names it with INDEXED BY.
CREATE UNIQUE INDEX IF NOT EXISTS idx_ticket_links_parent ON ticket_links(ticket_id) WHERE kind = 'parent';
