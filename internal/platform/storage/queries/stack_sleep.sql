-- name: ListCopiesOnMachine :many
SELECT s.id, s.derived_from, s.branch, s.require_login, z.last_request_at, z.asleep_at, z.waking_at, COALESCE(z.wake_error, '') AS wake_error
FROM stacks s LEFT JOIN stack_sleep z ON z.stack_id = s.id
WHERE s.machine = ? AND s.derived_from <> '' ORDER BY s.id;

-- name: GetStackSleep :one
SELECT * FROM stack_sleep WHERE stack_id = ?;

-- name: ListAsleepStacks :many
SELECT stack_id FROM stack_sleep WHERE asleep_at IS NOT NULL AND stack_id IN (SELECT value FROM json_each(sqlc.arg(stack_ids)));

-- name: NoteStackRequest :exec
INSERT INTO stack_sleep (stack_id, last_request_at) VALUES (sqlc.arg(stack_id), sqlc.arg(at))
ON CONFLICT (stack_id) DO UPDATE SET last_request_at = excluded.last_request_at;

-- name: PutStackToSleep :execrows
UPDATE stack_sleep SET asleep_at = sqlc.arg(at), waking_at = NULL, wake_error = ''
WHERE stack_id = sqlc.arg(stack_id) AND asleep_at IS NULL AND last_request_at <= sqlc.arg(idle_since);

-- name: StartWakingStack :execrows
UPDATE stack_sleep SET waking_at = sqlc.arg(at)
WHERE stack_id = sqlc.arg(stack_id) AND asleep_at IS NOT NULL
  AND (waking_at IS NULL OR waking_at < CASE WHEN wake_error = '' THEN sqlc.arg(stale) ELSE sqlc.arg(retry) END);

-- name: FailStackWake :execrows
UPDATE stack_sleep SET wake_error = sqlc.arg(wake_error)
WHERE stack_id = sqlc.arg(stack_id) AND asleep_at IS NOT NULL AND wake_error = '';

-- name: WakeStackUp :execrows
UPDATE stack_sleep SET asleep_at = NULL, waking_at = NULL, wake_error = '', last_request_at = sqlc.arg(at)
WHERE stack_id = sqlc.arg(stack_id) AND asleep_at IS NOT NULL;

-- name: ForgetAwakeCopies :exec
DELETE FROM stack_sleep WHERE asleep_at IS NULL AND stack_id IN (SELECT id FROM stacks WHERE derived_from = ?);

-- name: RestartStackHeartbeats :exec
UPDATE stack_checks SET next_run_at = sqlc.arg(now) + interval_seconds + grace_seconds
WHERE stack_id = sqlc.arg(stack_id) AND enabled = 1 AND kind = 'heartbeat';

-- name: ListCopySleepsByContainer :many
SELECT c.id AS container_id, s.id, s.derived_from, s.branch, s.require_login, z.last_request_at, z.asleep_at, z.waking_at, COALESCE(z.wake_error, '') AS wake_error
FROM services c JOIN stacks s ON s.id = c.stack_id LEFT JOIN stack_sleep z ON z.stack_id = s.id
WHERE (s.derived_from <> '' OR s.require_login = 1) AND c.id IN (SELECT value FROM json_each(sqlc.arg(container_ids)));

-- name: ListStrayRoutesToClose :many
-- Of the routes on a machine, each an object of id, container and name, those that may lead to a copy that asks for a sign-in though
-- their container's own row does not say so: the name is such a copy's there, whichever row holds the container, or the container
-- is not known, the machine or the name points at such a copy, and no open stack there explains the name.
SELECT CAST(r.value->>'id' AS TEXT) AS id FROM json_each(sqlc.arg(routes)) r
WHERE NOT EXISTS (SELECT 1 FROM services c JOIN stacks s ON s.id = c.stack_id WHERE c.id = r.value->>'container' AND s.require_login = 1)
  AND (EXISTS (SELECT 1 FROM stacks s WHERE s.machine = sqlc.arg(machine) AND s.require_login = 1
      AND (rtrim(r.value->>'name', '.') COLLATE NOCASE IN (s.slug, s.name, s.slug || '-' || s.slug || '-1')
        OR EXISTS (SELECT 1 FROM services c WHERE c.stack_id = s.id AND c.container_name = rtrim(r.value->>'name', '.') COLLATE NOCASE)))
    OR (NOT EXISTS (SELECT 1 FROM services c WHERE c.id = r.value->>'container')
      AND EXISTS (SELECT 1 FROM stacks s WHERE s.require_login = 1 AND (s.machine = sqlc.arg(machine)
        OR s.slug = rtrim(r.value->>'name', '.') COLLATE NOCASE
        OR EXISTS (SELECT 1 FROM services c WHERE c.stack_id = s.id AND c.container_name = rtrim(r.value->>'name', '.') COLLATE NOCASE)))
      AND NOT EXISTS (SELECT 1 FROM stacks o WHERE o.machine = sqlc.arg(machine) AND o.require_login = 0
        AND (rtrim(r.value->>'name', '.') COLLATE NOCASE IN (o.slug, o.name, o.slug || '-' || o.slug || '-1')
          OR EXISTS (SELECT 1 FROM services c WHERE c.stack_id = o.id AND c.container_name = rtrim(r.value->>'name', '.') COLLATE NOCASE)))));

-- name: CountClosedCopiesNamed :one
-- By any machine's: a tunnel's agent can reach further than its own.
SELECT COUNT(*) FROM stacks s WHERE s.require_login = 1
  AND (s.slug = rtrim(CAST(sqlc.arg(name) AS TEXT), '.') COLLATE NOCASE
    OR EXISTS (SELECT 1 FROM services c WHERE c.stack_id = s.id AND c.container_name = rtrim(CAST(sqlc.arg(name) AS TEXT), '.') COLLATE NOCASE));
