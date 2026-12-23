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

-- name: PutSkippedEvent :exec
INSERT INTO dead_letters (id, topic, payload, error, attempts, automation_id, event_id) VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET topic = excluded.topic, payload = excluded.payload, error = excluded.error, attempts = excluded.attempts;

-- name: DeleteDeadLetters :many
DELETE FROM dead_letters WHERE id IN (SELECT value FROM json_each(sqlc.arg(ids))) RETURNING topic;

-- name: DeleteDeadLettersThrough :many
-- Everything listed from the named one down, so one that failed since the caller read the list stays.
DELETE FROM dead_letters WHERE (created_at, id) <= (SELECT n.created_at, n.id FROM dead_letters AS n WHERE n.id = ?) RETURNING topic;
