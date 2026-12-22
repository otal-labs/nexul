-- name: CreateIntegrationInstall :exec
INSERT INTO integration_installs (id, name, trust_tier, webhook_url, webhook_secret, scopes, created_by, created_at, revoked_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetIntegrationInstall :one
SELECT sqlc.embed(integration_installs), EXISTS (SELECT 1 FROM users u WHERE u.id = created_by AND u.account_status <> 'active') AS installer_inactive
FROM integration_installs WHERE integration_installs.id = ?;

-- name: ListIntegrationInstalls :many
SELECT * FROM integration_installs ORDER BY created_at;

-- name: RevokeIntegrationInstall :execrows
UPDATE integration_installs SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL;

-- name: CreateIntegrationToken :exec
INSERT INTO integration_tokens (id, install_id, token_hash, prefix, created_at)
VALUES (?, ?, ?, ?, ?);

-- name: GetIntegrationTokenByHash :one
-- A token acts as whoever installed it, so it answers only while that account is active.
SELECT * FROM integration_tokens WHERE token_hash = ? AND NOT EXISTS (
  SELECT 1 FROM integration_installs i JOIN users u ON u.id = i.created_by AND u.account_status <> 'active' WHERE i.id = install_id);

-- name: ListIntegrationTokensByInstall :many
SELECT * FROM integration_tokens WHERE install_id = ? ORDER BY created_at DESC;

-- name: RevokeIntegrationTokensByInstall :exec
UPDATE integration_tokens SET revoked_at = ? WHERE install_id = ? AND revoked_at IS NULL;

-- name: TouchIntegrationTokenLastUsed :exec
UPDATE integration_tokens SET last_used_at = ? WHERE id = ? AND revoked_at IS NULL;
