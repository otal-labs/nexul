-- name: ListOutboxAfterCursor :many
-- rowid is the order rows committed in. An id is minted before its write waits its turn, and the clock can step back, so neither
-- orders the log. A cursor whose event is gone stands after the last row of its second.
SELECT id, topic, payload, created_at, held_to FROM outbox
WHERE topic IN (SELECT value FROM json_each(sqlc.arg(topics)))
  AND rowid > COALESCE((SELECT c.rowid FROM outbox AS c WHERE c.id = sqlc.arg(cursor_id)), (SELECT MAX(c.rowid) FROM outbox AS c WHERE c.created_at <= sqlc.arg(cursor_created_at)), 0)
ORDER BY rowid LIMIT sqlc.arg('limit');

-- name: ListOutboxHeadsFrom :many
SELECT id, topic, created_at FROM outbox WHERE rowid >= (SELECT c.rowid FROM outbox AS c WHERE c.id = sqlc.arg(id)) ORDER BY rowid LIMIT sqlc.arg('limit');

-- name: LatestOutboxPosition :one
SELECT id, created_at FROM outbox ORDER BY rowid DESC LIMIT 1;

-- name: SettledOutboxPositionAfter :one
-- Stops short of the newest row's second, so an automation with nothing to read moves its cursor at most once a second, also
-- after a clock that ran ahead was set back.
SELECT id, created_at FROM outbox
WHERE created_at <> (SELECT n.created_at FROM outbox AS n ORDER BY n.rowid DESC LIMIT 1)
  AND rowid > COALESCE((SELECT c.rowid FROM outbox AS c WHERE c.id = sqlc.arg(cursor_id)), (SELECT MAX(c.rowid) FROM outbox AS c WHERE c.created_at <= sqlc.arg(cursor_created_at)), 0)
ORDER BY rowid DESC LIMIT 1;

-- name: ListNewestOutbox :many
SELECT id, topic, payload, created_at, held_to FROM outbox
WHERE topic IN (SELECT value FROM json_each(sqlc.arg(topics)))
ORDER BY rowid DESC LIMIT sqlc.arg('limit');

-- name: GetLoggedEvent :one
SELECT id, topic, payload, created_at, held_to FROM outbox WHERE id = ?;
