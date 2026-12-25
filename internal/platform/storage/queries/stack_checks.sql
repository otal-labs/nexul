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
SELECT sqlc.embed(c), EXISTS (
    SELECT 1 FROM stacks s JOIN projects p ON p.id = s.project_id JOIN workspaces w ON w.id = p.workspace_id
    WHERE s.id = c.stack_id AND w.archived_at IS NOT NULL) AS workspace_archived
FROM stack_checks c WHERE c.enabled = 1 AND c.next_run_at <= ? ORDER BY c.next_run_at, c.id LIMIT ?;

-- name: NextStackCheckDue :one
SELECT MIN(next_run_at) FROM stack_checks WHERE enabled = 1;

-- name: ResumeStackChecks :exec
UPDATE stack_checks SET next_run_at = CASE
    WHEN kind = 'heartbeat' THEN MAX(COALESCE(next_run_at, 0), sqlc.arg(now) + interval_seconds + grace_seconds)
    ELSE sqlc.arg(now) + abs(random()) % 60
END
WHERE enabled = 1 AND (kind = 'heartbeat' OR next_run_at < sqlc.arg(now));

-- name: ReplanStackChecks :exec
-- A minute over, for the spread a probe is switched on with.
UPDATE stack_checks SET next_run_at = sqlc.arg(now) + interval_seconds + grace_seconds
WHERE enabled = 1 AND next_run_at > sqlc.arg(now) + interval_seconds + grace_seconds + 60;

-- name: RestartHeartbeatsInWorkspace :exec
UPDATE stack_checks SET next_run_at = sqlc.arg(now) + interval_seconds + grace_seconds
WHERE enabled = 1 AND kind = 'heartbeat' AND stack_id IN (
    SELECT s.id FROM stacks s JOIN projects p ON p.id = s.project_id WHERE p.workspace_id = sqlc.arg(workspace_id));

-- name: ListUptimeReach :many
SELECT c.id, c.stack_id, s.machine, c.hostname, c.status, c.fail_streak, c.failing_since
FROM stack_checks c JOIN stacks s ON s.id = c.stack_id
WHERE c.enabled = 1 AND c.kind = 'http' ORDER BY c.id;

-- name: GetStackCheckPause :one
SELECT paused_at, ended_at FROM stack_check_pause WHERE id = 1;

-- name: SetStackCheckPause :exec
INSERT INTO stack_check_pause (id, paused_at, ended_at) VALUES (1, ?, ?)
ON CONFLICT (id) DO UPDATE SET paused_at = excluded.paused_at, ended_at = excluded.ended_at;

-- name: ClearStackCheckPause :exec
DELETE FROM stack_check_pause WHERE id = 1;
