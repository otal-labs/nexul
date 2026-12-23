-- name: GetSearchIndexSettings :one
SELECT * FROM search_index_settings WHERE id = 1;

-- name: SetSearchIndexSettings :exec
INSERT INTO search_index_settings (id, url, model, api_key, generation, dims, problem, updated_by, updated_at) VALUES (1, ?, ?, ?, ?, ?, '', ?, ?)
ON CONFLICT (id) DO UPDATE SET url = excluded.url, model = excluded.model, api_key = excluded.api_key, generation = excluded.generation,
    dims = excluded.dims, problem = '', updated_by = excluded.updated_by, updated_at = excluded.updated_at;

-- name: SetSearchIndexProblem :execrows
UPDATE search_index_settings SET problem = sqlc.arg(problem) WHERE id = 1 AND generation = sqlc.arg(generation) AND problem <> sqlc.arg(problem);

-- name: DeleteSearchIndexSettings :exec
DELETE FROM search_index_settings WHERE id = 1;

-- name: DeleteSearchVectors :exec
DELETE FROM search_vectors;

-- name: DeleteSearchIndexQueue :exec
DELETE FROM search_index_queue;

-- name: QueueEveryTicket :exec
INSERT INTO search_index_queue (kind, item_id, due_at) SELECT 'ticket', id, 0 FROM tickets;

-- name: QueueEveryDoc :exec
INSERT INTO search_index_queue (kind, item_id, due_at) SELECT 'doc', id, 0 FROM docs WHERE deleted_at IS NULL AND archived = 0;

-- name: RetryRefusedSearchIndexItems :exec
UPDATE search_index_queue SET refused = '', due_at = 0 WHERE refused <> '';

-- name: CountSearchIndex :one
SELECT (SELECT COUNT(*) FROM search_vectors) AS items, CAST((SELECT COALESCE(SUM(parts), 0) FROM search_vectors) AS INTEGER) AS parts,
    CAST((SELECT COALESCE(SUM(held), 0) FROM search_index_queue WHERE refused = '' AND held > 0) AS INTEGER) AS held,
    (SELECT COUNT(*) FROM search_index_queue WHERE refused = '') AS waiting, (SELECT COUNT(*) FROM search_index_queue WHERE refused <> '') AS refused;

-- name: ListDueSearchIndexItems :many
SELECT kind, item_id, held FROM search_index_queue WHERE refused = '' AND due_at <= sqlc.arg(now) AND held >= sqlc.arg(holding)
ORDER BY due_at, item_id DESC LIMIT sqlc.arg(max);

-- name: NextSearchIndexDue :one
SELECT due_at FROM search_index_queue WHERE refused = '' AND held >= sqlc.arg(holding) ORDER BY due_at LIMIT 1;

-- name: ListTicketTexts :many
SELECT id, title, body FROM tickets WHERE id IN (sqlc.slice('ids'));

-- name: ListDocTexts :many
SELECT id, title, body_md FROM docs WHERE id IN (sqlc.slice('ids'));

-- name: InsertTicketVector :execrows
INSERT INTO search_vectors (kind, item_id, parts, vector)
SELECT 'ticket', t.id, sqlc.arg(parts), sqlc.arg(vector) FROM tickets t WHERE t.id = sqlc.arg(id) AND t.title = sqlc.arg(title) AND t.body = sqlc.arg(body)
ON CONFLICT (kind, item_id) DO UPDATE SET parts = excluded.parts, vector = excluded.vector;

-- name: InsertDocVector :execrows
INSERT INTO search_vectors (kind, item_id, parts, vector)
SELECT 'doc', d.id, sqlc.arg(parts), sqlc.arg(vector) FROM docs d
WHERE d.id = sqlc.arg(id) AND d.title = sqlc.arg(title) AND d.body_md = sqlc.arg(body) AND d.deleted_at IS NULL AND d.archived = 0
ON CONFLICT (kind, item_id) DO UPDATE SET parts = excluded.parts, vector = excluded.vector;

-- name: DeleteSearchIndexItem :exec
DELETE FROM search_index_queue WHERE kind = ? AND item_id = ?;

-- name: DeleteGoneSearchIndexItem :exec
DELETE FROM search_index_queue WHERE kind = sqlc.arg(kind) AND item_id = sqlc.arg(id)
    AND item_id NOT IN (SELECT t.id FROM tickets t WHERE t.id = sqlc.arg(id)) AND item_id NOT IN (SELECT d.id FROM docs d WHERE d.id = sqlc.arg(id));

-- name: RefuseSearchIndexItem :exec
UPDATE search_index_queue SET refused = sqlc.arg(refused), held = 0 WHERE kind = sqlc.arg(kind) AND item_id = sqlc.arg(id) AND (
    (kind = 'ticket' AND EXISTS (SELECT 1 FROM tickets t WHERE t.id = item_id AND t.title = sqlc.arg(title) AND t.body = sqlc.arg(body)))
    OR (kind = 'doc' AND EXISTS (SELECT 1 FROM docs d WHERE d.id = item_id AND d.title = sqlc.arg(title) AND d.body_md = sqlc.arg(body))));
