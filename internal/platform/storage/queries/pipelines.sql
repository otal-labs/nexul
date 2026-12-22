-- name: ListPipelines :many
SELECT * FROM pipelines WHERE workspace_id = ? ORDER BY name, id;

-- name: GetPipeline :one
SELECT * FROM pipelines WHERE id = ?;

-- name: UpsertPipeline :one
INSERT INTO pipelines (id, workspace_id, name, steps, updated_by, updated_at) VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET name = excluded.name, steps = excluded.steps, updated_by = excluded.updated_by, updated_at = excluded.updated_at, rev = pipelines.rev + 1
RETURNING rev;

-- name: DeletePipeline :execrows
DELETE FROM pipelines WHERE id = ?;

-- name: InsertPipelineRun :execrows
-- Only while the pipeline is still as its person read it.
INSERT INTO pipeline_runs (id, pipeline_id, name, workspace_id, ticket_id, person_id, steps, state, yes_at, read_stranger, started_at)
SELECT sqlc.arg(id), p.id, sqlc.arg(name), sqlc.arg(workspace_id), sqlc.arg(ticket_id), sqlc.arg(person_id), sqlc.arg(steps), sqlc.arg(state), sqlc.arg(started_at), sqlc.arg(read_stranger), sqlc.arg(started_at)
FROM pipelines p WHERE p.id = sqlc.arg(pipeline_id) AND p.rev = sqlc.arg(pipeline_rev);

-- name: GetPipelineRun :one
SELECT * FROM pipeline_runs WHERE id = ?;

-- name: GetNewestPipelineRun :one
SELECT * FROM pipeline_runs WHERE ticket_id = ? ORDER BY started_at DESC, id DESC LIMIT 1;

-- name: UpdatePipelineRun :execrows
UPDATE pipeline_runs SET step = sqlc.arg(step), state = sqlc.arg(state), reason = sqlc.arg(reason), item_id = sqlc.arg(item_id), note = sqlc.arg(note),
    log = sqlc.arg(log), ended_at = sqlc.narg(ended_at), yes_at = sqlc.arg(yes_at), read_stranger = sqlc.arg(read_stranger), rev = rev + 1
WHERE id = sqlc.arg(id) AND rev = sqlc.arg(rev);

-- name: ListRunningPipelineRuns :many
-- The pipelines at a play step, each with where that step's queued run and its trail stand, and what else decides whether
-- its next one may start, in one statement: whether its person's account is open, whether the ticket is done, and whether
-- another ticket was merged into it since its person said yes.
SELECT sqlc.embed(r), COALESCE(q.id, '') AS queue_id, COALESCE(q.status, '') AS queue_status, COALESCE(q.reason, '') AS queue_reason, COALESCE(q.trail_id, '') AS trail_id,
    COALESCE(t.state, '') AS trail_state, COALESCE(t.last_error, '') AS trail_error,
    CAST(COALESCE(u.account_status, '') = 'active' AS INTEGER) AS person_active,
    CAST(COALESCE(s.kind, '') = 'done' OR k.finished_at IS NOT NULL AS INTEGER) AS ticket_done,
    EXISTS (SELECT 1 FROM ticket_merges m WHERE m.into_id = r.ticket_id AND m.state = 'merged' AND m.merged_at >= r.yes_at) AS merged_since
FROM pipeline_runs r
JOIN tickets k ON k.id = r.ticket_id
LEFT JOIN statuses s ON s.id = k.status
LEFT JOIN users u ON u.id = r.person_id
LEFT JOIN play_queue q ON q.id = r.item_id AND r.item_id != ''
LEFT JOIN play_trails t ON t.id = q.trail_id AND q.trail_id != ''
WHERE r.state = 'running' AND (sqlc.arg(run_id) = '' OR r.id = sqlc.arg(run_id))
ORDER BY r.started_at, r.id;

-- name: MarkQueueItemOfPipeline :exec
UPDATE play_queue SET pipeline_run_id = ? WHERE id = ?;
