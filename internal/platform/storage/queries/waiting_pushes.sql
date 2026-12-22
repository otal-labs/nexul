-- name: KeepWaitingPush :exec
INSERT INTO waiting_pushes (stack_id, ref, rule_name, deploy_id, created_at)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT(stack_id) DO UPDATE SET ref = excluded.ref, rule_name = excluded.rule_name, deploy_id = excluded.deploy_id, created_at = excluded.created_at;

-- name: GetWaitingPush :one
SELECT * FROM waiting_pushes WHERE stack_id = ?;

-- name: ListWaitingPushStacks :many
SELECT stack_id FROM waiting_pushes ORDER BY created_at, stack_id;

-- name: DropWaitingPush :exec
DELETE FROM waiting_pushes WHERE stack_id = ?;

-- name: DropWaitingPushOf :exec
DELETE FROM waiting_pushes WHERE stack_id = ? AND ref = ?;
