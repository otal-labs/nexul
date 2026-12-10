-- name: CreateDeploy :exec
INSERT INTO deploys (id, kind, stack_id, service_id, service, target, image, status, strategy,
    triggered_by, rule_id, rule_name, ticket_id, pr_number, created_at, updated_at, address, ref)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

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

-- name: ListDeploysByStatus :many
SELECT * FROM deploys WHERE status = ? ORDER BY created_at DESC;

-- name: CountActiveDeploys :one
SELECT COUNT(*) FROM deploys WHERE stack_id = ? AND status IN ('pending', 'running');

-- name: LastHealthyDeploy :one
-- +status keeps SQLite on the stack's index; the status index walks every healthy deploy on the instance first.
SELECT * FROM deploys WHERE stack_id = ? AND +status = 'healthy' ORDER BY created_at DESC LIMIT 1;

-- name: HealthyDeployAt :one
-- +status keeps SQLite on the stack's index, as LastHealthyDeploy does.
SELECT * FROM deploys WHERE stack_id = ? AND +status = 'healthy' AND updated_at <= ? ORDER BY updated_at DESC, id DESC LIMIT 1;

-- name: UpdateDeployStatus :execrows
UPDATE deploys SET status = ?, updated_at = ? WHERE id = ?;

-- name: SetDeployAddress :execrows
UPDATE deploys SET address = ?, updated_at = ? WHERE id = ?;

-- name: SetDeployCommit :execrows
UPDATE deploys SET commit_sha = ?, updated_at = ? WHERE id = ?;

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
