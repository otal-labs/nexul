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
