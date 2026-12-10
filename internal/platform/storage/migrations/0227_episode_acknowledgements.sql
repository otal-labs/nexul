-- An episode's acknowledgement (ADR 0259): who pressed Acknowledge and when, on the episode's own row, so it ends with
-- the episode and one that recovers and reopens starts a new row without it. '' and 0 are none; nothing to backfill.
ALTER TABLE service_outages ADD COLUMN acknowledged_by TEXT NOT NULL DEFAULT '';
ALTER TABLE service_outages ADD COLUMN acknowledged_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE error_rate_episodes ADD COLUMN acknowledged_by TEXT NOT NULL DEFAULT '';
ALTER TABLE error_rate_episodes ADD COLUMN acknowledged_at INTEGER NOT NULL DEFAULT 0;
