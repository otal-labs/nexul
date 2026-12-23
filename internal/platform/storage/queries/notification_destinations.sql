-- name: CreateNotificationDestination :exec
INSERT INTO notification_destinations (id, workspace_id, name, kind, url, secret, events, project_id, enabled, owner_id, failures, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?);

-- name: UpdateNotificationDestination :execrows
UPDATE notification_destinations
SET name = ?, url = ?, secret = ?, events = ?, project_id = ?, enabled = ?, owner_id = ?, failures = ?, updated_at = ?
WHERE id = ?;

-- name: SetNotificationDestinationFailures :exec
UPDATE notification_destinations SET failures = ?, enabled = enabled AND ? WHERE id = ?;

-- name: DeleteNotificationDestination :execrows
DELETE FROM notification_destinations WHERE id = ?;

-- name: GetNotificationDestination :one
-- owner_closed is its owner's account being disabled or removed, which switches it off whatever its row says (ADR 0569).
SELECT sqlc.embed(n), CAST(EXISTS (SELECT 1 FROM users u WHERE u.id = n.owner_id AND u.account_status != 'active') AS INTEGER) AS owner_closed
FROM notification_destinations n WHERE n.id = ?;

-- name: ListNotificationDestinations :many
SELECT sqlc.embed(n), CAST(EXISTS (SELECT 1 FROM users u WHERE u.id = n.owner_id AND u.account_status != 'active') AS INTEGER) AS owner_closed
FROM notification_destinations n WHERE n.workspace_id = ? ORDER BY n.created_at, n.id;

-- name: SwitchOffDestinationsOf :many
UPDATE notification_destinations SET enabled = 0, updated_at = ? WHERE owner_id = ? AND enabled = 1 RETURNING id, workspace_id;

-- name: ListDestinationsOfOwner :many
-- The destinations that stop with a person's account, in the workspaces still in use.
SELECT n.id, n.name, n.workspace_id, w.name AS workspace_name
FROM notification_destinations n JOIN workspaces w ON w.id = n.workspace_id
WHERE n.owner_id = ? AND n.enabled = 1 AND w.archived_at IS NULL
ORDER BY w.name, n.name, n.id;

-- name: ListNotificationDestinationsFor :many
-- quoted_event is the event as a JSON string, such as "deploy_failed", so one name never matches inside another.
SELECT * FROM notification_destinations
WHERE workspace_id = sqlc.arg(workspace_id) AND enabled = 1
  AND (project_id = '' OR project_id = sqlc.arg(project_id))
  AND instr(events, sqlc.arg(quoted_event)) > 0
  AND NOT EXISTS (SELECT 1 FROM users u WHERE u.id = owner_id AND u.account_status != 'active')
ORDER BY created_at, id;

-- name: EnqueueNotificationDelivery :exec
-- The (destination, event) pair is unique, so an event delivered again, or every log batch of one failed deploy,
-- queues nothing more.
INSERT INTO notification_deliveries (id, destination_id, event_key, event, title, link, subject_type, subject_id, project_id, status, attempts, next_attempt_at, http_status, error, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (destination_id, event_key) DO NOTHING;

-- name: DueNotificationDeliveries :many
-- Each enabled destination's oldest pending send, when it is due: one destination's sends go out in order.
SELECT d.* FROM notification_deliveries d
JOIN notification_destinations n ON n.id = d.destination_id
WHERE d.status = 'pending' AND n.enabled = 1 AND d.next_attempt_at <= sqlc.arg(now)
  AND NOT EXISTS (SELECT 1 FROM users u WHERE u.id = n.owner_id AND u.account_status != 'active')
  AND NOT EXISTS (
    SELECT 1 FROM notification_deliveries e
    WHERE e.destination_id = d.destination_id AND e.status = 'pending'
      AND (e.created_at < d.created_at OR (e.created_at = d.created_at AND e.id < d.id))
  )
ORDER BY d.created_at, d.id
LIMIT sqlc.arg(lim);

-- name: NextNotificationDeliveryAttempt :one
-- When the earliest send DueNotificationDeliveries would read comes due.
SELECT MIN(d.next_attempt_at) FROM notification_deliveries d
JOIN notification_destinations n ON n.id = d.destination_id
WHERE d.status = 'pending' AND n.enabled = 1
  AND NOT EXISTS (SELECT 1 FROM users u WHERE u.id = n.owner_id AND u.account_status != 'active')
  AND NOT EXISTS (
    SELECT 1 FROM notification_deliveries e
    WHERE e.destination_id = d.destination_id AND e.status = 'pending'
      AND (e.created_at < d.created_at OR (e.created_at = d.created_at AND e.id < d.id))
  );

-- name: UpdateNotificationDelivery :execrows
-- Only a pending row: one a switch-off just skipped stays skipped.
UPDATE notification_deliveries SET status = ?, attempts = ?, next_attempt_at = ?, http_status = ?, error = ? WHERE id = ? AND status = 'pending';

-- name: SkipPendingNotificationDeliveries :exec
UPDATE notification_deliveries SET status = 'skipped', error = ? WHERE destination_id = ? AND status = 'pending';

-- name: ListNotificationDeliveries :many
SELECT * FROM notification_deliveries WHERE destination_id = ? ORDER BY created_at DESC, id DESC LIMIT ?;

-- name: LastNotificationDeliveries :many
SELECT d.* FROM notification_deliveries d
JOIN notification_destinations n ON n.id = d.destination_id
WHERE n.workspace_id = ? AND d.id = (
    SELECT x.id FROM notification_deliveries x WHERE x.destination_id = d.destination_id ORDER BY x.created_at DESC, x.id DESC LIMIT 1
);

-- name: DeleteFinishedNotificationDeliveries :execrows
DELETE FROM notification_deliveries WHERE status != 'pending' AND created_at < ?;
