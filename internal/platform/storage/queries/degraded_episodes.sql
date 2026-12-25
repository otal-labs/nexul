-- name: CreateDegradedEpisode :exec
INSERT INTO degraded_episodes (id, stack_id, service, container, started_at, output) VALUES (?, ?, ?, ?, ?, ?);

-- name: SetDegradedEpisodeOutput :exec
UPDATE degraded_episodes SET output = ? WHERE id = ?;

-- name: CloseDegradedEpisode :execrows
UPDATE degraded_episodes SET ended_at = ?, ended_by = ? WHERE id = ? AND ended_at IS NULL;

-- name: ListOpenDegradedByStack :many
SELECT * FROM degraded_episodes WHERE stack_id = ? AND ended_at IS NULL ORDER BY started_at, id;

-- name: ListOpenDegradedByMachine :many
SELECT e.* FROM degraded_episodes AS e JOIN stacks AS s ON s.id = e.stack_id
WHERE s.machine = ? AND e.ended_at IS NULL ORDER BY e.started_at, e.id;
