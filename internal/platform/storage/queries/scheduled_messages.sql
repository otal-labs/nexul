-- name: ScheduledMessageInsert :exec
INSERT INTO scheduled_messages (id, conversation_id, author_id, body, starts_at, send_at, repeats, timezone, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ScheduledMessageGet :one
SELECT * FROM scheduled_messages WHERE id = ?;

-- name: ScheduledMessageUpdate :execrows
-- Only while it is still as it was read, as the send does, or an edit writes back a send time that just went out. Every
-- write moves updated_at on, so it tells one state from the next.
UPDATE scheduled_messages SET body = sqlc.arg(body), starts_at = sqlc.arg(starts_at), send_at = sqlc.arg(send_at),
    repeats = sqlc.arg(repeats), timezone = sqlc.arg(timezone), updated_at = sqlc.arg(updated_at)
WHERE id = sqlc.arg(id) AND updated_at = sqlc.arg(read_updated_at);

-- name: ScheduledMessageDelete :execrows
DELETE FROM scheduled_messages WHERE id = ?;

-- name: ScheduledMessagesPage :many
SELECT * FROM scheduled_messages
WHERE conversation_id = ? AND author_id = ?
ORDER BY send_at, id
LIMIT ? OFFSET ?;

-- name: ScheduledMessagesCount :one
SELECT COUNT(*) FROM scheduled_messages WHERE conversation_id = ? AND author_id = ?;

-- name: ScheduledMessagesDue :many
-- A send_at of 0 is a message missed while its author's account was closed or its workspace archived: it waits for them to
-- pick a time. One in an archived workspace is not due, where nobody may post and the send would drop it.
SELECT * FROM scheduled_messages WHERE send_at > 0 AND send_at <= ?
  AND EXISTS (SELECT 1 FROM users u WHERE u.id = author_id AND u.account_status = 'active')
  AND NOT EXISTS (SELECT 1 FROM conversations c JOIN workspaces w ON w.id = c.workspace_id
    WHERE c.id = scheduled_messages.conversation_id AND w.archived_at IS NOT NULL)
ORDER BY send_at, id LIMIT ?;

-- name: ScheduledMessageNext :one
SELECT send_at FROM scheduled_messages WHERE send_at > 0
  AND EXISTS (SELECT 1 FROM users u WHERE u.id = author_id AND u.account_status = 'active')
  AND NOT EXISTS (SELECT 1 FROM conversations c JOIN workspaces w ON w.id = c.workspace_id
    WHERE c.id = scheduled_messages.conversation_id AND w.archived_at IS NOT NULL)
ORDER BY send_at, id LIMIT 1;

-- name: ScheduledMessagesMissedBy :many
SELECT * FROM scheduled_messages WHERE author_id = ? AND send_at > 0 AND send_at <= ?;

-- name: ScheduledMessagesMissedIn :many
SELECT m.* FROM scheduled_messages m JOIN conversations c ON c.id = m.conversation_id
WHERE c.workspace_id = sqlc.arg(workspace_id) AND m.send_at > 0 AND m.send_at <= sqlc.arg(send_at);

-- name: ScheduledMessageSetSendAt :exec
UPDATE scheduled_messages SET send_at = ?, updated_at = ? WHERE id = ?;

-- name: ScheduledMessageAdvance :execrows
UPDATE scheduled_messages SET send_at = sqlc.arg(next_send_at), updated_at = sqlc.arg(updated_at)
WHERE id = sqlc.arg(id) AND updated_at = sqlc.arg(read_updated_at);

-- name: ScheduledMessageDeleteSent :execrows
DELETE FROM scheduled_messages WHERE id = sqlc.arg(id) AND updated_at = sqlc.arg(read_updated_at);
