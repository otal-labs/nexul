-- name: CreateTicketView :exec
INSERT INTO ticket_views (id, project_id, owner_id, name, shared, filter, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetTicketView :one
SELECT v.*, COALESCE(u.login, '') AS owner_login FROM ticket_views v LEFT JOIN users u ON u.id = v.owner_id WHERE v.id = ?;

-- name: ListTicketViews :many
SELECT v.*, COALESCE(u.login, '') AS owner_login FROM ticket_views v LEFT JOIN users u ON u.id = v.owner_id
WHERE v.project_id = sqlc.arg(project_id) AND (v.owner_id = sqlc.arg(owner_id) OR v.shared = 1)
ORDER BY v.name COLLATE NOCASE, v.id;

-- name: UpdateTicketView :execrows
UPDATE ticket_views SET name = ?, shared = ?, filter = ?, updated_at = ? WHERE id = ?;

-- name: DeleteTicketView :execrows
DELETE FROM ticket_views WHERE id = ?;
