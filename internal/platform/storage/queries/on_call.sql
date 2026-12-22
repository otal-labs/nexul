-- name: GetOnCallRotation :one
SELECT * FROM on_call_rotations WHERE project_id = ?;

-- name: ListOnCallRotations :many
SELECT r.* FROM on_call_rotations r JOIN projects p ON p.id = r.project_id WHERE p.workspace_id = ? ORDER BY p.name, p.id;

-- name: ListWatchedRotations :many
-- Every live workspace's when workspace_id is empty: a closed account leaves all of its roles at once.
SELECT sqlc.embed(r), p.workspace_id FROM on_call_rotations r JOIN projects p ON p.id = r.project_id
JOIN workspaces w ON w.id = p.workspace_id AND w.archived_at IS NULL
WHERE CAST(sqlc.arg(workspace_id) AS TEXT) = '' OR p.workspace_id = CAST(sqlc.arg(workspace_id) AS TEXT) ORDER BY p.workspace_id, p.id;

-- name: MarkRotationEmpty :execrows
UPDATE on_call_rotations SET empty_told_at = sqlc.arg(at)
WHERE project_id = sqlc.arg(project_id) AND role_id = sqlc.arg(role_id) AND (empty_told_at = 0) <> (sqlc.arg(at) = 0);

-- name: SetOnCallRotation :exec
-- Another role keeps since: the outages open now go on being paged, to whoever has the week in the new one.
INSERT INTO on_call_rotations (project_id, role_id, set_by, since) VALUES (?, ?, ?, ?)
ON CONFLICT (project_id) DO UPDATE SET role_id = excluded.role_id, set_by = excluded.set_by, empty_told_at = 0;

-- name: DeleteOnCallRotation :exec
DELETE FROM on_call_rotations WHERE project_id = ?;

-- name: ListPageableOutages :many
-- The open outages of base stacks whose project has a rotation, with pages left to send. The open index holds one row a
-- service that is down, so this stays small however many outages are over. acked_at is the service's newest
-- acknowledgement, given on this outage or one just before it; stack_paged_at is the stack's newest page for a service that
-- came back since recent and that nobody took up.
SELECT sqlc.embed(o), s.name AS stack_name, r.project_id, r.role_id, p.workspace_id,
    CAST(COALESCE((SELECT MAX(a.acknowledged_at) FROM service_outages a WHERE a.stack_id = o.stack_id AND a.service = o.service
        AND (a.ended_at IS NULL OR a.ended_at >= sqlc.arg(recent))), 0) AS INTEGER) AS acked_at,
    CAST(COALESCE((SELECT MAX(b.paged_at) FROM service_outages b WHERE b.stack_id = o.stack_id AND b.ended_at >= sqlc.arg(recent)
        AND NOT EXISTS (SELECT 1 FROM service_outages k WHERE k.stack_id = b.stack_id AND k.service = b.service AND k.acknowledged_at > 0
            AND k.acknowledged_at >= b.paged_at AND (k.ended_at IS NULL OR k.ended_at >= sqlc.arg(recent)))), 0) AS INTEGER) AS stack_paged_at
FROM service_outages o
JOIN stacks s ON s.id = o.stack_id AND s.derived_from = ''
JOIN on_call_rotations r ON r.project_id = s.project_id
JOIN projects p ON p.id = r.project_id
JOIN workspaces w ON w.id = p.workspace_id AND w.archived_at IS NULL
WHERE o.ended_at IS NULL AND o.started_at >= r.since AND o.page_count < sqlc.arg(max_pages)
ORDER BY o.stack_id, o.started_at, o.id;

-- name: MarkOutagePaged :execrows
-- One over since it was read, or whose service someone took up since recent, is left alone, so its page doesn't go.
UPDATE service_outages SET page_count = page_count + 1, paged_at = sqlc.arg(at), paged_user_id = sqlc.arg(user_id)
WHERE service_outages.id = sqlc.arg(id) AND service_outages.ended_at IS NULL AND NOT EXISTS (SELECT 1 FROM service_outages k
    WHERE k.stack_id = service_outages.stack_id AND k.service = service_outages.service AND k.acknowledged_at > sqlc.arg(recent)
        AND (k.ended_at IS NULL OR k.ended_at >= sqlc.arg(recent)));

-- name: StartOfPagedStretch :one
-- When something that paged on the stack went down and stayed so, one service or another, until the outage that began at
-- started_at. One down again within half an hour goes on with the pages it had sent, so it is the same stretch (ADR 0390).
WITH RECURSIVE stretch(began) AS (
    SELECT CAST(sqlc.arg(started_at) AS INTEGER)
    UNION
    SELECT b.started_at FROM service_outages b JOIN stretch ON b.started_at < stretch.began
    WHERE b.stack_id = sqlc.arg(stack_id) AND b.page_count > 0 AND (b.ended_at IS NULL OR b.ended_at >= stretch.began - 1800)
)
SELECT CAST(MIN(began) AS INTEGER) FROM stretch;
