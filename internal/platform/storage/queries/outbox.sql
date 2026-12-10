-- name: EnqueueOutbox :exec
INSERT INTO outbox (id, topic, payload, held_to, narrowed) VALUES (?, ?, ?, ?, ?);

-- name: ListUnpublishedOutbox :many
SELECT id, topic, payload, created_at, held_to, narrowed FROM outbox WHERE published = 0 ORDER BY created_at LIMIT ?;

-- name: MarkOutboxPublished :execrows
UPDATE outbox SET published = 1 WHERE id = ?;

-- name: OutboxPublished :one
SELECT published FROM outbox WHERE id = ?;

-- name: RepublishOutbox :execrows
UPDATE outbox SET published = 0 WHERE id = ? AND published = 1;
