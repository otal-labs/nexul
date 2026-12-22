-- name: CreateProjectExport :exec
INSERT INTO project_exports (id, workspace_id, project_id, state, created_by, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: GetProjectExport :one
SELECT * FROM project_exports WHERE id = ?;

-- name: ListProjectExportsByWorkspace :many
SELECT * FROM project_exports WHERE workspace_id = ? ORDER BY created_at DESC, id DESC LIMIT ?;

-- name: ListLiveProjectExports :many
SELECT * FROM project_exports WHERE state IN ('queued', 'completed') ORDER BY created_at, id;

-- name: MoveProjectExport :execrows
UPDATE project_exports SET state = ?, tickets = ?, comments = ?, docs = ?, files = ?, size = ?, error = ?,
    updated_at = ?, expires_at = ?
WHERE id = sqlc.arg(id) AND state = sqlc.arg(from_state);

-- name: ExportTicketsPage :many
-- Keyset on (created_at, id) over idx_tickets_project_created_id, so each page reads only its own rows.
-- A developer or tester is a user id, read as its login, or a login nobody has signed in with, read as is.
SELECT t.id, t.number, p.prefix, t.title, t.body,
    CAST(COALESCE(d.login, t.developer) AS TEXT) AS developer, CAST(COALESCE(te.login, t.tester) AS TEXT) AS tester, t.reporter_login, t.due_on, t.priority, t.created_at, t.updated_at,
    CAST(COALESCE(s.name, '') AS TEXT) AS status_name, CAST(COALESCE(s.kind, '') AS TEXT) AS status_kind,
    CAST(COALESCE(c.name, '') AS TEXT) AS category, CAST(COALESCE(tt.name, '') AS TEXT) AS type_name,
    CAST(COALESCE(cv.id, '') AS TEXT) AS conversation_id
FROM tickets t
JOIN projects p ON p.id = t.project_id
LEFT JOIN users d ON d.id = t.developer
LEFT JOIN users te ON te.id = t.tester
LEFT JOIN statuses s ON s.id = t.status
LEFT JOIN categories c ON c.id = t.category_id
LEFT JOIN ticket_types tt ON tt.id = t.type_id
LEFT JOIN conversations cv ON cv.ticket_id = t.id
WHERE t.project_id = sqlc.arg(project_id)
    AND (t.created_at > sqlc.arg(after_at) OR (t.created_at = sqlc.arg(after_at) AND t.id > sqlc.arg(after_id)))
ORDER BY t.created_at, t.id
LIMIT sqlc.arg(page_size);

-- name: ExportTicketLabels :many
SELECT ticket_id, label FROM ticket_labels WHERE ticket_id IN (SELECT value FROM json_each(sqlc.arg(ticket_ids)))
ORDER BY ticket_id, label;

-- name: ExportTicketFieldValues :many
SELECT v.ticket_id, f.name, v.value FROM ticket_field_values v JOIN ticket_fields f ON f.id = v.field_id
WHERE v.ticket_id IN (SELECT value FROM json_each(sqlc.arg(ticket_ids))) AND f.project_id = sqlc.arg(project_id) AND f.removed = 0;

-- name: ExportTicketLinks :many
SELECT ticket_id, kind, CAST(COALESCE(target_id, '') AS TEXT) AS target_id FROM ticket_links
WHERE ticket_id IN (SELECT value FROM json_each(sqlc.arg(ticket_ids))) AND kind IN ('blocked_by', 'found_in', 'parent')
ORDER BY ticket_id, kind, target_id;

-- name: ExportPeople :many
-- A login a removed account shares with a newer one names the newest.
SELECT login, CAST(COALESCE(NULLIF(display_name, ''), NULLIF(name, ''), login) AS TEXT) AS name FROM users
WHERE login IN (SELECT value FROM json_each(sqlc.arg(logins)))
ORDER BY login, created_at;

-- name: ExportCommentsPage :many
-- Keyset on (created_at, id) within the page's ticket threads, over idx_messages_live; a deleted message stays out.
SELECT m.id, m.conversation_id, m.body, m.author_kind, CAST(COALESCE(u.login, '') AS TEXT) AS author_login,
    CAST(COALESCE(NULLIF(m.author_name, ''), NULLIF(u.display_name, ''), NULLIF(u.name, ''), u.login, '') AS TEXT) AS author_name,
    CAST(COALESCE(m.attachment_id, '') AS TEXT) AS attachment_id, m.created_at
FROM messages m
LEFT JOIN users u ON u.id = m.author_id
WHERE m.conversation_id IN (SELECT value FROM json_each(sqlc.arg(conversation_ids))) AND m.deleted_at IS NULL
    AND (m.created_at > sqlc.arg(after_at) OR (m.created_at = sqlc.arg(after_at) AND m.id > sqlc.arg(after_id)))
ORDER BY m.created_at, m.id
LIMIT sqlc.arg(page_size);

-- name: ExportAttachmentsOf :many
-- Never reads data, so a page of a thousand files costs their names, not their bytes. A thread's file goes only while a
-- live message names it: deleting a message keeps its upload, which must not leave the instance.
SELECT a.id, a.name, a.size, CAST(COALESCE(a.ticket_id, '') AS TEXT) AS ticket_id, CAST(COALESCE(a.doc_id, '') AS TEXT) AS doc_id,
    CAST(COALESCE(a.conversation_id, '') AS TEXT) AS conversation_id
FROM attachments a
WHERE (a.ticket_id IS NOT NULL AND a.ticket_id IN (SELECT value FROM json_each(sqlc.arg(ticket_ids))))
    OR (a.doc_id IS NOT NULL AND a.doc_id IN (SELECT value FROM json_each(sqlc.arg(doc_ids))))
    OR (a.conversation_id IS NOT NULL AND a.conversation_id IN (SELECT value FROM json_each(sqlc.arg(conversation_ids)))
        AND EXISTS (SELECT 1 FROM messages m WHERE m.conversation_id = a.conversation_id AND m.deleted_at IS NULL
            AND (m.attachment_id = a.id OR instr(m.body, a.id) > 0)))
ORDER BY a.id;

-- name: ExportAttachmentData :one
SELECT data FROM attachments WHERE id = ?;

-- name: ExportDocFolders :many
SELECT id, name, parent_id FROM doc_folders WHERE project_id = ? ORDER BY id;

-- name: ExportProject :one
SELECT p.id, p.name, p.prefix, p.workspace_id, w.name AS workspace_name FROM projects p
JOIN workspaces w ON w.id = p.workspace_id WHERE p.id = ?;
