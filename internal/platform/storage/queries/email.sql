-- name: GetEmailEnabled :one
SELECT enabled FROM email_settings WHERE id = 1;

-- name: SetEmailEnabled :exec
INSERT INTO email_settings (id, enabled, updated_by, updated_at) VALUES (1, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET enabled = excluded.enabled, updated_by = excluded.updated_by, updated_at = excluded.updated_at;

-- name: GetEmailPreference :one
SELECT * FROM email_preferences WHERE user_id = ?;

-- name: GetEmailPreferenceByToken :one
SELECT * FROM email_preferences WHERE unsubscribe_token = ?;

-- name: UpsertEmailPreference :exec
INSERT INTO email_preferences (user_id, address, level, mailed_through, unsubscribe_token, updated_at) VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (user_id) DO UPDATE SET address = excluded.address, level = excluded.level, mailed_through = excluded.mailed_through,
  unsubscribe_token = excluded.unsubscribe_token, updated_at = excluded.updated_at;

-- name: SetEmailMailedThrough :exec
UPDATE email_preferences SET mailed_through = sqlc.arg(through) WHERE user_id = sqlc.arg(user_id) AND mailed_through < sqlc.arg(through);

-- name: ListMissedMailDue :many
-- Each active person mailing missed items, with the oldest unread item newer than what they were last mailed; only
-- opted-in people are read, and each one's items through idx_notifications_user_created.
SELECT e.user_id, e.address, e.level, e.mailed_through, e.unsubscribe_token, CAST(MIN(n.created_at) AS INTEGER) AS oldest
FROM email_preferences e
JOIN users u ON u.id = e.user_id AND u.account_status = 'active'
JOIN notifications n ON n.user_id = e.user_id AND n.created_at > e.mailed_through AND n.read = 0
  AND (e.level = 'all' OR n.kind IN ('ticket.mentioned', 'doc.mentioned'))
WHERE e.level <> 'off'
GROUP BY e.user_id;

-- name: ListMissedMailItems :many
-- One person's unread items newer than mailed_through, oldest first, with their workspace's slug for the inbox link.
SELECT n.id, n.kind, n.subject_title, n.created_at, CAST(COALESCE(w.slug, '') AS TEXT) AS workspace_slug,
       CAST(COALESCE(w.name, '') AS TEXT) AS workspace_name
FROM notifications n
LEFT JOIN workspaces w ON w.id = n.workspace_id
WHERE n.user_id = sqlc.arg(user_id) AND n.created_at > sqlc.arg(after) AND n.read = 0
  AND (CAST(sqlc.arg(level) AS TEXT) = 'all' OR n.kind IN ('ticket.mentioned', 'doc.mentioned'))
ORDER BY n.created_at, n.id
LIMIT sqlc.arg(page_limit);
