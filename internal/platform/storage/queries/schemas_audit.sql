-- name: PublishSchema :exec
INSERT OR IGNORE INTO event_schemas (topic, version, schema, created_at) VALUES (?, ?, ?, ?);

-- name: ListSchemaCatalog :many
SELECT * FROM event_schemas ORDER BY topic, version DESC;

-- name: AppendAudit :exec
INSERT INTO audit_log (id, actor_type, actor_id, token_id, action, created_at, computer_id, computer_owner_id, job_id, via, via_computer_id, via_trail_id,
    chain_seq, chain_hash, chain_version)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: AuditChainHead :many
-- The chain's last row, or the purge's checkpoint once every chained row is gone (ADR 0273).
SELECT seq, hash FROM (
    SELECT chain_seq AS seq, chain_hash AS hash FROM audit_log WHERE chain_seq IS NOT NULL ORDER BY chain_seq DESC LIMIT 1
) UNION ALL SELECT seq, hash FROM audit_chain_checkpoint
ORDER BY seq DESC LIMIT 1;

-- name: AuditChainPage :many
SELECT * FROM audit_log WHERE chain_seq >= sqlc.arg(from_seq) ORDER BY chain_seq LIMIT sqlc.arg(max_rows);

-- name: AuditChainCheckpoint :many
SELECT seq, hash, created_at FROM audit_chain_checkpoint WHERE id = 1;

-- name: CountUnchainedAudit :one
SELECT COUNT(*) FROM audit_log WHERE chain_seq IS NULL AND computer_id = '';

-- name: AuditChainPrefix :many
SELECT chain_seq, chain_hash, created_at FROM audit_log WHERE chain_seq IS NOT NULL ORDER BY chain_seq LIMIT ?;

-- name: DeleteAuditChainThrough :execrows
DELETE FROM audit_log WHERE chain_seq IS NOT NULL AND chain_seq <= ?;

-- name: SaveAuditChainCheckpoint :exec
INSERT INTO audit_chain_checkpoint (id, seq, hash, created_at) VALUES (1, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET seq = excluded.seq, hash = excluded.hash, created_at = excluded.created_at;

-- name: ListAudit :many
-- An action on a person's computer is computer activity, never in the audit log itself.
SELECT * FROM audit_log WHERE computer_id = '' ORDER BY created_at DESC, id DESC LIMIT ?;

-- name: ListComputerActivity :many
-- Actions on people's computers, newest first, each with the computer and its owner as they are named now and, for a
-- command, the command line, how it ended and its output while it is kept.
SELECT sqlc.embed(a),
    COALESCE(c.name, '') AS computer_name,
    COALESCE(NULLIF(o.name, ''), o.login, '') AS owner_name,
    COALESCE(j.command, '') AS command,
    COALESCE(j.status, '') AS job_status,
    j.exit_code AS exit_code,
    COALESCE(j.output, '') AS output
FROM audit_log a
LEFT JOIN pairing_computers c ON c.id = a.computer_id
LEFT JOIN users o ON o.id = a.computer_owner_id
LEFT JOIN runner_shell_jobs j ON j.id = a.job_id
WHERE a.computer_id != ''
ORDER BY a.created_at DESC, a.id DESC LIMIT ?;

-- name: DeleteAuditBefore :execrows
-- Rows outside the chain only; the chain is deleted from its start so it still verifies (ADR 0273).
DELETE FROM audit_log WHERE id IN (SELECT a.id FROM audit_log AS a WHERE a.chain_seq IS NULL AND a.created_at < sqlc.arg(before) LIMIT sqlc.arg(max_rows));
