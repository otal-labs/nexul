-- name: GetStackSync :one
SELECT * FROM stack_syncs WHERE project_id = ?;

-- name: PutStackSync :exec
INSERT INTO stack_syncs (project_id, owner, repo, path, enabled, enabled_by, updated_at, asked)
VALUES (?, ?, ?, ?, ?, ?, ?, 1)
ON CONFLICT(project_id) DO UPDATE SET
  owner = excluded.owner, repo = excluded.repo, path = excluded.path, enabled = excluded.enabled, enabled_by = excluded.enabled_by,
  updated_at = excluded.updated_at, asked = asked + 1, commit_sha = '', compared_at = NULL, differences = 0, last_error = '';

-- name: DeleteStackSync :exec
DELETE FROM stack_syncs WHERE project_id = ?;

-- name: AskStackSync :exec
UPDATE stack_syncs SET asked = asked + 1, commit_sha = sqlc.arg(commit_sha) WHERE lower(owner) = lower(sqlc.arg(owner)) AND lower(repo) = lower(sqlc.arg(repo)) AND enabled = 1;

-- name: ListWaitingStackSyncs :many
SELECT * FROM stack_syncs WHERE enabled = 1 AND asked <> compared ORDER BY project_id;

-- name: RecordStackSync :execrows
UPDATE stack_syncs SET compared = sqlc.arg(asked), compared_at = sqlc.arg(at), differences = sqlc.arg(differences), last_error = sqlc.arg(last_error)
WHERE project_id = sqlc.arg(project_id) AND updated_at = sqlc.arg(updated_at) AND enabled_by = sqlc.arg(enabled_by);

-- name: StopStackSync :execrows
UPDATE stack_syncs SET enabled = 0, last_error = sqlc.arg(last_error), compared = asked, differences = 0
WHERE project_id = sqlc.arg(project_id) AND updated_at = sqlc.arg(updated_at) AND enabled_by = sqlc.arg(enabled_by);
