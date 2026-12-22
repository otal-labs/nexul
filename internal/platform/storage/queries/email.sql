-- name: GetEmailEnabled :one
SELECT enabled FROM email_settings WHERE id = 1;

-- name: SetEmailEnabled :exec
INSERT INTO email_settings (id, enabled, updated_by, updated_at) VALUES (1, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET enabled = excluded.enabled, updated_by = excluded.updated_by, updated_at = excluded.updated_at;

-- name: GetEmailPreference :one
SELECT * FROM email_preferences WHERE user_id = ?;

-- name: GetEmailPreferenceByToken :one
SELECT * FROM email_preferences WHERE unsubscribe_token = ?;

-- name: UpsertEmailPreference :exec
INSERT INTO email_preferences (user_id, address, level, mailed_through, unsubscribe_token, updated_at) VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (user_id) DO UPDATE SET address = excluded.address, level = excluded.level, mailed_through = excluded.mailed_through,
  unsubscribe_token = excluded.unsubscribe_token, updated_at = excluded.updated_at;

-- name: SetEmailMailedThrough :exec
UPDATE email_preferences SET mailed_through = sqlc.arg(through) WHERE user_id = sqlc.arg(user_id) AND mailed_through < sqlc.arg(through);

-- name: ListMissedMailOptedIn :many
-- Each active person mailing missed items to an address nobody unsubscribed.
SELECT e.* FROM email_preferences e
JOIN users u ON u.id = e.user_id AND u.account_status = 'active'
WHERE e.level <> 'off' AND e.address COLLATE NOCASE NOT IN (SELECT address FROM email_unsubscribed);

-- name: ListMissedMailItems :many
-- The items MissedItems picked, oldest first, with their workspace's slug for the inbox link.
-- acknowledged_at is when a person acknowledged the open episode a stack notice announced (ADR 0259), 0 for none: an
-- outage's by its service, which the notice's title leads with, an error-rate episode by its stack, which holds one.
SELECT n.id, n.kind, n.subject_type, n.subject_id, n.subject_title, n.created_at, CAST(COALESCE(w.slug, '') AS TEXT) AS workspace_slug,
       CAST(COALESCE(w.name, '') AS TEXT) AS workspace_name,
       CAST(COALESCE(CASE n.kind
         WHEN 'service.container_stopped' THEN (SELECT MAX(o.acknowledged_at) FROM service_outages o
           WHERE o.stack_id = n.subject_id AND o.ended_at IS NULL AND o.acknowledged_at > 0 AND o.started_at <= n.created_at
             AND substr(n.subject_title, 1, length(o.service) + 12) = o.service || ' crashed on ')
         WHEN 'stack.on_call_paged' THEN (SELECT MAX(o.acknowledged_at) FROM service_outages o
           WHERE o.stack_id = n.subject_id AND o.ended_at IS NULL AND o.acknowledged_at > 0 AND o.started_at <= n.created_at)
         WHEN 'stack.error_rate_crossed' THEN (SELECT e.acknowledged_at FROM error_rate_episodes e
           WHERE e.stack_id = n.subject_id AND e.ended_at IS NULL AND e.acknowledged_at > 0 AND e.started_at <= n.created_at)
       END, 0) AS INTEGER) AS acknowledged_at
FROM notifications n
LEFT JOIN workspaces w ON w.id = n.workspace_id
WHERE n.id IN (SELECT value FROM json_each(sqlc.arg(ids)))
ORDER BY n.created_at, n.id;

-- name: GetEmailFailure :one
SELECT last_error, last_error_at FROM email_settings WHERE id = 1;

-- name: SetEmailFailure :exec
-- An empty error clears it; the row is made if mail was never switched, with mail still off.
INSERT INTO email_settings (id, enabled, updated_by, updated_at, last_error, last_error_at) VALUES (1, 0, '', sqlc.arg(at), sqlc.arg(last_error), sqlc.arg(at))
ON CONFLICT (id) DO UPDATE SET last_error = excluded.last_error, last_error_at = excluded.last_error_at;

-- name: IsEmailUnsubscribed :one
SELECT COUNT(*) FROM email_unsubscribed WHERE address = ?;

-- name: AddEmailUnsubscribed :exec
INSERT INTO email_unsubscribed (address, at) VALUES (?, ?) ON CONFLICT (address) DO NOTHING;

-- name: GetEmailInbound :one
SELECT inbound_enabled, inbound_address, inbound_secret, replies_enabled FROM email_settings WHERE id = 1;

-- name: SetEmailInbound :exec
INSERT INTO email_settings (id, inbound_enabled, inbound_address, inbound_secret, replies_enabled, updated_by, updated_at) VALUES (1, ?, ?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET inbound_enabled = excluded.inbound_enabled, inbound_address = excluded.inbound_address,
  inbound_secret = excluded.inbound_secret, replies_enabled = excluded.replies_enabled, updated_by = excluded.updated_by, updated_at = excluded.updated_at;

-- name: GetEmailProjectAddress :one
SELECT token FROM email_project_addresses WHERE project_id = ?;

-- name: GetEmailProjectByToken :one
-- An archived workspace's projects take no mail: nobody would see the ticket.
SELECT a.project_id FROM email_project_addresses a
JOIN projects p ON p.id = a.project_id
JOIN workspaces w ON w.id = p.workspace_id AND w.archived_at IS NULL
WHERE a.token = ?;

-- name: SetEmailProjectAddress :exec
INSERT INTO email_project_addresses (project_id, token, created_by, created_at) VALUES (?, ?, ?, ?)
ON CONFLICT (project_id) DO UPDATE SET token = excluded.token, created_by = excluded.created_by, created_at = excluded.created_at;

-- name: DeleteEmailProjectAddress :exec
DELETE FROM email_project_addresses WHERE project_id = ?;

-- name: GetEmailInboundClaim :one
SELECT ticket_id, received_at FROM email_inbound WHERE message_id = ?;

-- name: MailedTicketExists :one
SELECT EXISTS (SELECT 1 FROM tickets WHERE id = ?);

-- name: CountEmailInboundRecent :one
-- A try that filed nothing is a row of its own whose ticket_id is 'tried', which no ticket has; it counts since tries_since.
SELECT CAST(COALESCE(SUM(sender = sqlc.arg(sender)), 0) AS INTEGER) AS from_sender,
       CAST(COALESCE(SUM(project_id = sqlc.arg(project_id)), 0) AS INTEGER) AS to_project,
       COUNT(*) AS total
FROM email_inbound WHERE received_at >= sqlc.arg(since) AND (ticket_id <> 'tried' OR received_at >= sqlc.arg(tries_since));

-- name: InsertEmailInbound :exec
INSERT INTO email_inbound (message_id, project_id, sender, received_at) VALUES (?, ?, ?, ?);

-- name: SetEmailInboundTicket :exec
UPDATE email_inbound SET ticket_id = ? WHERE message_id = ?;

-- name: DeleteEmailInboundClaim :exec
DELETE FROM email_inbound WHERE message_id = ? AND ticket_id = '';

-- name: KeepEmailInboundTry :exec
UPDATE email_inbound SET message_id = sqlc.arg(try_id), ticket_id = 'tried' WHERE message_id = sqlc.arg(message_id) AND ticket_id = '';

-- name: DeleteEmailInboundTries :exec
DELETE FROM email_inbound WHERE ticket_id = 'tried' AND received_at < sqlc.arg(since);

-- name: GetEmailInboundDrops :one
SELECT window_start, dropped FROM email_inbound_drops WHERE project_id = ?;

-- name: SetEmailInboundDrops :exec
INSERT INTO email_inbound_drops (project_id, window_start, dropped) VALUES (?, ?, ?)
ON CONFLICT (project_id) DO UPDATE SET window_start = excluded.window_start, dropped = excluded.dropped;

-- name: DeleteExpiredEmailReplyTokens :exec
DELETE FROM email_reply_tokens WHERE expires_at <= sqlc.arg(now);

-- name: InsertEmailReplyToken :exec
INSERT INTO email_reply_tokens (token_hash, user_id, ticket_id, address, expires_at) VALUES (?, ?, ?, ?, ?);

-- name: GetEmailReplyToken :one
-- A reply address holds while it has not expired, its person is active, and their missed-item mail still goes to the
-- address it was mailed to, which nobody unsubscribed: changing or stopping that mail revokes every address mailed before.
SELECT r.user_id, r.ticket_id, r.address, t.project_id
FROM email_reply_tokens r
JOIN tickets t ON t.id = r.ticket_id
JOIN users u ON u.id = r.user_id
JOIN email_preferences e ON e.user_id = r.user_id
WHERE r.token_hash = sqlc.arg(token_hash) AND r.expires_at > sqlc.arg(now) AND u.account_status = 'active'
  AND e.address = r.address AND e.level <> 'off'
  AND r.address NOT IN (SELECT address FROM email_unsubscribed);

-- name: GetEmailChannelClaim :one
SELECT posted_id, received_at FROM email_channel_inbound WHERE message_id = ? AND bot_id = ?;

-- name: CountEmailChannelRecent :one
-- A try that posted nothing has the posted_id 'tried', as in CountEmailInboundRecent.
SELECT CAST(COALESCE(SUM(sender = sqlc.arg(sender)), 0) AS INTEGER) AS from_sender,
       CAST(COALESCE(SUM(bot_id = sqlc.arg(bot_id)), 0) AS INTEGER) AS to_channel,
       COUNT(*) AS total
FROM email_channel_inbound WHERE received_at >= sqlc.arg(since) AND (posted_id <> 'tried' OR received_at >= sqlc.arg(tries_since));

-- name: InsertEmailChannelInbound :exec
INSERT INTO email_channel_inbound (message_id, bot_id, sender, received_at) VALUES (?, ?, ?, ?);

-- name: SetEmailChannelPosted :exec
UPDATE email_channel_inbound SET posted_id = ? WHERE message_id = ? AND bot_id = ?;

-- name: DeleteEmailChannelClaim :exec
DELETE FROM email_channel_inbound WHERE message_id = ? AND bot_id = ? AND posted_id = '';

-- name: KeepEmailChannelTry :exec
UPDATE email_channel_inbound SET message_id = sqlc.arg(try_id), posted_id = 'tried' WHERE message_id = sqlc.arg(message_id) AND bot_id = sqlc.arg(bot_id) AND posted_id = '';

-- name: DeleteEmailChannelTries :exec
DELETE FROM email_channel_inbound WHERE posted_id = 'tried' AND received_at < sqlc.arg(since);

-- name: GetEmailChannelDrops :one
SELECT mail_drop_window, mail_dropped FROM botwebhooks WHERE id = ?;

-- name: SetEmailChannelDrops :exec
UPDATE botwebhooks SET mail_drop_window = ?, mail_dropped = ? WHERE id = ?;
