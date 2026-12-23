-- name: NoteLeftStackCopies :exec
-- Only what was deployed elsewhere since the last healthy deploy on this machine: that one saw to what came before it. A failed
-- deploy counts when its log has the step that starts containers (swap.go, executor.go); a build that failed left none.
INSERT INTO left_stack_copies (stack_id, machine, slug, deploy_id, since)
SELECT DISTINCT d.stack_id, d.target, CAST(sqlc.arg(slug) AS TEXT), CAST(sqlc.arg(deploy_id) AS TEXT), CAST(sqlc.arg(since) AS INTEGER) FROM deploys AS d
WHERE d.stack_id = sqlc.arg(stack_id) AND d.target <> sqlc.arg(target) AND d.target IN (SELECT m.name FROM machines AS m)
  AND (d.status = 'healthy' OR EXISTS (SELECT 1 FROM deploy_log_lines AS l WHERE l.deploy_id = d.id AND l.phase = 'deploy'
      AND (l.line LIKE 'docker run %' OR l.line LIKE 'docker compose % up %' OR l.line LIKE 'start new: %')))
  AND (d.created_at, d.id) < (sqlc.arg(since), sqlc.arg(deploy_id))
  AND d.created_at >= COALESCE((SELECT MAX(p.created_at) FROM deploys AS p WHERE p.stack_id = sqlc.arg(stack_id) AND p.target = sqlc.arg(target)
      AND +p.status = 'healthy' AND (p.created_at, p.id) < (sqlc.arg(since), sqlc.arg(deploy_id))), 0)
ON CONFLICT(stack_id, machine) DO UPDATE SET deploy_id = excluded.deploy_id;

-- name: ListLeftStackCopies :many
SELECT * FROM left_stack_copies ORDER BY since, stack_id, machine;

-- name: DropLeftStackCopy :exec
DELETE FROM left_stack_copies WHERE stack_id = ? AND machine = ?;

-- name: RenameMachineInLeftStackCopies :exec
UPDATE left_stack_copies SET machine = sqlc.arg(new_name) WHERE machine = sqlc.arg(old_name);

-- name: DeleteMachineLeftStackCopies :exec
DELETE FROM left_stack_copies WHERE machine = ?;
