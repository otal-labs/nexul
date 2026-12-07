-- name: GetLicenseKey :one
SELECT key FROM license_key WHERE id = 1;

-- name: SetLicenseKey :exec
INSERT INTO license_key (id, key, set_by, set_at) VALUES (1, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET key = excluded.key, set_by = excluded.set_by, set_at = excluded.set_at;

-- name: DeleteLicenseKey :exec
DELETE FROM license_key WHERE id = 1;

-- name: GetLicenseAutoRefresh :one
SELECT auto_refresh FROM license_settings WHERE id = 1;

-- name: SetLicenseAutoRefresh :exec
INSERT INTO license_settings (id, auto_refresh, updated_by, updated_at) VALUES (1, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET auto_refresh = excluded.auto_refresh, updated_by = excluded.updated_by, updated_at = excluded.updated_at;
