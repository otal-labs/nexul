-- name: CreateDeploy :exec
INSERT INTO deploys (id, kind, stack_id, service_id, service, target, image, status, strategy,
    triggered_by, rule_id, rule_name, ticket_id, pr_number, created_at, updated_at, address, ref, repository)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetDeploy :one
SELECT * FROM deploys WHERE id = ?;

-- name: ListDeploys :many
SELECT * FROM deploys ORDER BY created_at;

-- name: ListDeploysByIDs :many
SELECT * FROM deploys WHERE id IN (sqlc.slice('ids'));

-- name: ListDeploysByService :many
SELECT * FROM deploys WHERE service = ? ORDER BY created_at DESC;

-- name: ListDeploysByStackID :many
SELECT * FROM deploys WHERE stack_id = ? ORDER BY created_at DESC;

-- name: ListRecentDeploysByStackID :many
SELECT * FROM deploys WHERE stack_id = ? ORDER BY created_at DESC, id DESC LIMIT ?;

-- name: ListLatestDeploys :many
-- One step back on idx_deploys_stack_created per stack, however long its history.
SELECT sqlc.embed(d) FROM json_each(sqlc.arg(stacks)) AS asked
CROSS JOIN deploys AS d ON d.id = (SELECT l.id FROM deploys AS l WHERE l.stack_id = asked.value ORDER BY l.created_at DESC, l.id DESC LIMIT 1);

-- name: ListDeploysByStatus :many
SELECT * FROM deploys WHERE status = ? ORDER BY created_at DESC;

-- name: CountActiveDeploys :one
SELECT COUNT(*) FROM deploys WHERE stack_id = ? AND status IN ('pending', 'running');

-- name: LastHealthyDeploy :one
-- +status keeps SQLite on the stack's index; the status index walks every healthy deploy on the instance first.
SELECT * FROM deploys WHERE stack_id = ? AND +status = 'healthy' ORDER BY created_at DESC LIMIT 1;

-- name: StackStartedOn :many
-- The machines a deploy of the stack started containers on, and when the last did, a failed one by the step in its log, as in
-- NoteLeftStackCopies.
SELECT d.target, CAST(MAX(d.created_at) AS INTEGER) AS last_at FROM deploys AS d
WHERE d.stack_id = ? AND (+d.status = 'healthy' OR EXISTS (SELECT 1 FROM deploy_log_lines AS l WHERE l.deploy_id = d.id AND l.phase = 'deploy'
    AND (l.line LIKE 'docker run %' OR l.line LIKE 'docker compose % up %' OR l.line LIKE 'start new: %')))
GROUP BY d.target ORDER BY d.target;

-- name: StackHasStarted :one
-- Whether a deploy of the stack or of a branch copy of it started containers, or may be about to. A failed one did when its log
-- has the step that starts them, as in NoteLeftStackCopies.
SELECT CAST(EXISTS (SELECT 1 FROM deploys AS d
WHERE d.stack_id IN (SELECT s.id FROM stacks AS s WHERE s.id = sqlc.arg(stack_id) OR s.derived_from = sqlc.arg(stack_id))
  AND (+d.status <> 'failed' OR EXISTS (SELECT 1 FROM deploy_log_lines AS l WHERE l.deploy_id = d.id AND l.phase = 'deploy'
      AND (l.line LIKE 'docker run %' OR l.line LIKE 'docker compose % up %' OR l.line LIKE 'start new: %')))) AS INTEGER);

-- name: RollbackDeploy :one
-- The newest healthy deploy, or, while its version is up, the newest from before that version was first deployed: going to what
-- runs, or back to what was just left, is no rollback. What is up came with the last deploy that took the one before it down.
SELECT * FROM deploys AS d WHERE d.stack_id = sqlc.arg(stack_id) AND +d.status = 'healthy' AND d.created_at < COALESCE((
    SELECT MIN(same.created_at) FROM deploys AS up
    JOIN deploys AS same ON same.stack_id = up.stack_id AND +same.status = 'healthy'
      AND COALESCE(NULLIF(same.image, ''), NULLIF(same.commit_sha, ''), same.ref) = COALESCE(NULLIF(up.image, ''), NULLIF(up.commit_sha, ''), up.ref)
    WHERE up.status = 'healthy' AND up.id = (
        SELECT n.id FROM deploys AS n WHERE n.stack_id = sqlc.arg(stack_id) AND +n.status IN ('healthy', 'failed') AND n.old_serves = 0
        ORDER BY n.created_at DESC, n.id DESC LIMIT 1)
), 9223372036854775807) ORDER BY d.created_at DESC, d.id DESC LIMIT 1;

-- name: HealthyDeployBeforeVersion :one
-- RollbackDeploy's target once a deploy of version has come up healthy.
SELECT * FROM deploys AS d WHERE d.stack_id = sqlc.arg(stack_id) AND +d.status = 'healthy' AND d.created_at < COALESCE((
    SELECT MIN(same.created_at) FROM deploys AS same WHERE same.stack_id = sqlc.arg(stack_id) AND +same.status = 'healthy'
      AND COALESCE(NULLIF(same.image, ''), NULLIF(same.commit_sha, ''), same.ref) = sqlc.arg(version)
), 9223372036854775807) ORDER BY d.created_at DESC, d.id DESC LIMIT 1;

-- name: HealthyDeployAt :one
-- +status keeps SQLite on the stack's index, as LastHealthyDeploy does.
SELECT * FROM deploys WHERE stack_id = ? AND +status = 'healthy' AND updated_at <= ? ORDER BY updated_at DESC, id DESC LIMIT 1;

-- name: UpdateDeployStatus :execrows
UPDATE deploys SET status = ?, updated_at = ? WHERE id = ?;

-- name: SetDeployAddress :execrows
UPDATE deploys SET address = ?, updated_at = ? WHERE id = ?;

-- name: SetDeployOldServes :execrows
UPDATE deploys SET old_serves = 1 WHERE id = ?;

-- name: SetDeployCommit :execrows
UPDATE deploys SET commit_sha = ?, updated_at = ? WHERE id = ?;

-- name: SetDeployBuiltWith :execrows
UPDATE deploys SET built_with = ?, updated_at = ? WHERE id = ?;

-- name: ListOrphanedDeploys :many
SELECT * FROM deploys AS d
WHERE d.status IN ('pending', 'running')
  AND (NOT EXISTS (SELECT 1 FROM outbox AS o WHERE o.published = 0 AND o.topic = 'deploy.requested' AND json_extract(o.payload, '$.id') = d.id)
    OR EXISTS (SELECT 1 FROM outbox AS o WHERE o.topic = 'deploy.cancel_requested' AND json_extract(o.payload, '$.id') = d.id))
ORDER BY d.created_at, d.id;

-- name: DropEndedDeployRequests :exec
UPDATE outbox SET published = 1
WHERE published = 0 AND topic IN ('deploy.requested', 'deploy.cancel_requested')
  AND json_extract(payload, '$.id') IN (SELECT id FROM deploys WHERE status NOT IN ('pending', 'running'));
