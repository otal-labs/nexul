-- name: CreateAutomationRun :exec
INSERT INTO automation_runs (id, automation_id, event_topic, event_id, outcome, error, started_at, finished_at, duration_ms, logs, created_at, started_by, inputs)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetAutomationRun :one
SELECT * FROM automation_runs WHERE id = ?;

-- name: ListAutomationRunsByAutomation :many
SELECT * FROM automation_runs WHERE automation_id = ? ORDER BY started_at DESC, id DESC LIMIT ?;

-- name: DeleteAutomationRunsOlderThan :execrows
DELETE FROM automation_runs WHERE id IN (SELECT r.id FROM automation_runs AS r WHERE r.created_at < sqlc.arg(before) LIMIT sqlc.arg(max_rows));

-- name: ListFailedAutomationRunsByAutomation :many
SELECT * FROM automation_runs WHERE automation_id = ? AND outcome <> 'success' ORDER BY started_at DESC, id DESC LIMIT ?;

-- name: CountOtherAutomationSteps :one
SELECT COUNT(*) FROM automation_steps WHERE automation_id = ? AND event_id = ? AND name <> ?;

-- A done step is never overwritten, so a stored result can't be replaced by a later attempt.
-- name: SaveAutomationStep :exec
INSERT INTO automation_steps (automation_id, event_id, name, run_id, status, result, error, attempts, started_at, finished_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (automation_id, event_id, name) DO UPDATE SET
    run_id = excluded.run_id, status = excluded.status, result = excluded.result, error = excluded.error,
    attempts = excluded.attempts, started_at = excluded.started_at, finished_at = excluded.finished_at
WHERE automation_steps.status <> 'done';

-- name: ListAutomationSteps :many
SELECT * FROM automation_steps WHERE automation_id = ? AND event_id = ? ORDER BY started_at, name;

-- name: DeleteAutomationStepsOlderThan :execrows
DELETE FROM automation_steps WHERE rowid IN (SELECT s.rowid FROM automation_steps AS s WHERE s.finished_at < sqlc.arg(before) LIMIT sqlc.arg(max_rows));

-- name: CountAutomationStepsOfOtherEvents :one
SELECT COUNT(*) FROM automation_steps WHERE automation_id = ? AND event_id <> ?;

-- Delivery is sequential, so every other event's steps belong to a settled event and only show in its run's read.
-- name: DeleteOldestAutomationStepsOfOtherEvents :exec
DELETE FROM automation_steps WHERE rowid IN (
    SELECT s.rowid FROM automation_steps AS s WHERE s.automation_id = sqlc.arg(automation_id) AND s.event_id <> sqlc.arg(event_id)
    ORDER BY s.finished_at, s.rowid LIMIT sqlc.arg(max_rows));
