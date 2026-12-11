-- name: CreateTicketType :exec
-- A slot another create took first sends this one to the end, so two creates racing on one list never share a position.
INSERT INTO ticket_types (id, project_id, name, position, color, body_template, created_at, updated_at)
VALUES (sqlc.arg(id), sqlc.arg(project_id), sqlc.arg(name), CASE WHEN EXISTS (SELECT 1 FROM ticket_types o WHERE o.project_id = sqlc.arg(project_id) AND o.position = sqlc.arg(position))
        THEN (SELECT MAX(o.position) + 1 FROM ticket_types o WHERE o.project_id = sqlc.arg(project_id)) ELSE sqlc.arg(position) END, sqlc.arg(color), sqlc.arg(body_template), sqlc.arg(created_at), sqlc.arg(updated_at));

-- name: GetTicketType :one
SELECT * FROM ticket_types WHERE id = ?;

-- name: ListTicketTypesByProject :many
SELECT * FROM ticket_types WHERE project_id = ? ORDER BY position, id;

-- name: UpdateTicketTypeMeta :execrows
UPDATE ticket_types SET name = ?, color = ?, body_template = ?, done_checklist = ?, updated_at = ? WHERE id = ?;

-- name: DeleteTicketType :execrows
DELETE FROM ticket_types WHERE id = ?;

-- name: ReorderTicketTypePosition :execrows
UPDATE ticket_types SET position = ?, updated_at = ? WHERE id = ? AND project_id = ?;

-- name: CountTicketTypeTickets :one
SELECT COUNT(*) FROM tickets WHERE type_id = ?;
