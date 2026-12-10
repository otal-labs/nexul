-- A ticket's claim (ADR 0260): who holds it, by login, and until when; claimed_until goes NULL once the claim has lapsed.
ALTER TABLE tickets ADD COLUMN claim_id TEXT NOT NULL DEFAULT '';
ALTER TABLE tickets ADD COLUMN claimed_by TEXT NOT NULL DEFAULT '';
ALTER TABLE tickets ADD COLUMN claimed_until INTEGER;
-- Serves the claim expiry loop's next deadline and its expiry pass, over live claims only.
CREATE INDEX IF NOT EXISTS idx_tickets_claimed_until ON tickets(claimed_until) WHERE claimed_until IS NOT NULL;
