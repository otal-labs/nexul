-- name: CreatePreviewSession :exec
INSERT INTO preview_sessions (token_hash, session_id, user_id, stack_id, host, expires_at) VALUES (?, ?, ?, ?, ?, ?);

-- name: PruneExpiredPreviewSessions :exec
DELETE FROM preview_sessions WHERE expires_at <= ?;

-- name: GetPreviewVisitor :one
-- Someone signed out, or whose account was disabled, is no visitor, whatever cookie they hold.
SELECT p.user_id, p.stack_id FROM preview_sessions p
JOIN sessions s ON s.id = p.session_id AND s.expires_at > sqlc.arg(now)
JOIN users u ON u.id = p.user_id AND u.account_status = 'active'
WHERE p.token_hash = sqlc.arg(token_hash) AND p.host = sqlc.arg(host) AND p.expires_at > sqlc.arg(now);
