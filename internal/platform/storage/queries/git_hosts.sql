-- name: CreateGitHost :exec
INSERT INTO git_hosts (id, workspace_id, key, kind, address, version, account, token, clone_token, ca_cert, connected_by, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: UpdateGitHost :execrows
UPDATE git_hosts SET kind = ?, version = ?, account = ?, token = ?, clone_token = ?, ca_cert = ?, connected_by = ?, updated_at = ? WHERE id = ?;

-- name: DeleteGitHost :execrows
DELETE FROM git_hosts WHERE id = ?;

-- name: GetGitHost :one
SELECT * FROM git_hosts WHERE id = ?;

-- name: GetGitHostByKey :one
SELECT * FROM git_hosts WHERE workspace_id = ? AND key = ?;

-- name: ListGitHosts :many
SELECT * FROM git_hosts WHERE workspace_id = ? ORDER BY created_at, id;

-- name: CountGitHostRepos :many
-- How many repositories the workspace's projects attach from each connected host.
SELECT r.git_host, COUNT(*) AS repositories FROM project_repos r JOIN projects p ON p.id = r.project_id
WHERE p.workspace_id = ? AND r.git_host != '' GROUP BY r.git_host;
