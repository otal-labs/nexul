-- name: CreateStatus :exec
-- A slot another create took first sends this one to the end, so two creates racing on one list never share a position.
INSERT INTO statuses (id, project_id, name, position, kind, icon, created_at, updated_at)
VALUES (sqlc.arg(id), sqlc.arg(project_id), sqlc.arg(name), CASE WHEN EXISTS (SELECT 1 FROM statuses o WHERE o.project_id = sqlc.arg(project_id) AND o.position = sqlc.arg(position))
        THEN (SELECT MAX(o.position) + 1 FROM statuses o WHERE o.project_id = sqlc.arg(project_id)) ELSE sqlc.arg(position) END, sqlc.arg(kind), sqlc.arg(icon), sqlc.arg(created_at), sqlc.arg(updated_at));

-- name: GetStatus :one
SELECT * FROM statuses WHERE id = ?;

-- name: ListStatusesByProject :many
SELECT * FROM statuses WHERE project_id = ?
    ORDER BY CASE kind WHEN 'backlog' THEN 0 WHEN 'progress' THEN 1 WHEN 'review' THEN 2 WHEN 'testing' THEN 3 ELSE 4 END, position, id;

-- name: UpdateStatus :execrows
UPDATE statuses SET name = ?, kind = ?, icon = ?, updated_at = ? WHERE id = ?;

-- name: DeleteStatus :execrows
DELETE FROM statuses WHERE id = ?;

-- name: ReorderStatusPosition :execrows
UPDATE statuses SET position = ?, updated_at = ? WHERE id = ? AND project_id = ?;

-- name: LeavesNoBacklog :one
-- Whether taking this column out of the backlog stage leaves its project none; false for a column of another stage.
SELECT CAST(EXISTS (SELECT 1 FROM statuses s WHERE s.id = sqlc.arg(id) AND s.kind = 'backlog'
    AND NOT EXISTS (SELECT 1 FROM statuses o WHERE o.project_id = s.project_id AND o.kind = 'backlog' AND o.id != s.id)) AS INTEGER) AS none_left;

-- name: CountStatusTickets :one
SELECT COUNT(*) FROM tickets WHERE status = ?;
