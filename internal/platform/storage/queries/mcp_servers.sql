-- name: CreateMCPServer :exec
INSERT INTO mcp_servers (id, workspace_id, name, url, header, secret, enabled, tools, left_out, last_error, checked_at, added_by, created_at, updated_at, sign_in_secret)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: UpdateMCPServer :execrows
UPDATE mcp_servers SET secret = ?, enabled = ?, tools = ?, left_out = ?, last_error = ?, checked_at = ?, updated_at = ?, sign_in_secret = ?, signed_in_by = ?, signed_in_at = ? WHERE id = ?;

-- name: DeleteMCPServer :execrows
DELETE FROM mcp_servers WHERE id = ?;

-- name: GetMCPServer :one
SELECT * FROM mcp_servers WHERE id = ?;

-- name: ListMCPServers :many
SELECT * FROM mcp_servers WHERE workspace_id = ? ORDER BY name;

-- name: CountMCPServers :one
SELECT COUNT(*) FROM mcp_servers WHERE workspace_id = ?;

-- name: ListMCPServersOfRun :many
-- The switched-on servers the run started with that its play still lists, for a run still going.
SELECT s.* FROM play_trails t
JOIN play_mcp_servers p ON p.play_id = t.play_id
JOIN mcp_servers s ON s.id = p.server_id AND s.workspace_id = t.workspace_id
WHERE t.id = sqlc.arg(trail_id) AND t.state IN ('starting', 'running', 'waiting') AND s.enabled = 1
  AND EXISTS (SELECT 1 FROM json_each(t.mcp_server_ids) j WHERE j.value = s.id)
ORDER BY s.name;

-- name: ListMCPServersByPlay :many
SELECT s.* FROM play_mcp_servers p JOIN mcp_servers s ON s.id = p.server_id WHERE p.play_id = ?;

-- name: ListPlayMCPServers :many
SELECT p.* FROM play_mcp_servers p JOIN plays ON plays.id = p.play_id WHERE plays.workspace_id = ? ORDER BY p.play_id, p.server_name;

-- name: ListMCPServersOfPlay :many
SELECT * FROM play_mcp_servers WHERE play_id = ? ORDER BY server_name;

-- name: ClearPlayMCPServers :exec
DELETE FROM play_mcp_servers WHERE play_id = ?;

-- name: AddPlayMCPServer :exec
INSERT INTO play_mcp_servers (play_id, server_id, server_name) VALUES (?, ?, ?);

-- name: RecordMCPCall :exec
-- Bounded, so a run in a loop cannot fill the table; the audit log keeps every call.
INSERT INTO play_trail_mcp_calls (trail_id, server_name, tool, outcome, duration_ms, called_at)
SELECT sqlc.arg(trail_id), sqlc.arg(server_name), sqlc.arg(tool), sqlc.arg(outcome), sqlc.arg(duration_ms), sqlc.arg(called_at)
WHERE (SELECT COUNT(*) FROM play_trail_mcp_calls c WHERE c.trail_id = sqlc.arg(trail_id)) < CAST(sqlc.arg(most) AS INTEGER);

-- name: ListMCPCalls :many
SELECT * FROM play_trail_mcp_calls WHERE trail_id = ? ORDER BY id LIMIT ?;

-- name: ListMCPServerPeople :many
-- Who signed in to each of the servers, and whether they still may use its workspace; a server whose person is gone from
-- the instance is absent.
SELECT s.id, CAST(COALESCE(NULLIF(u.display_name, ''), NULLIF(u.name, ''), u.login) AS TEXT) AS name,
  CAST(u.account_status = 'active' AND EXISTS (SELECT 1 FROM workspace_members m WHERE m.user_id = u.id AND m.workspace_id = s.workspace_id) AS INTEGER) AS here
FROM mcp_servers s JOIN users u ON u.id = s.signed_in_by
WHERE s.id IN (sqlc.slice('ids'));
