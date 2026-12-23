-- name: GetStackDatabase :one
SELECT * FROM stack_databases WHERE stack_id = ?;

-- name: UpsertStackDatabase :exec
INSERT INTO stack_databases (stack_id, engine, service, enabled, keep, next_run_at, missed_run_at, failing, retried, tidy, leftovers, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (stack_id) DO UPDATE SET enabled = excluded.enabled, keep = excluded.keep, next_run_at = excluded.next_run_at,
    missed_run_at = excluded.missed_run_at, failing = excluded.failing, retried = excluded.retried, tidy = excluded.tidy,
    leftovers = excluded.leftovers, updated_at = excluded.updated_at;

-- name: DueStackDatabases :many
SELECT * FROM stack_databases WHERE enabled = 1 AND next_run_at <= ? ORDER BY next_run_at, stack_id;

-- name: NextStackDatabaseDue :one
SELECT MIN(next_run_at) FROM stack_databases WHERE enabled = 1 AND next_run_at > ?;

-- name: UntidyStackDatabases :many
SELECT * FROM stack_databases WHERE tidy = 1 ORDER BY stack_id;

-- name: MarkStackDatabaseUntidy :exec
UPDATE stack_databases SET tidy = 1 WHERE stack_id = ?;

-- name: InsertStackDatabaseDump :exec
INSERT INTO stack_database_dumps (id, stack_id, engine, machine, slug, file, origin, status, error, started_by, started_at, ended_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: UpdateStackDatabaseDump :execrows
UPDATE stack_database_dumps SET object = ?, bucket_error = ?, status = ?, error = ?, says = ?, size_bytes = ?, data_bytes = ?, sha256 = ?, tables = ?, ended_at = ?
WHERE id = ?;

-- name: GetStackDatabaseDump :one
SELECT * FROM stack_database_dumps WHERE id = ?;

-- name: ListStackDatabaseDumps :many
SELECT * FROM stack_database_dumps WHERE stack_id = ? ORDER BY rowid DESC LIMIT ?;

-- name: ListRunningStackDatabaseDumps :many
SELECT * FROM stack_database_dumps WHERE status = 'running' ORDER BY id;

-- name: DeleteStackDatabaseDump :exec
DELETE FROM stack_database_dumps WHERE id = ?;

-- name: ExpireOrphanedStackDatabaseDumps :exec
UPDATE stack_database_dumps SET expires_at = sqlc.arg(expires_at)
WHERE expires_at IS NULL AND NOT EXISTS (SELECT 1 FROM stacks WHERE stacks.id = stack_database_dumps.stack_id);

-- name: ListExpiredStackDatabaseDumps :many
SELECT * FROM stack_database_dumps WHERE expires_at IS NOT NULL AND expires_at <= ? ORDER BY expires_at, id LIMIT 100;

-- name: InsertStackDatabaseRestore :exec
INSERT INTO stack_database_restores (id, stack_id, dump_id, dump_at, step, status, started_by, started_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: DropOldStackDatabaseRestores :exec
DELETE FROM stack_database_restores WHERE stack_database_restores.stack_id = sqlc.arg(stack_id) AND id NOT IN (
    SELECT r.id FROM stack_database_restores r WHERE r.stack_id = sqlc.arg(stack_id) ORDER BY r.started_at DESC, r.id DESC LIMIT sqlc.arg(keep)
);

-- name: UpdateStackDatabaseRestore :execrows
UPDATE stack_database_restores SET before_dump_id = ?, step = ?, status = ?, error = ?, says = ?, ended_at = ? WHERE id = ?;

-- name: LastStackDatabaseRestore :one
SELECT * FROM stack_database_restores WHERE stack_id = ? ORDER BY started_at DESC, id DESC LIMIT 1;

-- name: ListRunningStackDatabaseRestores :many
SELECT * FROM stack_database_restores WHERE status = 'running' ORDER BY id;
