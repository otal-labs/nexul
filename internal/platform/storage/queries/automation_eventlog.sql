-- name: ListOutboxAfterCursor :many
-- rowid is the order rows committed in. An id is minted before its write waits its turn, and the clock can step back, so neither
-- orders the log. A cursor whose event is gone stands after the last row of its second.
SELECT id, topic, payload, created_at FROM outbox
WHERE topic IN (SELECT value FROM json_each(sqlc.arg(topics)))
  AND rowid > COALESCE((SELECT c.rowid FROM outbox AS c WHERE c.id = sqlc.arg(cursor_id)), (SELECT MAX(c.rowid) FROM outbox AS c WHERE c.created_at <= sqlc.arg(cursor_created_at)), 0)
ORDER BY rowid LIMIT sqlc.arg('limit');

-- name: LatestOutboxPosition :one
SELECT id, created_at FROM outbox ORDER BY rowid DESC LIMIT 1;

-- name: SettledOutboxPositionAfter :one
-- Stops short of the newest second, so an automation with nothing to read moves its cursor at most once a second.
SELECT id, created_at FROM outbox
WHERE created_at < (SELECT MAX(created_at) FROM outbox)
  AND rowid > COALESCE((SELECT c.rowid FROM outbox AS c WHERE c.id = sqlc.arg(cursor_id)), (SELECT MAX(c.rowid) FROM outbox AS c WHERE c.created_at <= sqlc.arg(cursor_created_at)), 0)
ORDER BY rowid DESC LIMIT 1;
