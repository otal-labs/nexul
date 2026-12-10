-- How a change came in (ADR 0257): NULL on every row written before, which reads as not recorded, never as a session.
ALTER TABLE audit_log ADD COLUMN via TEXT;
ALTER TABLE audit_log ADD COLUMN via_computer_id TEXT;
ALTER TABLE audit_log ADD COLUMN via_trail_id TEXT;
-- The computer and play run a run's own token was minted for, so its calls are recorded as that run's.
ALTER TABLE personal_access_tokens ADD COLUMN run_computer_id TEXT NOT NULL DEFAULT '';
ALTER TABLE personal_access_tokens ADD COLUMN run_trail_id TEXT NOT NULL DEFAULT '';
