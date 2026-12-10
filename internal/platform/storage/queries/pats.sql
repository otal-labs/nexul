-- name: CreatePAT :exec
INSERT INTO personal_access_tokens (id, user_id, name, token_hash, prefix, created_at, computer_id, oauth_client_id, refresh_hash, expires_at, toolset)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetPATByHash :one
SELECT * FROM personal_access_tokens WHERE token_hash = ?;

-- name: ListActiveRunPATs :many
-- A run's own token is the only kind with an expiry and no sign-in client (ADR 0210, ADR 0228).
SELECT * FROM personal_access_tokens WHERE revoked_at IS NULL AND expires_at IS NOT NULL AND oauth_client_id = '';

-- name: ListPATsByUser :many
SELECT * FROM personal_access_tokens WHERE user_id = ? ORDER BY created_at DESC;

-- name: RevokePAT :execrows
UPDATE personal_access_tokens SET revoked_at = ? WHERE id = ? AND user_id = ? AND revoked_at IS NULL;

-- name: TouchPATLastUsed :exec
UPDATE personal_access_tokens SET last_used_at = ? WHERE id = ? AND revoked_at IS NULL;

-- name: GetActiveComputerPAT :one
SELECT * FROM personal_access_tokens
WHERE user_id = ? AND computer_id = ? AND computer_id != '' AND revoked_at IS NULL;

-- name: RotatePATByRefresh :one
UPDATE personal_access_tokens
SET token_hash = sqlc.arg(token_hash), refresh_hash = sqlc.arg(refresh_hash), expires_at = sqlc.arg(expires_at), prefix = sqlc.arg(prefix),
    previous_refresh_hash = refresh_hash
WHERE refresh_hash = sqlc.arg(old_refresh_hash) AND oauth_client_id = sqlc.arg(oauth_client_id) AND revoked_at IS NULL
    AND expires_at > sqlc.arg(expires_after)
RETURNING *;

-- name: GetPATByPreviousRefresh :one
SELECT * FROM personal_access_tokens WHERE previous_refresh_hash = ? AND revoked_at IS NULL;
