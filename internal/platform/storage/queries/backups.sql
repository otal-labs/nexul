-- name: GetBackupSettings :one
SELECT * FROM backup_settings WHERE id = 1;

-- name: SetBackupSettings :exec
INSERT INTO backup_settings (id, instance_id, enabled, endpoint, region, bucket, prefix, access_key_id, secret_access_key, keep, updated_by, updated_at)
VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET instance_id = excluded.instance_id, enabled = excluded.enabled, endpoint = excluded.endpoint, region = excluded.region,
    bucket = excluded.bucket, prefix = excluded.prefix, access_key_id = excluded.access_key_id,
    secret_access_key = excluded.secret_access_key, keep = excluded.keep, updated_by = excluded.updated_by,
    updated_at = excluded.updated_at;

-- name: DeleteBackupSettings :exec
DELETE FROM backup_settings WHERE id = 1;

-- name: InsertBackup :exec
INSERT INTO backups (id, name, status, origin, started_by, size_bytes, sha256, schema_version, app_version, error, started_at, finished_at, verified_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: UpdateBackup :execrows
UPDATE backups SET status = ?, size_bytes = ?, sha256 = ?, schema_version = ?, error = ?, finished_at = ?, verified_at = ?
WHERE id = ?;

-- name: GetBackup :one
SELECT * FROM backups WHERE id = ?;

-- name: ListBackups :many
SELECT * FROM backups ORDER BY started_at DESC, id DESC LIMIT ? OFFSET ?;

-- name: CountBackups :one
SELECT COUNT(*) FROM backups;

-- name: ListAllBackups :many
SELECT * FROM backups ORDER BY started_at DESC, id DESC;

-- name: CountBackupsStartedBetween :one
SELECT COUNT(*) FROM backups WHERE started_at BETWEEN sqlc.arg(since) AND sqlc.arg(until) AND origin != 'found';

-- name: DeleteBackup :exec
DELETE FROM backups WHERE id = ?;

-- name: DeleteAllBackups :exec
DELETE FROM backups;

-- name: SetBackupInstanceID :exec
UPDATE backup_settings SET instance_id = ? WHERE id = 1;

-- name: MarkBackupsFound :exec
UPDATE backups SET origin = 'found';

-- name: GetBackupProposal :one
SELECT * FROM backup_proposal WHERE id = 1;

-- name: SetBackupProposal :exec
INSERT INTO backup_proposal (id, proposal_id, changes, proposed_by, token_id, token_name, proposed_at)
VALUES (1, ?, ?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET proposal_id = excluded.proposal_id, changes = excluded.changes, proposed_by = excluded.proposed_by,
    token_id = excluded.token_id, token_name = excluded.token_name, proposed_at = excluded.proposed_at;

-- name: DeleteBackupProposal :exec
DELETE FROM backup_proposal WHERE id = 1;
