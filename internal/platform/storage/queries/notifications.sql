-- name: CreateNotificationIfAbsent :execrows
-- NOT EXISTS collapses repeats while an unread row exists in the same inbox; BumpUnreadNotification then lifts that row.
INSERT INTO notifications (id, user_id, workspace_id, kind, subject_type, subject_id, subject_title, read, read_at, created_at)
SELECT sqlc.arg(id), sqlc.arg(user_id), sqlc.arg(workspace_id), sqlc.arg(kind), sqlc.arg(subject_type), sqlc.arg(subject_id), sqlc.arg(subject_title), sqlc.arg(read), sqlc.narg(read_at), sqlc.arg(created_at)
WHERE NOT EXISTS (
  SELECT 1 FROM notifications
  WHERE user_id = sqlc.arg(user_id) AND workspace_id = sqlc.arg(workspace_id) AND kind = sqlc.arg(kind) AND subject_type = sqlc.arg(subject_type) AND subject_id = sqlc.arg(subject_id) AND read = 0
);

-- name: BumpUnreadNotification :execrows
-- A repeat on an unread row takes over that row under its own event's id, so it rises in the inbox and a redelivery of
-- the same event finds its id taken and does nothing.
UPDATE notifications SET id = sqlc.arg(id), subject_title = sqlc.arg(subject_title), created_at = sqlc.arg(created_at)
WHERE id = (
  SELECT n.id FROM notifications n
  WHERE n.user_id = sqlc.arg(user_id) AND n.workspace_id = sqlc.arg(workspace_id) AND n.kind = sqlc.arg(kind) AND n.subject_type = sqlc.arg(subject_type) AND n.subject_id = sqlc.arg(subject_id) AND n.read = 0 AND n.id <> sqlc.arg(id)
  ORDER BY n.created_at DESC LIMIT 1
);

-- name: ListNotificationsPage :many
-- An empty workspace_id lists every workspace. A doc's folder and the subject's project are read at read time, never
-- stored on the row, because a doc or ticket can move after the notice was sent. scoped leaves out a notice from a
-- workspace the reader left or about a project they cannot open (ADR 0140); when they open every project the subject is
-- never looked up, and otherwise each row looks up its own subject's table only. The folder is read for the page's rows
-- alone.
SELECT sqlc.embed(n),
       CAST(COALESCE((SELECT f.id FROM docs d JOIN doc_folders f ON f.id = d.folder_id WHERE n.subject_type = 'doc' AND d.id = n.subject_id), '') AS TEXT) AS folder_id,
       CAST(COALESCE((SELECT f.name FROM docs d JOIN doc_folders f ON f.id = d.folder_id WHERE n.subject_type = 'doc' AND d.id = n.subject_id), '') AS TEXT) AS folder_name,
       CAST(COALESCE((SELECT f.is_default FROM docs d JOIN doc_folders f ON f.id = d.folder_id WHERE n.subject_type = 'doc' AND d.id = n.subject_id), 0) AS INTEGER) AS folder_is_default,
       CAST(COALESCE(CASE n.subject_type WHEN 'ticket' THEN (SELECT t.project_id FROM tickets t WHERE t.id = n.subject_id)
         WHEN 'doc' THEN (SELECT d.project_id FROM docs d WHERE d.id = n.subject_id)
         WHEN 'memory' THEN (SELECT m.project_id FROM memories m WHERE m.id = n.subject_id)
         WHEN 'stack' THEN (SELECT st.project_id FROM stacks st WHERE st.id = n.subject_id)
         WHEN 'interview' THEN n.subject_id WHEN 'shipped' THEN n.subject_id WHEN 'secret_findings' THEN n.subject_id END, '') AS TEXT) AS project_id
FROM notifications n
WHERE n.user_id = sqlc.arg(user_id) AND (sqlc.arg(workspace_id) = '' OR n.workspace_id = sqlc.arg(workspace_id))
  AND (NOT sqlc.arg(unread_only) OR n.read = 0)
  AND (NOT sqlc.arg(scoped) OR n.workspace_id = '' OR n.workspace_id IN (SELECT value FROM json_each(sqlc.arg(workspace_ids))))
  AND (NOT sqlc.arg(scoped)
       OR NOT EXISTS (SELECT 1 FROM projects p WHERE p.id NOT IN (SELECT value FROM json_each(sqlc.arg(project_ids))))
       OR COALESCE(CASE n.subject_type WHEN 'ticket' THEN (SELECT t.project_id FROM tickets t WHERE t.id = n.subject_id)
         WHEN 'doc' THEN (SELECT d.project_id FROM docs d WHERE d.id = n.subject_id)
         WHEN 'memory' THEN (SELECT m.project_id FROM memories m WHERE m.id = n.subject_id)
         WHEN 'stack' THEN (SELECT st.project_id FROM stacks st WHERE st.id = n.subject_id)
         WHEN 'interview' THEN n.subject_id WHEN 'shipped' THEN n.subject_id WHEN 'secret_findings' THEN n.subject_id END, '') IN (SELECT '' UNION ALL SELECT value FROM json_each(sqlc.arg(project_ids))))
ORDER BY n.created_at DESC, n.id DESC
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountNotificationsPage :one
-- How many notifications ListNotificationsPage pages over, under the same filters.
SELECT COUNT(*)
FROM notifications n
WHERE n.user_id = sqlc.arg(user_id) AND (sqlc.arg(workspace_id) = '' OR n.workspace_id = sqlc.arg(workspace_id))
  AND (NOT sqlc.arg(unread_only) OR n.read = 0)
  AND (NOT sqlc.arg(scoped) OR n.workspace_id = '' OR n.workspace_id IN (SELECT value FROM json_each(sqlc.arg(workspace_ids))))
  AND (NOT sqlc.arg(scoped)
       OR NOT EXISTS (SELECT 1 FROM projects p WHERE p.id NOT IN (SELECT value FROM json_each(sqlc.arg(project_ids))))
       OR COALESCE(CASE n.subject_type WHEN 'ticket' THEN (SELECT t.project_id FROM tickets t WHERE t.id = n.subject_id)
         WHEN 'doc' THEN (SELECT d.project_id FROM docs d WHERE d.id = n.subject_id)
         WHEN 'memory' THEN (SELECT m.project_id FROM memories m WHERE m.id = n.subject_id)
         WHEN 'stack' THEN (SELECT st.project_id FROM stacks st WHERE st.id = n.subject_id)
         WHEN 'interview' THEN n.subject_id WHEN 'shipped' THEN n.subject_id WHEN 'secret_findings' THEN n.subject_id END, '') IN (SELECT '' UNION ALL SELECT value FROM json_each(sqlc.arg(project_ids))));

-- name: CountUnreadNotificationsByProject :many
-- Without table statistics SQLite reads every notification the user has, read ones included, through the inbox index.
SELECT n.workspace_id, CAST(COALESCE(t.project_id, d.project_id, m.project_id, st.project_id, CASE n.subject_type WHEN 'interview' THEN n.subject_id WHEN 'shipped' THEN n.subject_id WHEN 'secret_findings' THEN n.subject_id END, '') AS TEXT) AS project_id, COUNT(*) AS unread
FROM notifications n INDEXED BY idx_notifications_user_unread
LEFT JOIN docs d ON n.subject_type = 'doc' AND d.id = n.subject_id
LEFT JOIN tickets t ON n.subject_type = 'ticket' AND t.id = n.subject_id
LEFT JOIN memories m ON n.subject_type = 'memory' AND m.id = n.subject_id
LEFT JOIN stacks st ON n.subject_type = 'stack' AND st.id = n.subject_id
WHERE n.user_id = sqlc.arg(user_id) AND n.read = 0 AND (sqlc.arg(workspace_id) = '' OR n.workspace_id = sqlc.arg(workspace_id))
  AND NOT EXISTS (SELECT 1 FROM workspaces w WHERE w.id = n.workspace_id AND w.archived_at IS NOT NULL)
GROUP BY n.workspace_id, 2;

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

-- name: MarkNotificationUnread :execrows
-- Clearing read_at takes the row out of the read-retention sweep until it is read again.
UPDATE notifications SET read = 0, read_at = NULL WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id);

-- name: MarkAllNotificationsRead :exec
UPDATE notifications SET read = 1, read_at = sqlc.arg(read_at)
WHERE user_id = sqlc.arg(user_id) AND read = 0 AND (sqlc.arg(workspace_id) = '' OR workspace_id = sqlc.arg(workspace_id));

-- name: DeleteNotificationsCreatedBefore :execrows
DELETE FROM notifications WHERE created_at < ?;

-- name: DeleteNotificationsReadBefore :execrows
DELETE FROM notifications WHERE read_at IS NOT NULL AND read_at < ?;
