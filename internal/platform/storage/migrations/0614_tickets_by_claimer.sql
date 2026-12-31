-- Serve the claims in laneCandidates, behind the Needs you lane and its counts. Few tickets are claimed at once, so it stays nearly empty.
CREATE INDEX IF NOT EXISTS idx_tickets_claimed_by ON tickets(claimed_by, status) WHERE claimed_by != '';
