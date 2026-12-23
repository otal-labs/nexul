-- name: CreateSession :exec
INSERT INTO sessions (id, user_id, token_hash, client, platform, label, ip, created_at, last_active_at, expires_at, sso)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetSessionByHash :one
SELECT * FROM sessions WHERE token_hash = ?;

-- name: ListSessionsByUser :many
SELECT * FROM sessions WHERE user_id = ? ORDER BY last_active_at DESC, id;

-- name: DeleteSession :execrows
DELETE FROM sessions WHERE id = ? AND user_id = ?;

-- name: DeleteOtherSessions :exec
DELETE FROM sessions WHERE user_id = ? AND id != ?;

-- name: TouchSession :exec
UPDATE sessions SET last_active_at = ?, ip = ?, expires_at = ? WHERE id = ?;

-- name: DeleteExpiredSessions :exec
DELETE FROM sessions WHERE user_id = ? AND expires_at <= ?;

-- name: SetSessionPushToken :execrows
UPDATE sessions SET push_token = ? WHERE id = ? AND user_id = ?;

-- name: ClearPushTokenElsewhere :exec
UPDATE sessions SET push_token = NULL WHERE push_token = ? AND id <> ?;

-- name: ListPushTargets :many
-- A disabled account keeps its sessions, so its phones are left out here.
SELECT s.id, s.user_id, s.push_token FROM sessions s JOIN users u ON u.id = s.user_id AND u.account_status = 'active'
WHERE s.client = 'phone' AND s.push_token IS NOT NULL AND s.expires_at > sqlc.arg(now) AND s.user_id IN (sqlc.slice('user_ids'));

-- name: ListSessionLastActive :many
SELECT user_id, CAST(MAX(last_active_at) AS INTEGER) AS last_active_at FROM sessions GROUP BY user_id;

-- name: ListSessionsOutsideSSO :many
SELECT * FROM sessions WHERE sso = 0;

-- name: DeleteSessionsByID :exec
DELETE FROM sessions WHERE id IN (sqlc.slice('ids'));

-- name: ListLiveSocketHolders :many
SELECT s.id, s.expires_at FROM sessions s JOIN users u ON u.id = s.user_id AND u.account_status = 'active'
WHERE s.expires_at > sqlc.arg(now) AND s.id IN (SELECT value FROM json_each(sqlc.arg(ids)))
UNION ALL
SELECT p.id, COALESCE(p.expires_at, 0) FROM personal_access_tokens p JOIN users u ON u.id = p.user_id AND u.account_status = 'active'
WHERE p.revoked_at IS NULL AND (p.expires_at IS NULL OR p.expires_at > sqlc.arg(now))
  AND p.oauth_client_id = '' AND p.ask_tools = '[]' AND p.project_ids = '[]' AND p.toolset IN ('', 'full')
  AND p.id IN (SELECT value FROM json_each(sqlc.arg(ids)));
