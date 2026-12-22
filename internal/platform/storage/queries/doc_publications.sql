-- name: UpsertDocPublication :exec
INSERT INTO doc_publications (folder_id, site, indexable, published_by, published_at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (folder_id) DO UPDATE SET indexable = excluded.indexable;

-- name: DeleteDocPublication :execrows
DELETE FROM doc_publications WHERE folder_id = ?;

-- name: GetDocPublicationBySite :one
SELECT p.*, f.name AS folder_name FROM doc_publications p
JOIN doc_folders f ON f.id = p.folder_id
JOIN projects pr ON pr.id = f.project_id
JOIN workspaces w ON w.id = pr.workspace_id
WHERE p.site = ? AND w.archived_at IS NULL;

-- name: ListDocPublicationsByProject :many
SELECT p.* FROM doc_publications p JOIN doc_folders f ON f.id = p.folder_id WHERE f.project_id = ?;

-- name: ListPublishedDocs :many
SELECT id, title, version, updated_at FROM docs WHERE folder_id = ? AND archived = 0 AND deleted_at IS NULL
ORDER BY title COLLATE NOCASE, id LIMIT ?;

-- name: ListPublishedBodies :many
SELECT id, body FROM docs
WHERE folder_id = sqlc.arg(folder_id) AND archived = 0 AND deleted_at IS NULL AND id IN (sqlc.slice('ids'));

-- name: DocIsPublic :one
SELECT CAST(EXISTS (SELECT 1 FROM docs d JOIN doc_publications p ON p.folder_id = d.folder_id WHERE d.id = sqlc.arg(doc_id))
    OR EXISTS (SELECT 1 FROM doc_share_links l WHERE l.doc_id = sqlc.arg(doc_id) AND l.expires_at > sqlc.arg(now)) AS INTEGER);
