-- name: ListStackRunbooks :many
SELECT d.id, d.title, d.snippet
FROM stack_runbooks r
JOIN stacks s ON s.id = r.stack_id
JOIN docs d ON d.id = r.doc_id
WHERE r.stack_id = ? AND d.project_id = s.project_id AND d.archived = 0 AND d.deleted_at IS NULL
ORDER BY r.created_at, r.doc_id;

-- name: AddStackRunbook :execrows
INSERT INTO stack_runbooks (stack_id, doc_id, created_at)
SELECT s.id, d.id, sqlc.arg(created_at)
FROM stacks s JOIN docs d ON d.project_id = s.project_id
WHERE s.id = sqlc.arg(stack_id) AND d.id = sqlc.arg(doc_id) AND d.archived = 0 AND d.deleted_at IS NULL
ON CONFLICT(stack_id, doc_id) DO NOTHING;

-- name: RemoveStackRunbook :exec
DELETE FROM stack_runbooks WHERE stack_id = ? AND doc_id = ?;

-- name: ListRunbookStacks :many
SELECT s.id, s.project_id FROM stack_runbooks r JOIN stacks s ON s.id = r.stack_id WHERE r.doc_id = ? AND s.project_id IS NOT NULL;

-- name: ListStackRunbookBodies :many
SELECT id, body FROM docs WHERE id IN (SELECT value FROM json_each(sqlc.arg(doc_ids))) AND deleted_at IS NULL;
