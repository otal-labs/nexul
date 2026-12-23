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

-- name: ListOnCallHandovers :many
-- The weeks not over yet of these projects, each person by their login too, empty for an account that is closed.
SELECT sqlc.embed(h), CAST(COALESCE(holder.login, '') AS TEXT) AS holder, CAST(COALESCE(giver.login, '') AS TEXT) AS giver,
    CAST(COALESCE(asker.login, '') AS TEXT) AS asker, CAST(COALESCE(asked.login, '') AS TEXT) AS asked
FROM on_call_handovers h
LEFT JOIN users holder ON holder.id = h.holder_id AND holder.account_status = 'active'
LEFT JOIN users giver ON giver.id = h.for_id AND giver.account_status = 'active'
LEFT JOIN users asker ON asker.id = h.offered_by AND asker.account_status = 'active'
LEFT JOIN users asked ON asked.id = h.offered_to AND asked.account_status = 'active'
WHERE h.project_id IN (SELECT value FROM json_each(sqlc.arg(project_ids))) AND h.week >= sqlc.arg(from_week)
ORDER BY h.project_id, h.week;

-- name: OfferOnCallWeek :execrows
-- Nothing when the week is offered already, passed to someone else since it was read, or the rotation is another role's.
INSERT INTO on_call_handovers (project_id, week, offered_by, offered_to, offer_ends_at)
SELECT r.project_id, sqlc.arg(week), sqlc.arg(offered_by), sqlc.arg(offered_to), sqlc.arg(offer_ends_at) FROM on_call_rotations r
WHERE r.project_id = sqlc.arg(project_id) AND r.role_id = sqlc.arg(role_id) AND NOT EXISTS (SELECT 1 FROM on_call_handovers h
    WHERE h.project_id = sqlc.arg(project_id) AND h.week = sqlc.arg(week) AND (h.offered_to <> '' OR h.holder_id <> sqlc.arg(holder_id)))
ON CONFLICT (project_id, week) DO UPDATE SET offered_by = excluded.offered_by, offered_to = excluded.offered_to, offer_ends_at = excluded.offer_ends_at;

-- name: TakeOnCallWeek :execrows
-- A week handed back to who first gave it away is theirs again, for nobody.
UPDATE on_call_handovers SET holder_id = offered_to, offered_by = '', offered_to = '', offer_ends_at = 0,
    for_id = CASE WHEN for_id = offered_to THEN '' WHEN for_id = '' THEN offered_by ELSE for_id END
WHERE project_id = sqlc.arg(project_id) AND week = sqlc.arg(week) AND offered_by = sqlc.arg(offered_by) AND offered_to = sqlc.arg(offered_to)
    AND offer_ends_at > sqlc.arg(at);

-- name: ClearOnCallOffer :execrows
UPDATE on_call_handovers SET offered_by = '', offered_to = '', offer_ends_at = 0
WHERE project_id = sqlc.arg(project_id) AND week = sqlc.arg(week) AND offered_by = sqlc.arg(offered_by) AND offered_to = sqlc.arg(offered_to);

-- name: ClearOnCallHolder :execrows
UPDATE on_call_handovers SET holder_id = '', for_id = ''
WHERE project_id = sqlc.arg(project_id) AND week = sqlc.arg(week) AND holder_id = sqlc.arg(holder_id);

-- name: ListEndedOnCallOffers :many
SELECT h.* FROM on_call_handovers h WHERE h.offered_to <> '' AND h.offer_ends_at <= sqlc.arg(at) ORDER BY h.offer_ends_at, h.project_id;

-- name: NextOnCallOfferEnd :one
SELECT MIN(offer_ends_at) FROM on_call_handovers WHERE offered_to <> '';

-- name: CountSpentOnCallHandovers :one
SELECT COUNT(*) FROM on_call_handovers WHERE offered_to = '' AND (holder_id = '' OR week < sqlc.arg(this_week));

-- name: DeleteSpentOnCallHandovers :exec
-- A week over, or one nobody was asked about and nobody took, says nothing any more.
DELETE FROM on_call_handovers WHERE offered_to = '' AND (holder_id = '' OR week < sqlc.arg(this_week));

-- name: DeleteOnCallHandovers :exec
DELETE FROM on_call_handovers WHERE project_id = ?;
