-- name: GetAutomationHost :one
SELECT * FROM automation_hosts WHERE id = ?;

-- name: GetAutomationHostByName :one
SELECT * FROM automation_hosts WHERE name = ?;

-- name: ListAutomationHosts :many
SELECT * FROM automation_hosts ORDER BY created_at, id;

-- name: ListAutomationHostsOn :many
SELECT h.* FROM automation_hosts h
JOIN machines m ON m.name = h.machine
WHERE m.id IN (SELECT value FROM json_each(sqlc.arg(machine_ids)))
ORDER BY h.created_at, h.id;

-- name: CreateAutomationHost :exec
INSERT INTO automation_hosts (id, name, machine, os, arch, version, last_seen, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: TouchAutomationHost :execrows
UPDATE automation_hosts SET last_seen = ?, version = ? WHERE id = ?;

-- name: SetAutomationHostManagers :execrows
UPDATE automation_hosts SET managers = ? WHERE id = ?;

-- name: DeleteAutomationHost :execrows
DELETE FROM automation_hosts WHERE id = ?;

-- name: PruneAutomationHostEnrollmentCodes :exec
DELETE FROM automation_host_enrollment_codes WHERE expires_at <= ?;

-- name: CreateAutomationHostEnrollmentCode :exec
INSERT INTO automation_host_enrollment_codes (code_hash, name, machine, created_at, expires_at, enrolled_by) VALUES (?, ?, ?, ?, ?, ?);

-- name: GetAutomationHostEnrollmentCode :one
SELECT * FROM automation_host_enrollment_codes WHERE code_hash = ? AND expires_at > ?;

-- name: ConsumeAutomationHostEnrollmentCode :execrows
-- A code enrolls only while the account that made it is active.
DELETE FROM automation_host_enrollment_codes WHERE code_hash = ? AND expires_at > ?
  AND NOT EXISTS (SELECT 1 FROM users u WHERE u.id = enrolled_by AND u.account_status <> 'active');

-- name: CreateAutomationHostCredential :exec
INSERT INTO automation_host_credentials (credential_hash, host_id, host_name, created_at) VALUES (?, ?, ?, ?);

-- name: GetAutomationHostCredential :one
SELECT * FROM automation_host_credentials WHERE credential_hash = ?;

-- name: GetLiveAutomationHostCredential :one
SELECT * FROM automation_host_credentials WHERE host_id = ? AND revoked_at IS NULL LIMIT 1;

-- name: RevokeAutomationHostCredentials :exec
UPDATE automation_host_credentials SET revoked_at = ? WHERE host_id = ? AND revoked_at IS NULL;

-- name: GetAutomationHostWorkspaceIDBySlug :one
SELECT id FROM workspaces WHERE slug = ?;

-- name: GetAutomationHostWorkspaceSlug :one
SELECT slug FROM workspaces WHERE id = ?;
