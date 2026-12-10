-- name: InsertDocShareLink :exec
INSERT INTO doc_share_links (id, doc_id, token_hash, created_by, created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?);

-- name: ListLiveDocShareLinks :many
SELECT id, doc_id, created_by, created_at, expires_at, last_used_on FROM doc_share_links
WHERE doc_id = ? AND expires_at > ? ORDER BY created_at, id LIMIT ?;

-- name: DeleteDocShareLink :execrows
DELETE FROM doc_share_links WHERE id = ? AND doc_id = ?;

-- name: GetSharedDoc :one
-- The doc a live link opens: unexpired, the doc neither archived nor in the trash, its workspace not archived.
SELECT l.id AS link_id, l.last_used_on, d.id, d.title, d.folder_id, d.version, d.updated_at FROM doc_share_links l
JOIN docs d ON d.id = l.doc_id
JOIN projects pr ON pr.id = d.project_id
JOIN workspaces w ON w.id = pr.workspace_id
WHERE l.token_hash = ? AND l.expires_at > ? AND d.archived = 0 AND d.deleted_at IS NULL AND w.archived_at IS NULL;

-- name: TouchDocShareLink :exec
UPDATE doc_share_links SET last_used_on = sqlc.arg(day) WHERE id = sqlc.arg(id) AND last_used_on <> sqlc.arg(day);
