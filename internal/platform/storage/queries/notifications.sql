-- name: CreateNotificationIfAbsent :execrows
-- NOT EXISTS collapses repeats while an unread row exists in the same inbox; BumpUnreadNotification then lifts that row.
INSERT INTO notifications (id, user_id, workspace_id, kind, subject_type, subject_id, subject_title, read, read_at, created_at, covers_since)
SELECT sqlc.arg(id), sqlc.arg(user_id), sqlc.arg(workspace_id), sqlc.arg(kind), sqlc.arg(subject_type), sqlc.arg(subject_id), sqlc.arg(subject_title), sqlc.arg(read), sqlc.narg(read_at), sqlc.arg(created_at), sqlc.narg(covers_since)
WHERE NOT EXISTS (
  SELECT 1 FROM notifications
  WHERE user_id = sqlc.arg(user_id) AND workspace_id = sqlc.arg(workspace_id) AND kind = sqlc.arg(kind) AND subject_type = sqlc.arg(subject_type) AND subject_id = sqlc.arg(subject_id) AND read = 0
);

-- name: BumpUnreadNotification :execrows
-- A repeat on an unread row takes over that row under its own event's id, so it rises in the inbox. One whose id is taken,
-- by this row or by an older one since read, was told already and does nothing.
UPDATE notifications SET id = sqlc.arg(id), subject_title = sqlc.arg(subject_title), created_at = sqlc.arg(created_at), covers_since = sqlc.narg(covers_since)
WHERE id = (
  SELECT n.id FROM notifications n
  WHERE n.user_id = sqlc.arg(user_id) AND n.workspace_id = sqlc.arg(workspace_id) AND n.kind = sqlc.arg(kind) AND n.subject_type = sqlc.arg(subject_type) AND n.subject_id = sqlc.arg(subject_id) AND n.read = 0
    AND NOT EXISTS (SELECT 1 FROM notifications told WHERE told.id = sqlc.arg(id))
  ORDER BY n.created_at DESC LIMIT 1
);

-- name: ListNotificationsByIDs :many
-- A doc's folder is read at read time, never stored on the row, because a doc can move after the notice was sent.
SELECT sqlc.embed(n),
       CAST(COALESCE((SELECT f.id FROM docs d JOIN doc_folders f ON f.id = d.folder_id WHERE n.subject_type = 'doc' AND d.id = n.subject_id), '') AS TEXT) AS folder_id,
       CAST(COALESCE((SELECT f.name FROM docs d JOIN doc_folders f ON f.id = d.folder_id WHERE n.subject_type = 'doc' AND d.id = n.subject_id), '') AS TEXT) AS folder_name,
       CAST(COALESCE((SELECT f.is_default FROM docs d JOIN doc_folders f ON f.id = d.folder_id WHERE n.subject_type = 'doc' AND d.id = n.subject_id), 0) AS INTEGER) AS folder_is_default,
       COALESCE(t.title, '') AS ticket_title, COALESCE(p.prefix, '') AS ticket_prefix, COALESCE(t.number, 0) AS ticket_number
FROM notifications n
LEFT JOIN tickets t ON n.subject_type = 'ticket' AND t.id = n.subject_id
LEFT JOIN projects p ON p.id = t.project_id
WHERE n.id IN (SELECT value FROM json_each(sqlc.arg(ids)));

-- name: MarkNotificationRead :execrows
-- Reading an already read row keeps its first read time, so marking it again never extends its retention.
UPDATE notifications SET read = 1, read_at = COALESCE(read_at, sqlc.arg(read_at)) WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id);

-- name: RewordNewestNotification :execrows
-- Only the newest notice of the kind on the subject, so an older one never takes a later run's wording.
UPDATE notifications SET subject_title = sqlc.arg(to_title)
WHERE id = (
  SELECT n.id FROM notifications n
  WHERE n.user_id = sqlc.arg(user_id) AND n.kind = sqlc.arg(kind) AND n.subject_type = sqlc.arg(subject_type) AND n.subject_id = sqlc.arg(subject_id)
  ORDER BY n.created_at DESC, n.id DESC LIMIT 1
) AND notifications.subject_title = sqlc.arg(from_title);

-- name: ListPeopleNotifiedSince :many
-- Whose notices of the kind on the subject came since, a person once for each; idx_notifications_created serves it.
SELECT user_id FROM notifications WHERE created_at >= sqlc.arg(since) AND kind = sqlc.arg(kind) AND subject_type = sqlc.arg(subject_type) AND subject_id = sqlc.arg(subject_id);

-- name: CloseNewestNotification :execrows
-- Turns the newest notice of from_kind on the subject into one of kind, unread and at the top again, unless it was turned
-- already. A redelivery whose notice stands says nothing of a page that came since, so it leaves that one open.
UPDATE notifications SET id = sqlc.arg(id), kind = sqlc.arg(kind), subject_title = sqlc.arg(subject_title), created_at = sqlc.arg(created_at), read = 0, read_at = NULL
WHERE notifications.kind = sqlc.arg(from_kind) AND notifications.id = (
  SELECT n.id FROM notifications n
  WHERE n.user_id = sqlc.arg(user_id) AND n.kind IN (sqlc.arg(from_kind), sqlc.arg(kind)) AND n.subject_type = sqlc.arg(subject_type) AND n.subject_id = sqlc.arg(subject_id)
    AND NOT EXISTS (SELECT 1 FROM notifications told WHERE told.id = sqlc.arg(id))
  ORDER BY n.created_at DESC, n.id DESC LIMIT 1
);

-- name: ListNoticesToWithdraw :many
-- The notices whose id starts with prefix but not with keep, over the primary key; until is prefix with its last byte raised by one.
SELECT id, user_id, workspace_id FROM notifications
WHERE id >= sqlc.arg(prefix) AND id < sqlc.arg(until) AND substr(id, 1, length(sqlc.arg(keep))) <> sqlc.arg(keep);

-- name: DeleteNotices :exec
DELETE FROM notifications WHERE id IN (SELECT value FROM json_each(sqlc.arg(ids)));

-- name: MarkNotificationUnread :execrows
-- Clearing read_at takes the row out of the read-retention sweep until it is read again.
UPDATE notifications SET read = 0, read_at = NULL WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id);

-- name: DeleteNotificationsCreatedBefore :execrows
DELETE FROM notifications WHERE created_at < ?;

-- name: DeleteNotificationsReadBefore :execrows
DELETE FROM notifications WHERE read_at IS NOT NULL AND read_at < ?;
