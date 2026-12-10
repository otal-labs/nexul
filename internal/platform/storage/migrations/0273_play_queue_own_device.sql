-- A queued run a person assigned from their own browser session: the one kind that may still start once a stranger's
-- text is on its ticket, since that person chose to run it there.
ALTER TABLE play_queue ADD COLUMN own_device INTEGER NOT NULL DEFAULT 0;
