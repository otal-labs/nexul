-- name: GetAutoRunCaps :one
SELECT * FROM auto_run_caps WHERE workspace_id = ?;

-- name: UpsertAutoRunCaps :exec
INSERT INTO auto_run_caps (workspace_id, monthly_runs, breaker_runs, updated_by, updated_at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT(workspace_id) DO UPDATE SET monthly_runs = excluded.monthly_runs, breaker_runs = excluded.breaker_runs,
    updated_by = excluded.updated_by, updated_at = excluded.updated_at,
    noticed_percent = CASE WHEN auto_run_caps.monthly_runs = excluded.monthly_runs THEN auto_run_caps.noticed_percent ELSE 0 END;

-- name: NoteAutoRunCapCrossed :execrows
UPDATE auto_run_caps SET noticed_percent = sqlc.arg(percent), noticed_at = sqlc.arg(at)
WHERE workspace_id = sqlc.arg(workspace_id) AND NOT (noticed_at >= sqlc.arg(month_start) AND noticed_percent >= sqlc.arg(percent));

-- name: UntripWorkspacePlayBreakers :exec
UPDATE play_breakers SET tripped = 0, reset_by = ?, reset_at = ? WHERE workspace_id = ? AND tripped = 1;

-- name: CountPlayQueueStartedInWorkspace :one
SELECT (SELECT COUNT(*) FROM play_queue WHERE play_queue.workspace_id = @workspace_id AND status = 'started' AND decided_at >= @since)
  + (SELECT COUNT(*) FROM messages m JOIN conversations c ON c.id = m.conversation_id
     WHERE c.workspace_id = @workspace_id AND m.ask_status IN ('accepted', 'replied') AND m.ask_decided_at >= @since);

-- name: CountPlayQueueStartedOnTarget :one
SELECT COUNT(*) FROM play_queue
WHERE target_type = ? AND target_id = ? AND play_id = ? AND status = 'started' AND decided_at >= ?;

-- name: ListPlayQueueStartedOutcomes :many
SELECT t.state, t.last_error FROM play_queue q JOIN play_trails t ON t.id = q.trail_id
WHERE q.target_type = ? AND q.target_id = ? AND q.play_id = ? AND q.status = 'started' AND q.decided_at >= ?
ORDER BY q.decided_at DESC, q.id DESC
LIMIT 2;

-- name: GetPlayBreaker :one
SELECT * FROM play_breakers WHERE play_id = ? AND target_type = ? AND target_id = ?;

-- name: GetPlayBreakerByID :one
SELECT * FROM play_breakers WHERE id = ?;

-- name: ListTrippedPlayBreakersByTarget :many
SELECT * FROM play_breakers WHERE target_type = ? AND target_id = ? AND tripped = 1 ORDER BY tripped_at, id;

-- name: UpsertPlayBreaker :exec
INSERT INTO play_breakers (id, workspace_id, project_id, play_id, play_label, target_type, target_id, tripped, reason, tripped_at, reset_by, reset_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(play_id, target_type, target_id) DO UPDATE SET play_label = excluded.play_label, tripped = excluded.tripped,
    reason = excluded.reason, tripped_at = excluded.tripped_at, reset_by = excluded.reset_by, reset_at = excluded.reset_at;
