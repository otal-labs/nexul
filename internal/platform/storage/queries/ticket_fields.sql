-- name: CountTicketFields :one
SELECT COUNT(*) FROM ticket_fields WHERE project_id = ?;

-- name: CreateTicketField :exec
INSERT INTO ticket_fields (id, project_id, name, kind, options, removed, created_at) VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: GetTicketField :one
SELECT * FROM ticket_fields WHERE id = ?;

-- name: ListTicketFields :many
-- A project holds at most MaxFields of them, removed ones included.
SELECT * FROM ticket_fields WHERE project_id = ? ORDER BY created_at, id;

-- name: UpdateTicketField :execrows
UPDATE ticket_fields SET name = ?, options = ?, removed = ? WHERE id = ?;

-- name: ListTicketFieldValues :many
-- Only the fields of the project the ticket is in now, so values set in another project stay hidden until it goes back.
SELECT f.id, f.name, f.kind, v.value FROM ticket_field_values v
JOIN ticket_fields f ON f.id = v.field_id
JOIN tickets t ON t.id = v.ticket_id AND t.project_id = f.project_id
WHERE v.ticket_id = ? AND f.removed = 0
ORDER BY f.created_at, f.id;

-- name: SetTicketFieldValue :execrows
-- Writes nothing when the field was removed, or the ticket left its project, since the caller read them.
INSERT INTO ticket_field_values (ticket_id, field_id, value)
SELECT t.id, f.id, sqlc.arg(value) FROM tickets t JOIN ticket_fields f ON f.project_id = t.project_id
WHERE t.id = sqlc.arg(ticket_id) AND f.id = sqlc.arg(field_id) AND f.removed = 0
ON CONFLICT (ticket_id, field_id) DO UPDATE SET value = excluded.value;

-- name: DeleteTicketFieldValue :execrows
DELETE FROM ticket_field_values WHERE ticket_id = ? AND field_id = ?;
