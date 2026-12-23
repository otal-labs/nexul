-- name: ListRunRules :many
SELECT * FROM run_rules WHERE workspace_id = ? ORDER BY created_at, id;

-- name: GetRunRule :one
SELECT * FROM run_rules WHERE id = ?;

-- name: InsertRunRule :exec
INSERT INTO run_rules (id, workspace_id, project_id, kind, pattern, created_by, created_at) VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: DeleteRunRule :execrows
DELETE FROM run_rules WHERE id = ?;

-- name: PutRunHold :exec
INSERT INTO run_holds (computer_id, session_id, held_at) VALUES (?, ?, ?)
ON CONFLICT(computer_id, session_id) DO UPDATE SET held_at = excluded.held_at, ended = 0;

-- name: EndRunHold :exec
UPDATE run_holds SET ended = 1 WHERE computer_id = ? AND session_id = ?;

-- name: DeleteRunHold :exec
DELETE FROM run_holds WHERE computer_id = ? AND session_id = ?;

-- name: CountRunHold :one
SELECT COUNT(*) FROM run_holds WHERE computer_id = ? AND session_id = ? AND ended = 0;

-- name: ListRunHolds :many
SELECT session_id, held_at, ended FROM run_holds WHERE computer_id = ? ORDER BY session_id;
