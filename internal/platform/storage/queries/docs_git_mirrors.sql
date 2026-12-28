-- name: GetDocsGitMirror :one
SELECT * FROM docs_git_mirrors WHERE project_id = ?;

-- name: ListEnabledDocsGitMirrors :many
SELECT * FROM docs_git_mirrors WHERE enabled = 1
  AND NOT EXISTS (SELECT 1 FROM projects p JOIN workspaces w ON w.id = p.workspace_id WHERE p.id = docs_git_mirrors.project_id AND w.archived_at IS NOT NULL)
ORDER BY project_id;

-- name: UpsertDocsGitMirror :exec
-- tried_hash is an asked mark, as in RequestDocsGitMirrorPush: the next pass pushes, whatever one under way records.
INSERT INTO docs_git_mirrors (project_id, repository, path, enabled, tried_hash, updated_by, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (project_id) DO UPDATE SET repository = excluded.repository, path = excluded.path, enabled = excluded.enabled,
    tried_hash = excluded.tried_hash, last_error = '', updated_by = excluded.updated_by, updated_at = excluded.updated_at;

-- name: RequestDocsGitMirrorPush :exec
-- asked is no file set's hash and of this request alone, so the next pass pushes and one under way can tell it apart.
UPDATE docs_git_mirrors SET tried_hash = sqlc.arg(asked) WHERE project_id = sqlc.arg(project_id);

-- name: RecordDocsGitMirrorTry :exec
-- began is the hash the pass read: a push asked for since keeps its mark, and is made next.
UPDATE docs_git_mirrors SET tried_hash = CASE WHEN tried_hash = sqlc.arg(began) THEN sqlc.arg(tried_hash) ELSE tried_hash END,
    last_error = sqlc.arg(last_error), pushed_at = sqlc.arg(pushed_at), pushed_docs = sqlc.arg(pushed_docs), pushed_sha = sqlc.arg(pushed_sha)
WHERE project_id = sqlc.arg(project_id);

-- name: DeleteDocsGitMirror :exec
DELETE FROM docs_git_mirrors WHERE project_id = ?;

-- name: ListMirrorDocs :many
-- Live, unarchived docs with their bodies, for the mirror; a project's docs in one read, not one per doc.
SELECT id, folder_id, title, body, version FROM docs
WHERE project_id = ? AND deleted_at IS NULL AND archived = 0 ORDER BY id;
