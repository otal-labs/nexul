-- name: CreateOutage :exec
-- A service down again within half an hour of coming back goes on with the pages it had sent, so one that keeps crashing
-- pages like one outage (ADR 0390).
INSERT INTO service_outages (id, stack_id, service, container, started_at, exit_code, oom, restart_count, page_count, paged_at, paged_user_id)
SELECT sqlc.arg(id), sqlc.arg(stack_id), sqlc.arg(service), sqlc.arg(container), CAST(sqlc.arg(started_at) AS INTEGER), sqlc.arg(exit_code), sqlc.arg(oom), sqlc.arg(restart_count),
    COALESCE(p.page_count, 0), COALESCE(p.paged_at, 0), COALESCE(p.paged_user_id, '')
FROM (SELECT 1) AS one LEFT JOIN service_outages AS p ON p.id = (SELECT b.id FROM service_outages AS b
    WHERE b.stack_id = sqlc.arg(stack_id) AND b.service = sqlc.arg(service) AND b.ended_at >= CAST(sqlc.arg(started_at) AS INTEGER) - 1800
    ORDER BY b.ended_at DESC LIMIT 1);

-- name: UpdateOutage :exec
UPDATE service_outages SET container = ?, exit_code = ?, oom = ?, restart_count = ? WHERE id = ?;

-- name: CloseOutage :execrows
UPDATE service_outages SET ended_at = ? WHERE id = ? AND ended_at IS NULL;

-- name: GetOpenOutage :one
SELECT * FROM service_outages WHERE stack_id = ? AND service = ? AND ended_at IS NULL;

-- name: ListOpenOutagesByStack :many
SELECT * FROM service_outages WHERE stack_id = ? AND ended_at IS NULL ORDER BY started_at, id;

-- name: LatestOutageEnd :one
SELECT ended_at FROM service_outages WHERE stack_id = ? AND service = ? AND ended_at IS NOT NULL ORDER BY ended_at DESC LIMIT 1;
