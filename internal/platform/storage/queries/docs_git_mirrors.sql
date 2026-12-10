-- name: GetDocsGitMirror :one
SELECT * FROM docs_git_mirrors WHERE project_id = ?;

-- name: ListEnabledDocsGitMirrors :many
SELECT * FROM docs_git_mirrors WHERE enabled = 1 ORDER BY project_id;

-- name: UpsertDocsGitMirror :exec
-- A changed setting clears tried_hash, so the next pass pushes.
INSERT INTO docs_git_mirrors (project_id, repository, path, enabled, tried_hash, updated_by, updated_at) VALUES (?, ?, ?, ?, '', ?, ?)
ON CONFLICT (project_id) DO UPDATE SET repository = excluded.repository, path = excluded.path, enabled = excluded.enabled,
    tried_hash = '', last_error = '', updated_by = excluded.updated_by, updated_at = excluded.updated_at;

-- name: RequestDocsGitMirrorPush :exec
UPDATE docs_git_mirrors SET tried_hash = '' WHERE project_id = ?;

-- name: RecordDocsGitMirrorTry :exec
UPDATE docs_git_mirrors SET tried_hash = ?, last_error = ?, pushed_at = ?, pushed_docs = ?, pushed_sha = ? WHERE project_id = ?;

-- name: DeleteDocsGitMirror :exec
DELETE FROM docs_git_mirrors WHERE project_id = ?;

-- name: ListMirrorDocs :many
-- Live, unarchived docs with their bodies, for the mirror; a project's docs in one read, not one per doc.
SELECT id, folder_id, title, body, version FROM docs
WHERE project_id = ? AND deleted_at IS NULL AND archived = 0 ORDER BY id;
