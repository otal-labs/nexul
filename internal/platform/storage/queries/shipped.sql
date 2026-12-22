-- name: ListShippedTickets :many
-- The tickets of the projects that shipped in [since, until), newest first: finished by a merged pull request, or whose
-- last move, into the done column they sit in now, falls in the window. Done tickets come through
-- idx_tickets_status_category_position and their moves through idx_ticket_changes_ticket, so open tickets are never read.
-- total counts them all, past the limit too, so nobody finds them a second time to count them.
WITH shipped AS (
    SELECT t.id AS ticket_id, t.finished_at AS at FROM tickets t
    WHERE t.project_id IN (SELECT value FROM json_each(sqlc.arg(project_ids)))
      AND t.finished_at >= sqlc.arg(since) AND t.finished_at < sqlc.arg(until)
    UNION ALL
    SELECT c.ticket_id, c.created_at FROM statuses s
    JOIN tickets t ON t.status = s.id
    JOIN ticket_changes c ON c.ticket_id = t.id AND c.field = 'status' AND c.created_at >= sqlc.arg(since) AND c.created_at < sqlc.arg(until)
      AND c.created_at = (SELECT MAX(l.created_at) FROM ticket_changes l WHERE l.ticket_id = t.id AND l.field = 'status')
    WHERE s.kind = 'done' AND s.project_id IN (SELECT value FROM json_each(sqlc.arg(project_ids)))
)
SELECT t.id, CAST(COALESCE(t.project_id, '') AS TEXT) AS project_id, t.number, t.title, CAST(MAX(x.at) AS INTEGER) AS shipped_at, COUNT(*) OVER () AS total
FROM shipped x JOIN tickets t ON t.id = x.ticket_id
-- A merged duplicate closed with no status change of its own, so its last move would read as shipping it (ADR 0265).
WHERE t.id NOT IN (SELECT ticket_id FROM ticket_merges WHERE state = 'merged')
GROUP BY t.id
ORDER BY shipped_at DESC, t.id DESC
LIMIT sqlc.arg(page_limit);

-- name: CountShippedTickets :many
-- ListShippedTickets's tickets counted per project.
WITH shipped AS (
    SELECT t.id AS ticket_id FROM tickets t
    WHERE t.project_id IN (SELECT value FROM json_each(sqlc.arg(project_ids)))
      AND t.finished_at >= sqlc.arg(since) AND t.finished_at < sqlc.arg(until)
    UNION
    SELECT c.ticket_id FROM statuses s
    JOIN tickets t ON t.status = s.id
    JOIN ticket_changes c ON c.ticket_id = t.id AND c.field = 'status' AND c.created_at >= sqlc.arg(since) AND c.created_at < sqlc.arg(until)
      AND c.created_at = (SELECT MAX(l.created_at) FROM ticket_changes l WHERE l.ticket_id = t.id AND l.field = 'status')
    WHERE s.kind = 'done' AND s.project_id IN (SELECT value FROM json_each(sqlc.arg(project_ids)))
)
SELECT CAST(COALESCE(t.project_id, '') AS TEXT) AS project_id, COUNT(*) AS shipped
FROM shipped x JOIN tickets t ON t.id = x.ticket_id
WHERE t.id NOT IN (SELECT ticket_id FROM ticket_merges WHERE state = 'merged')
GROUP BY t.project_id;

-- name: GetShippedDigest :one
SELECT sent_through FROM shipped_digests WHERE user_id = ?;

-- name: AddShippedDigest :exec
-- Turning it on again keeps the week already filed, so it files nothing twice.
INSERT INTO shipped_digests (user_id, sent_through) VALUES (?, 0) ON CONFLICT (user_id) DO NOTHING;

-- name: DeleteShippedDigest :exec
DELETE FROM shipped_digests WHERE user_id = ?;

-- name: ListShippedDigestReaders :many
-- Everyone who turned the digest on and can still sign in, with the timezone their week ends in.
SELECT d.user_id, u.timezone, d.sent_through FROM shipped_digests d
JOIN users u ON u.id = d.user_id AND u.account_status = 'active'
ORDER BY d.user_id;

-- name: SetShippedDigestSentThrough :exec
UPDATE shipped_digests SET sent_through = sqlc.arg(through) WHERE user_id = sqlc.arg(user_id) AND sent_through < sqlc.arg(through);
