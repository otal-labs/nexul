-- name: DeleteConnectCodesByUser :exec
DELETE FROM connect_codes WHERE user_id = ?;

-- name: DeleteConnectCodesOfSession :exec
-- A NULL session is a code from before it was kept.
DELETE FROM connect_codes WHERE user_id = ? AND (session_id = ? OR session_id IS NULL);

-- name: CreateConnectCode :execrows
-- A code made on a session is stored only while that session is, or one asked for during its sign-out would outlive it.
INSERT INTO connect_codes (code_hash, user_id, created_at, expires_at, sso, session_id)
SELECT sqlc.arg(code_hash), sqlc.arg(user_id), sqlc.arg(created_at), sqlc.arg(expires_at), sqlc.arg(sso), sqlc.arg(session_id)
WHERE sqlc.arg(session_id) = '' OR EXISTS (SELECT 1 FROM sessions s WHERE s.id = sqlc.arg(session_id) AND s.user_id = sqlc.arg(user_id));

-- name: GetLiveConnectCode :one
SELECT user_id, sso FROM connect_codes WHERE code_hash = ? AND expires_at > ?;

-- name: DeleteConnectCode :exec
DELETE FROM connect_codes WHERE code_hash = ?;
