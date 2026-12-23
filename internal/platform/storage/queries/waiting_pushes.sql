-- name: KeepWaitingPush :exec
INSERT INTO waiting_pushes (stack_id, ref, rule_name, deploy_id, created_at)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT(stack_id) DO UPDATE SET ref = excluded.ref, rule_name = excluded.rule_name, deploy_id = excluded.deploy_id, created_at = excluded.created_at, missed = 0;

-- name: GetWaitingPush :one
SELECT sqlc.embed(w), EXISTS (
    SELECT 1 FROM stacks s JOIN projects p ON p.id = s.project_id JOIN workspaces a ON a.id = p.workspace_id
    WHERE s.id = w.stack_id AND a.archived_at IS NOT NULL) AS workspace_archived
FROM waiting_pushes w WHERE w.stack_id = ?;

-- name: ListWaitingPushStacks :many
SELECT stack_id FROM waiting_pushes ORDER BY created_at, stack_id;

-- name: DropWaitingPush :exec
DELETE FROM waiting_pushes WHERE stack_id = ?;

-- name: DropWaitingPushOf :exec
DELETE FROM waiting_pushes WHERE stack_id = ? AND ref = ?;

-- name: MissWaitingPushesInWorkspace :exec
UPDATE waiting_pushes SET missed = 1 WHERE stack_id IN (
    SELECT s.id FROM stacks s JOIN projects p ON p.id = s.project_id WHERE p.workspace_id = ?);
