-- name: GetPrivateNetworkTargets :one
SELECT enabled, by_upgrade FROM private_network_settings WHERE id = 1;

-- name: SetPrivateNetworkTargets :exec
INSERT INTO private_network_settings (id, enabled, by_upgrade, updated_by, updated_at) VALUES (1, ?, 0, ?, ?)
ON CONFLICT (id) DO UPDATE SET enabled = excluded.enabled, by_upgrade = 0, updated_by = excluded.updated_by, updated_at = excluded.updated_at;
