-- name: CalendarFeedGet :one
SELECT created_at FROM calendar_feeds WHERE user_id = ?;

-- name: CalendarFeedUpsert :exec
-- Making a feed again replaces its secret, so the old address stops answering at once.
INSERT INTO calendar_feeds (user_id, secret_hash, created_at) VALUES (?, ?, ?)
ON CONFLICT (user_id) DO UPDATE SET secret_hash = excluded.secret_hash, created_at = excluded.created_at;

-- name: CalendarFeedDelete :exec
DELETE FROM calendar_feeds WHERE user_id = ?;

-- name: CalendarFeedOwner :one
-- The person a feed secret belongs to, while they can still sign in.
SELECT f.user_id FROM calendar_feeds f
JOIN users u ON u.id = f.user_id AND u.account_status = 'active'
WHERE f.secret_hash = ?;

-- name: MeetingListFeed :many
-- The meetings of a person's workspaces they organise or have not declined that may fall in the range, cancelled ones
-- left out, at most page_limit of them.
SELECT * FROM meetings
WHERE cancelled_at IS NULL
  AND workspace_id IN (SELECT value FROM json_each(sqlc.arg(workspace_ids)))
  AND (organiser_id = sqlc.arg(user_id)
    OR id IN (SELECT meeting_id FROM meeting_invitees WHERE user_id = sqlc.arg(user_id) AND reply != 'declined'))
  AND starts_at < sqlc.arg(to_at)
  AND (ends_at > sqlc.arg(from_at)
    OR (repeats != 'none' AND (repeat_until IS NULL OR repeat_until + (ends_at - starts_at) > sqlc.arg(from_at))))
ORDER BY starts_at, id
LIMIT sqlc.arg(page_limit);

-- name: MeetingFeedTickets :many
-- The tickets a person develops, due in the range, in the projects they may read tickets in, leaving out those in a
-- done column; idx_tickets_due_on serves the range.
SELECT t.id, w.slug, p.prefix, t.number, t.title, t.due_on
FROM tickets t
JOIN projects p ON p.id = t.project_id
JOIN workspaces w ON w.id = p.workspace_id
LEFT JOIN statuses s ON s.id = t.status
WHERE t.due_on != '' AND t.due_on >= sqlc.arg(from_date) AND t.due_on <= sqlc.arg(to_date)
  AND t.developer = sqlc.arg(user_id) AND COALESCE(s.kind, '') != 'done'
  AND t.project_id IN (SELECT value FROM json_each(sqlc.arg(project_ids)))
ORDER BY t.due_on, t.id
LIMIT sqlc.arg(page_limit);
