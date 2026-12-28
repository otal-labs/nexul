-- name: CreateDoc :exec
-- A doc with no folder goes in its project's default folder, as the use-case files it, so no doc sits outside the tree.
INSERT INTO docs (id, project_id, folder_id, title, body, body_md, snippet, version, archived, created_by, created_at, updated_at)
VALUES (sqlc.arg(id), sqlc.arg(project_id),
    COALESCE(NULLIF(sqlc.arg(folder_id), ''), (SELECT f.id FROM doc_folders f WHERE f.project_id = sqlc.arg(project_id) AND f.is_default = 1), ''),
    sqlc.arg(title), sqlc.arg(body), sqlc.arg(body_md), sqlc.arg(snippet), sqlc.arg(version), sqlc.arg(archived), sqlc.arg(created_by),
    sqlc.arg(created_at), sqlc.arg(updated_at));

-- name: GetDoc :one
-- A doc in the trash reads as gone; GetTrashedDoc reads it there.
SELECT * FROM docs WHERE id = ? AND deleted_at IS NULL;

-- name: IsDocLocked :one
-- Asked before every keystroke of live text, so it reads neither copy of the body; a doc in the trash reads as gone, as in GetDoc.
SELECT locked FROM docs WHERE id = ? AND deleted_at IS NULL;

-- name: GetTrashedDoc :one
SELECT * FROM docs WHERE id = ? AND deleted_at IS NOT NULL;

-- name: GetDocOrTrashed :one
SELECT * FROM docs WHERE id = ?;

-- name: ListDocs :many
SELECT * FROM docs WHERE deleted_at IS NULL ORDER BY created_at;

-- name: ListDocsByIDs :many
-- A list shows the stored snippet, so neither copy of the body is read; ListDocsByProject reads the same columns.
SELECT id, project_id, folder_id, title, snippet, version, archived, locked, created_by, created_at, updated_at, deleted_at, deleted_by
FROM docs WHERE id IN (sqlc.slice('ids'));

-- name: ListDocsByProject :many
-- The stored snippet stands in for the body, which on a large project would be megabytes per list.
SELECT id, project_id, folder_id, title, snippet, version, archived, locked, created_by, created_at, updated_at, deleted_at, deleted_by
FROM docs WHERE project_id = ? AND deleted_at IS NULL ORDER BY created_at;

-- name: ListDocIDsInProject :many
SELECT id FROM docs WHERE project_id = sqlc.arg(project_id) AND deleted_at IS NULL AND id IN (SELECT value FROM json_each(sqlc.arg(ids)));

-- name: ListDocScopes :many
SELECT d.id, COALESCE(d.project_id, '') AS project_id, COALESCE(p.workspace_id, '') AS workspace_id, d.folder_id, d.deleted_at IS NOT NULL AS trashed
FROM docs d LEFT JOIN projects p ON p.id = d.project_id
WHERE d.id IN (SELECT value FROM json_each(sqlc.arg(ids)));

-- name: UpdateDoc :one
-- This and the two writes below number past both the doc's counter and its versions, so a counter left behind catches up.
UPDATE docs SET title = ?, body = ?, body_md = ?, snippet = ?, updated_at = ?,
    version = MAX(version, COALESCE((SELECT MAX(v.version) FROM doc_versions v WHERE v.doc_id = docs.id), 0)) + 1
WHERE id = ? AND deleted_at IS NULL
RETURNING version;

-- name: CommitDocBody :one
-- An editing session still open on a doc moved to the trash writes nothing into it; a NULL title keeps the stored one.
UPDATE docs SET title = COALESCE(sqlc.narg(title), title), body = sqlc.arg(body), body_md = sqlc.arg(body_md), snippet = sqlc.arg(snippet),
    version = MAX(version, COALESCE((SELECT MAX(v.version) FROM doc_versions v WHERE v.doc_id = docs.id), 0)) + 1,
    updated_at = sqlc.arg(updated_at)
WHERE id = sqlc.arg(id) AND deleted_at IS NULL
RETURNING title, version;

-- name: SetDocArchived :execrows
UPDATE docs SET archived = ?, updated_at = ? WHERE id = ?;

-- name: SetDocLocked :execrows
UPDATE docs SET locked = ? WHERE id = ?;

-- name: DeleteDoc :execrows
DELETE FROM docs WHERE id = ?;

-- name: TrashDoc :execrows
UPDATE docs SET deleted_at = sqlc.arg(deleted_at), deleted_by = sqlc.arg(deleted_by) WHERE id = sqlc.arg(id) AND deleted_at IS NULL;

-- name: RestoreTrashedDoc :execrows
UPDATE docs SET deleted_at = NULL, deleted_by = '', folder_id = sqlc.arg(folder_id) WHERE id = sqlc.arg(id) AND deleted_at IS NOT NULL;

-- name: ListTrashedDocsBefore :many
SELECT id, title, COALESCE(project_id, '') AS project_id FROM docs WHERE deleted_at < sqlc.arg(before) ORDER BY deleted_at, id LIMIT sqlc.arg(max_rows);

-- name: ClearTicketsSourceDoc :exec
-- A purged doc leaves the tickets filed from it with no source, so the purge never meets their reference.
UPDATE tickets SET revision = revision + 1, doc_id = NULL WHERE doc_id = ?;

-- name: ListDocVersions :many
SELECT doc_id, version, title, body, name, author_id, editor_ids, via, created_at FROM doc_versions WHERE doc_id = ? ORDER BY version DESC;

-- name: ListDocVersionSummaries :many
SELECT version, name, editor_ids, via, words_added, words_removed, restored_from, created_at FROM doc_versions WHERE doc_id = ? ORDER BY version DESC;

-- name: GetDocVersion :one
SELECT doc_id, version, title, body, name, author_id, editor_ids, via, created_at FROM doc_versions WHERE doc_id = ? AND version = ?;

-- name: InsertDocVersion :exec
INSERT INTO doc_versions (doc_id, version, title, body, author_id, editor_ids, via, words_added, words_removed, restored_from, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: InsertNamedDocVersion :exec
INSERT INTO doc_versions (doc_id, version, title, body, name, author_id, editor_ids, via, words_added, words_removed, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListDocVersionNumbers :many
SELECT version FROM doc_versions WHERE doc_id = ? ORDER BY version;

-- name: SetDocVersionSize :exec
UPDATE doc_versions SET words_added = ?, words_removed = ? WHERE doc_id = ? AND version = ?;

-- name: DocMatchesLatestVersion :one
SELECT EXISTS(
    SELECT 1 FROM doc_versions v
    WHERE v.doc_id = sqlc.arg(for_doc) AND v.title = sqlc.arg(want_title) AND v.body = sqlc.arg(want_body)
      AND v.version = (SELECT MAX(l.version) FROM doc_versions l WHERE l.doc_id = sqlc.arg(for_doc))
);

-- name: PruneDocVersions :exec
DELETE FROM doc_versions
WHERE doc_versions.doc_id = sqlc.arg(for_doc) AND doc_versions.name = ''
  AND doc_versions.version != (SELECT d.version FROM docs d WHERE d.id = sqlc.arg(for_doc))
  AND doc_versions.version NOT IN (
    SELECT k.version FROM doc_versions k WHERE k.doc_id = sqlc.arg(for_doc) AND k.name = '' ORDER BY k.version DESC LIMIT sqlc.arg(keep)
  );

-- name: BumpDocVersion :one
UPDATE docs SET version = MAX(version, COALESCE((SELECT MAX(v.version) FROM doc_versions v WHERE v.doc_id = docs.id), 0)) + 1
WHERE id = ? AND deleted_at IS NULL
RETURNING title, body, version;

-- name: ListDocHeadsByIDs :many
-- What a search hit shows of each doc, for many in one read; never the body.
SELECT id, title, CAST(COALESCE(project_id, '') AS TEXT) AS project_id, updated_at
FROM docs WHERE id IN (SELECT value FROM json_each(sqlc.arg(ids)));
