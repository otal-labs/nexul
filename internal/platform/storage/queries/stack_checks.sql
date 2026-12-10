-- name: CreateStackCheck :exec
INSERT INTO stack_checks (
    id, stack_id, kind, name, hostname, path, token_hash, interval_seconds, grace_seconds, enabled, status, next_run_at,
    history, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetStackCheck :one
SELECT * FROM stack_checks WHERE id = ?;

-- name: GetStackCheckByToken :one
SELECT * FROM stack_checks WHERE token_hash = ? AND token_hash <> '';

-- name: ListStackChecks :many
SELECT * FROM stack_checks WHERE stack_id = ? ORDER BY created_at, id;

-- name: CountStackChecksInWorkspace :one
SELECT COUNT(*) FROM stack_checks c
JOIN stacks s ON s.id = c.stack_id
JOIN projects p ON p.id = s.project_id
WHERE p.workspace_id = ?;

-- name: UpdateStackCheck :execrows
UPDATE stack_checks SET
    name = ?, path = ?, token_hash = ?, interval_seconds = ?, grace_seconds = ?, enabled = ?, status = ?, status_code = ?,
    checked_at = ?, next_run_at = ?, fail_streak = ?, ok_streak = ?, failing_since = ?, episode_id = ?,
    cert_expires_at = ?, cert_warned = ?, history = ?, updated_at = ?
WHERE id = ?;

-- name: DeleteStackCheck :execrows
DELETE FROM stack_checks WHERE id = ?;

-- name: DueStackChecks :many
SELECT * FROM stack_checks WHERE enabled = 1 AND next_run_at <= ? ORDER BY next_run_at, id LIMIT ?;

-- name: NextStackCheckDue :one
SELECT MIN(next_run_at) FROM stack_checks WHERE enabled = 1;

-- name: ResumeStackChecks :exec
UPDATE stack_checks SET next_run_at = CASE
    WHEN kind = 'heartbeat' THEN MAX(COALESCE(next_run_at, 0), sqlc.arg(now) + interval_seconds + grace_seconds)
    ELSE sqlc.arg(now) + abs(random()) % 60
END
WHERE enabled = 1 AND (kind = 'heartbeat' OR next_run_at < sqlc.arg(now));
