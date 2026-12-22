-- name: BookingPageGet :one
SELECT * FROM booking_pages WHERE user_id = ?;

-- name: BookingPageBySlug :one
-- The page is open only while its member's account is active and its workspace, which the meeting goes to, is not archived.
SELECT * FROM booking_pages WHERE booking_pages.slug = ?
  AND EXISTS (SELECT 1 FROM users u WHERE u.id = user_id AND u.account_status = 'active')
  AND EXISTS (SELECT 1 FROM workspaces w WHERE w.id = booking_pages.workspace_id AND w.archived_at IS NULL);

-- name: BookingPageUpsert :exec
INSERT INTO booking_pages (
    user_id, workspace_id, slug, enabled, timezone, hours, duration_minutes, buffer_minutes, notice_minutes, link, email,
    created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(user_id) DO UPDATE SET
    workspace_id = excluded.workspace_id, slug = excluded.slug, enabled = excluded.enabled, timezone = excluded.timezone,
    hours = excluded.hours, duration_minutes = excluded.duration_minutes, buffer_minutes = excluded.buffer_minutes,
    notice_minutes = excluded.notice_minutes, link = excluded.link, email = excluded.email, updated_at = excluded.updated_at;

-- name: MeetingListBusy :many
-- Only in the workspaces a person is in and that aren't archived: elsewhere they can't open a meeting to decline it.
SELECT * FROM meetings
WHERE cancelled_at IS NULL
  AND EXISTS (SELECT 1 FROM workspace_members wm JOIN workspaces w ON w.id = wm.workspace_id AND w.archived_at IS NULL
    WHERE wm.workspace_id = meetings.workspace_id AND wm.user_id = sqlc.arg(user_id))
  AND (organiser_id = sqlc.arg(user_id)
    OR id IN (SELECT meeting_id FROM meeting_invitees WHERE user_id = sqlc.arg(user_id) AND reply != 'declined'))
  AND starts_at < sqlc.arg(to_at)
  AND (ends_at > sqlc.arg(from_at)
    OR (repeats != 'none' AND (repeat_until IS NULL OR repeat_until + (ends_at - starts_at) > sqlc.arg(from_at))))
ORDER BY starts_at, id;

-- name: BookingGet :one
SELECT * FROM bookings WHERE id = ?;

-- name: BookingOfMeeting :one
SELECT * FROM bookings WHERE meeting_id = ?;

-- name: BookingInsert :exec
INSERT INTO bookings (id, meeting_id, user_id, name, company, email, note, timezone, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: BookingCountSince :one
SELECT COUNT(*) FROM bookings WHERE user_id = ? AND created_at >= ?;
