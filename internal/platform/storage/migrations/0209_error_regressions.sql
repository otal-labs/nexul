-- Error regressions (ADR 0237): the deploy live when a group first appeared, the deploy it came back under after being
-- resolved, and when it was resolved, which a later healthy deploy must pass for an event to count as a regression.
ALTER TABLE error_groups ADD COLUMN resolved_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE error_groups ADD COLUMN first_deploy_id TEXT NOT NULL DEFAULT '';
ALTER TABLE error_groups ADD COLUMN first_commit TEXT NOT NULL DEFAULT '';
ALTER TABLE error_groups ADD COLUMN regressed_deploy_id TEXT NOT NULL DEFAULT '';
ALTER TABLE error_groups ADD COLUMN regressed_commit TEXT NOT NULL DEFAULT '';

-- A group resolved before this upgrade counts as resolved now, so only a deploy after the upgrade can regress it.
UPDATE error_groups SET resolved_at = CAST(strftime('%s', 'now') AS INTEGER) WHERE status = 'resolved';

-- Serves HealthyDeployAt, read on each event of a resolved error group and each new group: one stack's healthy
-- deploys by when they went live, so the lookup never walks every healthy deploy on the instance and sorts them.
CREATE INDEX IF NOT EXISTS idx_deploys_stack_healthy ON deploys(stack_id, status, updated_at, id);
