-- name: GetAutomationCursor :one
SELECT last_created_at, last_event_id FROM automation_cursors WHERE automation_id = ?;

-- name: SetAutomationCursor :exec
-- Only ever advances in commit order (rowid): a run report that lands after a skip must not rewind past it.
INSERT INTO automation_cursors (automation_id, last_created_at, last_event_id, updated_at)
VALUES (?, ?, ?, ?)
ON CONFLICT(automation_id) DO UPDATE SET last_created_at = excluded.last_created_at, last_event_id = excluded.last_event_id, updated_at = excluded.updated_at
WHERE COALESCE((SELECT o.rowid FROM outbox AS o WHERE o.id = excluded.last_event_id), 0) > COALESCE((SELECT o.rowid FROM outbox AS o WHERE o.id = automation_cursors.last_event_id), 0);

-- name: ListAutomationIDsMadeBy :many
SELECT id FROM automations WHERE created_by = ?;

-- name: ListAutomationIDsInWorkspace :many
SELECT id FROM automations WHERE workspace_id = ?;

-- name: AutomationSkipping :one
SELECT skipping FROM automation_cursors WHERE automation_id = ?;

-- name: SetAutomationSkipping :exec
UPDATE automation_cursors SET skipping = ? WHERE automation_id = ? AND skipping <> ?;

-- name: AddAutomationReplay :exec
INSERT INTO automation_replays (automation_id, event_id, created_at) VALUES (?, ?, ?) ON CONFLICT DO NOTHING;

-- name: DeleteAutomationReplay :exec
DELETE FROM automation_replays WHERE automation_id = ? AND event_id = ?;

-- name: ListAutomationReplays :many
SELECT o.id, o.topic, o.payload, o.created_at, o.held_to FROM automation_replays AS r JOIN outbox AS o ON o.id = r.event_id
WHERE r.automation_id = ? ORDER BY o.rowid LIMIT ?;
