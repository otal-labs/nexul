-- The deploy a test result was made against and its commit, read by the server from the ticket's test target (ADR 0234).
-- Results recorded before were never tied to one, so they keep none.
ALTER TABLE ticket_evidence ADD COLUMN deploy_id TEXT NOT NULL DEFAULT '';
ALTER TABLE ticket_evidence ADD COLUMN deploy_commit TEXT NOT NULL DEFAULT '';
