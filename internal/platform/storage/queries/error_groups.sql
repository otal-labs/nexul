-- name: GetErrorDSN :one
SELECT * FROM error_dsns WHERE id = ?;

-- name: GetStackErrorDSN :one
SELECT * FROM error_dsns WHERE stack_id = ?;

-- name: CreateErrorDSN :one
INSERT INTO error_dsns (stack_id, public_key, created_at) VALUES (?, ?, ?) RETURNING *;

-- name: DeleteErrorDSN :execrows
DELETE FROM error_dsns WHERE stack_id = ?;

-- name: RecordErrorEvent :one
INSERT INTO error_groups (id, stack_id, fingerprint, title, culprit, level, first_seen, last_seen, latest, noted_at, first_deploy_id, first_commit)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (stack_id, fingerprint) DO UPDATE SET
    event_count = event_count + 1, last_seen = excluded.last_seen, level = excluded.level, latest = excluded.latest
RETURNING *;

-- name: RecordErrorRepeat :one
UPDATE error_groups SET event_count = event_count + 1, last_seen = ?, level = ?, latest = ?
WHERE stack_id = ? AND fingerprint = ?
RETURNING *;

-- name: CountLiveErrorGroups :one
SELECT COUNT(*) FROM error_groups WHERE stack_id = ? AND last_seen >= ?;

-- name: DeleteErrorGroupsBefore :execrows
DELETE FROM error_groups WHERE id IN (SELECT g.id FROM error_groups AS g WHERE g.last_seen < sqlc.arg(before) LIMIT sqlc.arg(max_rows));

-- name: ListErrorGroups :many
SELECT * FROM error_groups
WHERE stack_id = sqlc.arg(stack_id) AND last_seen >= sqlc.arg(since) AND (status = 'archived') = CAST(sqlc.arg(archived) AS INTEGER)
ORDER BY last_seen DESC, id
LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: CountErrorGroups :one
SELECT COUNT(*) FROM error_groups
WHERE stack_id = sqlc.arg(stack_id) AND last_seen >= sqlc.arg(since) AND (status = 'archived') = CAST(sqlc.arg(archived) AS INTEGER);

-- name: GetErrorGroup :one
SELECT * FROM error_groups WHERE id = ?;

-- name: SetErrorGroupStatus :execrows
UPDATE error_groups SET status = ?, resolved_at = ? WHERE id = ?;

-- name: RegressErrorGroup :execrows
UPDATE error_groups SET status = 'open', regressed_deploy_id = sqlc.arg(deploy_id), regressed_commit = sqlc.arg(commit_sha)
WHERE id = sqlc.arg(id) AND status = 'resolved' AND regressed_deploy_id != sqlc.arg(deploy_id);

-- name: SetErrorGroupTicket :exec
UPDATE error_groups SET ticket_id = ? WHERE id = ?;

-- name: ClaimErrorGroupNote :execrows
UPDATE error_groups SET noted_at = sqlc.arg(noted_at) WHERE id = sqlc.arg(id) AND noted_at <= sqlc.arg(due);
