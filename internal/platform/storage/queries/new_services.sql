-- name: CreateNewService :exec
INSERT INTO new_services (id, project_id, user_id, answers, steps, asked_at, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetNewService :one
SELECT * FROM new_services WHERE id = ?;

-- name: DeleteFinishedNewServices :exec
DELETE FROM new_services WHERE project_id = ? AND user_id = ? AND finished = 1;

-- name: ListUnfinishedNewServices :many
SELECT * FROM new_services WHERE project_id = sqlc.arg(project_id) AND user_id = sqlc.arg(user_id) AND finished = 0 ORDER BY id DESC LIMIT sqlc.arg(max);

-- name: SaveNewService :execrows
UPDATE new_services SET steps = sqlc.arg(steps), finished = sqlc.arg(finished), asked_at = sqlc.arg(asked_at), updated_at = sqlc.arg(updated_at) WHERE id = sqlc.arg(id);

-- name: DeleteNewService :execrows
DELETE FROM new_services WHERE id = ?;
