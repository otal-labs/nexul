-- name: EnqueueOutbox :exec
INSERT INTO outbox (id, topic, payload, held_to, narrowed) VALUES (?, ?, ?, ?, ?);

-- name: ListUnpublishedOutbox :many
-- rowid keeps the rows of one second in the order they committed.
SELECT id, topic, payload, created_at, held_to, narrowed FROM outbox
WHERE published = 0 AND topic NOT IN (SELECT value FROM json_each(sqlc.arg(except)))
ORDER BY created_at, rowid LIMIT sqlc.arg('limit');

-- name: MarkOutboxPublished :execrows
UPDATE outbox SET published = 1 WHERE id = ?;

-- name: GetOutboxEvent :one
SELECT topic, payload FROM outbox WHERE id = ?;

-- name: OutboxPublished :one
SELECT published FROM outbox WHERE id = ?;

-- name: RepublishOutbox :execrows
UPDATE outbox SET published = 0 WHERE id = ? AND published = 1;
