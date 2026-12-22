-- name: CreateRunner :exec
INSERT INTO runners (id, name, version, last_seen, connected, created_at, machine_id, owner_user_id, computer_id, enrolled_by) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetRunner :one
SELECT * FROM runners WHERE id = ?;

-- name: ListRunners :many
SELECT * FROM runners WHERE owner_user_id = '' ORDER BY created_at;

-- name: ListRunnersOn :many
SELECT * FROM runners WHERE owner_user_id = '' AND machine_id IN (SELECT value FROM json_each(sqlc.arg(machine_ids))) ORDER BY created_at;

-- name: SetRunnerVersion :execrows
UPDATE runners SET version = ? WHERE id = ?;

-- name: SetRunnerManagers :execrows
UPDATE runners SET managers = ? WHERE id = ?;

-- name: UpdateRunnerHeartbeat :execrows
UPDATE runners SET last_seen = ?, connected = ? WHERE id = ?;

-- name: DeleteRunner :execrows
DELETE FROM runners WHERE id = ?;

-- name: GetRunnerByName :one
SELECT * FROM runners WHERE name = ?;

-- name: GetRunnerByComputer :one
SELECT * FROM runners WHERE computer_id = ? AND computer_id != '' LIMIT 1;

-- name: ListRunnersByOwner :many
SELECT * FROM runners WHERE owner_user_id = ? AND owner_user_id != '' ORDER BY created_at;

-- name: PruneRunnerEnrollmentCodes :exec
DELETE FROM runner_enrollment_codes WHERE expires_at <= ?;

-- name: CreateRunnerEnrollmentCode :exec
INSERT INTO runner_enrollment_codes (id, code_hash, name, machine, created_at, expires_at, owner_user_id, computer_id, enrolled_by) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListRunnerEnrollmentCodes :many
-- A person's own computer codes, and every deploy runner's code that has a maker; the server's own code has none.
SELECT * FROM runner_enrollment_codes
WHERE expires_at > sqlc.arg(now) AND (owner_user_id = sqlc.arg(user_id) OR (owner_user_id = '' AND computer_id = '' AND enrolled_by != ''))
ORDER BY created_at, id;

-- name: GetRunnerEnrollmentCodeByID :one
SELECT * FROM runner_enrollment_codes WHERE id = ? AND expires_at > ?;

-- name: DeleteRunnerEnrollmentCodeByID :execrows
DELETE FROM runner_enrollment_codes WHERE id = ?;

-- name: GetRunnerEnrollmentCode :one
SELECT * FROM runner_enrollment_codes WHERE code_hash = ? AND expires_at > ?;

-- name: DeleteRunnerEnrollmentCodesByComputer :exec
DELETE FROM runner_enrollment_codes WHERE computer_id = ? AND computer_id != '';

-- name: DeleteRunnerEnrollmentCodesByOwner :exec
DELETE FROM runner_enrollment_codes WHERE owner_user_id = ? AND owner_user_id != '';

-- name: ConsumeRunnerEnrollmentCode :execrows
-- A code enrolls only while the account that made it is active.
DELETE FROM runner_enrollment_codes WHERE code_hash = ? AND expires_at > ?
  AND NOT EXISTS (SELECT 1 FROM users u WHERE u.id IN (enrolled_by, owner_user_id) AND u.account_status <> 'active');

-- name: CreateRunnerCredential :exec
INSERT INTO runner_credentials (credential_hash, runner_id, runner_name, created_at) VALUES (?, ?, ?, ?);

-- name: GetRunnerCredential :one
SELECT * FROM runner_credentials WHERE credential_hash = ?;

-- name: RevokeRunnerCredentials :exec
UPDATE runner_credentials SET revoked_at = ? WHERE runner_id = ? AND revoked_at IS NULL;

-- name: CreateInstanceUpgrade :exec
INSERT INTO instance_upgrades (id, from_version, to_version, status, error, requested_by, runner_id, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetInstanceUpgrade :one
SELECT * FROM instance_upgrades WHERE id = ?;

-- name: GetLatestInstanceUpgrade :one
SELECT * FROM instance_upgrades ORDER BY created_at DESC LIMIT 1;

-- name: ListUnresolvedInstanceUpgrades :many
SELECT * FROM instance_upgrades WHERE status IN ('pending', 'started') ORDER BY created_at;

-- name: SetInstanceUpgradeStatus :execrows
UPDATE instance_upgrades SET status = ?, error = ?, updated_at = ? WHERE id = ?;

-- name: ListUsersWithConnectedDeployRunner :many
SELECT DISTINCT enrolled_by FROM runners
WHERE connected = 1 AND owner_user_id = '' AND enrolled_by IN (SELECT value FROM json_each(sqlc.arg(user_ids)));
