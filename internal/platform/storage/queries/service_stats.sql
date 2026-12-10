-- One statement writes every service of a machine's minute, from a JSON array; a row already there keeps each measure's
-- higher value, which folds a 15-minute slot and leaves a redelivered minute as it was.
-- name: UpsertServiceStats :exec
INSERT INTO service_stats (stack_id, grain, minute, service, cpu_millicores, memory_used, memory_limit)
SELECT json_extract(r.value, '$.stack_id'), sqlc.arg(grain), sqlc.arg(minute), json_extract(r.value, '$.service'),
       json_extract(r.value, '$.cpu_millicores'), json_extract(r.value, '$.memory_used'), json_extract(r.value, '$.memory_limit')
FROM json_each(sqlc.arg(rows)) r WHERE true
ON CONFLICT (stack_id, grain, minute, service) DO UPDATE SET
    cpu_millicores = max(service_stats.cpu_millicores, excluded.cpu_millicores),
    memory_used = max(service_stats.memory_used, excluded.memory_used),
    memory_limit = max(service_stats.memory_limit, excluded.memory_limit);

-- INDEXED BY, since nothing runs ANALYZE and the planner must never fall back to scanning every stack's rows.
-- name: PruneServiceStats :exec
DELETE FROM service_stats INDEXED BY sqlite_autoindex_service_stats_1
WHERE stack_id IN (SELECT value FROM json_each(sqlc.arg(stack_ids))) AND grain = sqlc.arg(grain) AND minute < sqlc.arg(before);

-- name: ListServiceStats :many
SELECT minute, service, cpu_millicores, memory_used, memory_limit FROM service_stats
WHERE stack_id = ? AND grain = ? AND minute >= ? ORDER BY minute, service;

-- Every service of every stack on a machine, to match its runner's containers by name.
-- name: ListServicesOnMachine :many
SELECT s.id AS stack_id, COALESCE(s.project_id, '') AS project_id, s.slug, sv.name, sv.container_name FROM stacks s JOIN services sv ON sv.stack_id = s.id
WHERE s.machine = ?;

-- The ceiling a stack's services share: the newest memory total its machine's runner reported.
-- name: LatestMachineMemoryByName :many
SELECT mm.memory_total FROM machines m JOIN machine_metrics mm ON mm.machine_id = m.id
WHERE m.name = ? ORDER BY mm.minute DESC LIMIT 1;
