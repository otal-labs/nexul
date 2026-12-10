-- name: IntakeFormOfProject :one
SELECT project_id, site, title, updated_by, updated_at FROM intake_forms WHERE project_id = ?;

-- name: IntakeFormBySite :one
-- An off form, and one in an archived workspace, answers as an address that never existed.
SELECT f.project_id, f.site, f.title, f.updated_by, f.updated_at FROM intake_forms f
JOIN projects p ON p.id = f.project_id
JOIN workspaces w ON w.id = p.workspace_id
WHERE f.site = ? AND f.site <> '' AND w.archived_at IS NULL;

-- name: UpsertIntakeForm :exec
INSERT INTO intake_forms (project_id, site, title, updated_by, updated_at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT(project_id) DO UPDATE SET site = excluded.site, title = excluded.title, updated_by = excluded.updated_by,
    updated_at = excluded.updated_at;

-- name: IntakeFiledSince :one
-- What a project's intake form filed since then, for its daily cap: reports and their images' bytes.
SELECT COUNT(*) AS reports,
    CAST(COALESCE(SUM((SELECT SUM(a.size) FROM attachments a WHERE a.ticket_id = t.id)), 0) AS INTEGER) AS bytes
FROM tickets t WHERE t.project_id = ? AND t.reporter_kind = 'form' AND t.created_at >= ?;
