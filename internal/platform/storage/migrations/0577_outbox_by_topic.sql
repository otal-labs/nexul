-- An automation's newest events to dry run on (ListNewestOutbox): without it, a rare topic reads the whole log from its end.
CREATE INDEX IF NOT EXISTS idx_outbox_topic ON outbox(topic);
