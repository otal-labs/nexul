-- name: PutDeadLetter :exec
INSERT INTO dead_letters (id, topic, payload, error, attempts) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET topic = excluded.topic, payload = excluded.payload, error = excluded.error, attempts = excluded.attempts;

-- name: GetDeadLetter :one
SELECT * FROM dead_letters WHERE id = ?;

-- name: ListDeadLetters :many
SELECT * FROM dead_letters ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?;

-- name: CountDeadLetters :one
SELECT COUNT(*) FROM dead_letters;

-- name: DeleteDeadLetter :execrows
DELETE FROM dead_letters WHERE id = ?;
