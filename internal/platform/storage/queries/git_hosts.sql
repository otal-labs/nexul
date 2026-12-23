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

-- name: AddGitHostDelivery :exec
INSERT INTO git_host_deliveries (event_id, host, repo_id, next_attempt_at) VALUES (?, ?, ?, ?) ON CONFLICT (event_id) DO NOTHING;

-- name: GitHostBranchWaits :one
-- Whether a push or a deleted branch of the repository waits. The delivery's kind is in its event alone.
SELECT EXISTS (
    SELECT 1 FROM git_host_deliveries d JOIN outbox o ON o.id = d.event_id
    WHERE d.host = ? AND d.repo_id = ? AND json_extract(CAST(o.payload AS TEXT), '$.event_type') IN ('push', 'delete')
);

-- name: ListGitHostDeliveries :many
-- Each host's next delivery to ask about. A repository's deliveries keep their order, so only its oldest counts.
SELECT d.event_id, d.host, d.repo_id, d.attempts, CAST(MIN(d.next_attempt_at) AS INTEGER) AS next_attempt_at FROM git_host_deliveries d
WHERE NOT EXISTS (SELECT 1 FROM git_host_deliveries e WHERE e.host = d.host AND e.repo_id = d.repo_id AND e.seq < d.seq)
GROUP BY d.host;

-- name: PostponeGitHostDelivery :exec
UPDATE git_host_deliveries SET attempts = ?, next_attempt_at = ? WHERE event_id = ?;

-- name: DeleteGitHostDelivery :exec
DELETE FROM git_host_deliveries WHERE event_id = ?;
