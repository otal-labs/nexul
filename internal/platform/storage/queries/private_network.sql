-- name: GetPrivateNetworkTargets :one
SELECT enabled FROM private_network_settings WHERE id = 1;

-- name: SetPrivateNetworkTargets :exec
INSERT INTO private_network_settings (id, enabled, updated_by, updated_at) VALUES (1, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET enabled = excluded.enabled, updated_by = excluded.updated_by, updated_at = excluded.updated_at;
