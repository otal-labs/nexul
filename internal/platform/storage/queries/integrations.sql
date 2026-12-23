-- name: CreateIntegrationInstall :exec
INSERT INTO integration_installs (id, name, trust_tier, webhook_url, webhook_secret, scopes, created_by, created_at, revoked_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetIntegrationInstall :one
SELECT sqlc.embed(integration_installs), EXISTS (SELECT 1 FROM users u WHERE u.id = created_by AND u.account_status <> 'active') AS installer_inactive
FROM integration_installs WHERE integration_installs.id = ?;

-- name: ListIntegrationInstalls :many
-- Each with the topics it hears, how many deliveries failed for good and its newest one, in one statement however many there are.
SELECT sqlc.embed(i), EXISTS (SELECT 1 FROM users u WHERE u.id = i.created_by AND u.account_status <> 'active') AS installer_inactive,
    CAST((SELECT json_group_array(topic) FROM (SELECT s.topic FROM integration_subscriptions s WHERE s.install_id = i.id ORDER BY s.topic)) AS TEXT) AS topics,
    (SELECT COUNT(*) FROM integration_deliveries f WHERE f.install_id = i.id AND f.status = 'dead' AND substr(f.last_error, 1, 9) <> 'not sent:') AS failed,
    d.topic AS last_topic, d.status AS last_status, d.created_at AS last_at, d.last_error
FROM integration_installs i
LEFT JOIN integration_deliveries d ON d.id = (SELECT x.id FROM integration_deliveries x WHERE x.install_id = i.id ORDER BY x.created_at DESC, x.id DESC LIMIT 1)
ORDER BY i.created_at;

-- name: ListFailedIntegrationInstalls :many
-- The working integrations with failed deliveries, oldest first by their ids. The page is picked before anything is counted,
-- so a count reads idx_integration_deliveries_failed for a listed one alone.
SELECT i.id, i.name, (SELECT COUNT(*) FROM integration_deliveries f WHERE f.install_id = i.id AND f.status = 'dead' AND substr(f.last_error, 1, 9) <> 'not sent:') AS failed
FROM (
    SELECT w.id, w.name FROM integration_installs w
    WHERE w.revoked_at IS NULL AND NOT EXISTS (SELECT 1 FROM users u WHERE u.id = w.created_by AND u.account_status <> 'active')
      AND EXISTS (SELECT 1 FROM integration_deliveries d WHERE d.install_id = w.id AND d.status = 'dead' AND substr(d.last_error, 1, 9) <> 'not sent:')
    ORDER BY w.id LIMIT sqlc.arg(max_rows)
) i
ORDER BY i.id;

-- name: SetIntegrationInstallScopes :execrows
UPDATE integration_installs SET scopes = ? WHERE id = ? AND revoked_at IS NULL;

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
