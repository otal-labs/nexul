-- name: InsertPlayQueueItem :execrows
INSERT INTO play_queue (id, workspace_id, project_id, target_type, target_id, play_id, play_label, auto_play_id, automation_id, person_id, run_on, moment, via, priority, status, reason, trail_id, queued_at, decided_at, not_before, harness_project_id, service, outage_id, sweep_id, sweep_position, start_by, lock_key, repository, pull_request, head_sha, wake, held_to, deploy_id)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT DO NOTHING;

-- name: InsertAssignedQueueItem :execrows
-- Queues an assigned run only while nothing else is on the ticket: no run waiting or going there and no live claim,
-- checked in the statement that writes it, so two racing assignments, or a claim and an assignment, never both land (ADR 0281).
-- Nor between two attempts of one press, except the next of them (ADR 0402).
INSERT INTO play_queue (id, workspace_id, project_id, target_type, target_id, play_id, play_label, auto_play_id, person_id, run_on, moment, via, priority, status, queued_at, not_before, held_to, wake, own_device)
SELECT sqlc.arg(id), sqlc.arg(workspace_id), sqlc.arg(project_id), 'ticket', sqlc.arg(target_id), sqlc.arg(play_id), sqlc.arg(play_label), '',
       sqlc.arg(person_id), sqlc.arg(run_on), sqlc.arg(moment), sqlc.arg(via), sqlc.arg(priority), 'queued', sqlc.arg(queued_at), sqlc.arg(queued_at), sqlc.arg(held_to), sqlc.arg(wake), sqlc.arg(own_device)
WHERE NOT EXISTS (SELECT 1 FROM play_queue pq WHERE pq.target_type = 'ticket' AND pq.target_id = sqlc.arg(target_id) AND pq.status IN ('queued', 'dispatching'))
  AND NOT EXISTS (SELECT 1 FROM play_trails tr WHERE tr.target_type = 'ticket' AND tr.target_id = sqlc.arg(target_id) AND tr.state IN ('starting', 'running', 'waiting'))
  AND NOT EXISTS (SELECT 1 FROM tickets t WHERE t.id = sqlc.arg(target_id) AND t.claimed_until > sqlc.arg(queued_at))
  AND NOT EXISTS (SELECT 1 FROM play_attempts a WHERE a.ticket_id = sqlc.arg(target_id) AND a.open = 1 AND a.id != sqlc.arg(attempts_id))
ON CONFLICT DO NOTHING;

-- name: GetPlayQueueItem :one
SELECT * FROM play_queue WHERE id = ?;

-- name: UpdatePlayQueueItem :execrows
UPDATE play_queue SET status = ?, reason = ?, waiting_on = ?, trail_id = ?, decided_at = ?, not_before = ?
WHERE id = ? AND status = sqlc.arg(from_status) AND person_id = sqlc.arg(person_id);

-- name: RepointPlayQueueItem :execrows
UPDATE play_queue SET person_id = ?, reason = '', waiting_on = '[]', not_before = ?
WHERE id = ? AND status = 'queued';

-- name: ListPlayQueueByTarget :many
SELECT * FROM play_queue WHERE target_type = ? AND target_id = ? ORDER BY queued_at DESC, id DESC;

-- name: ListQueuedPlayQueueByTargets :many
SELECT * FROM play_queue WHERE status = 'queued' AND target_type = ? AND target_id IN (sqlc.slice('ids'))
ORDER BY priority DESC, queued_at, sweep_position, id;

-- name: ListQueuedPlayQueueByPlay :many
SELECT * FROM play_queue
WHERE status = 'queued' AND play_id = sqlc.arg(play_id)
  AND (sqlc.arg(all_projects) OR project_id IN (SELECT value FROM json_each(sqlc.arg(project_ids))))
ORDER BY priority DESC, queued_at, sweep_position, id;

-- name: ListQueuedPlayQueueByWorkspace :many
SELECT * FROM play_queue
WHERE status = 'queued' AND workspace_id = sqlc.arg(workspace_id)
  AND (sqlc.arg(all_projects) OR project_id IN (SELECT value FROM json_each(sqlc.arg(project_ids))))
ORDER BY priority DESC, queued_at, sweep_position, id;

-- name: ListPlayQueuePeople :many
SELECT DISTINCT person_id FROM play_queue WHERE status = 'queued' AND not_before <= ?
  AND NOT EXISTS (SELECT 1 FROM workspaces w WHERE w.id = play_queue.workspace_id AND w.archived_at IS NOT NULL);

-- name: ListDuePlayQueue :many
SELECT * FROM play_queue WHERE status = 'queued' AND person_id = ? AND not_before <= ?
  AND NOT EXISTS (SELECT 1 FROM workspaces w WHERE w.id = play_queue.workspace_id AND w.archived_at IS NOT NULL)
ORDER BY priority DESC, queued_at, sweep_position, id;

-- name: WakePlayQueuePerson :exec
UPDATE play_queue SET not_before = sqlc.arg(now)
WHERE status = 'queued' AND person_id = sqlc.arg(person_id) AND not_before > sqlc.arg(now);

-- name: NextPlayQueueNotBefore :one
SELECT MIN(not_before) FROM play_queue WHERE status = 'queued' AND not_before > ?
  AND NOT EXISTS (SELECT 1 FROM workspaces w WHERE w.id = play_queue.workspace_id AND w.archived_at IS NOT NULL);

-- name: PlayQueueQueuedSince :one
SELECT EXISTS (
    SELECT 1 FROM play_queue
    WHERE target_type = ? AND target_id = ? AND queued_at >= ? AND auto_play_id = ? AND status IN ('queued', 'dispatching', 'started')
);

-- name: RecoverDispatchingPlayQueue :exec
UPDATE play_queue SET
    status = CASE WHEN EXISTS (SELECT 1 FROM play_trails t WHERE t.id = play_queue.trail_id) THEN 'started' ELSE 'queued' END,
    trail_id = CASE WHEN EXISTS (SELECT 1 FROM play_trails t WHERE t.id = play_queue.trail_id) THEN trail_id ELSE '' END,
    decided_at = CASE WHEN EXISTS (SELECT 1 FROM play_trails t WHERE t.id = play_queue.trail_id) THEN decided_at ELSE NULL END
WHERE status = 'dispatching';

-- name: NextPlayQueueStartBy :one
SELECT MIN(start_by) FROM play_queue WHERE status = 'queued' AND start_by IS NOT NULL AND start_by > ?
  AND NOT EXISTS (SELECT 1 FROM workspaces w WHERE w.id = play_queue.workspace_id AND w.archived_at IS NOT NULL);

-- name: PlayQueueLockHeld :one
-- The != '' lets SQLite use the partial index on locks, here and on sweeps.
SELECT EXISTS (
    SELECT 1 FROM play_queue q
    WHERE q.lock_key = ? AND q.lock_key != '' AND q.id != ? AND q.status IN ('dispatching', 'started')
      AND (q.status = 'dispatching' OR EXISTS (SELECT 1 FROM play_trails t WHERE t.id = q.trail_id AND t.state IN ('starting', 'running')))
);

-- name: PlayQueueLockOfTrail :one
-- The lock a run was queued under, which it asks for again after a question.
SELECT id, lock_key FROM play_queue WHERE trail_id = sqlc.arg(trail_id) AND trail_id <> '' AND status = 'started' AND lock_key != '' LIMIT 1;

-- name: PlayQueueSweepActiveOnTarget :one
SELECT EXISTS (
    SELECT 1 FROM play_queue q
    WHERE q.target_type = ? AND q.target_id = ? AND q.sweep_id != '' AND q.status IN ('dispatching', 'started')
      AND (q.status = 'dispatching' OR EXISTS (SELECT 1 FROM play_trails t WHERE t.id = q.trail_id AND t.state IN ('starting', 'running')))
);

-- name: ListBusyPlayQueueTargets :many
SELECT target_id FROM play_queue
WHERE play_queue.target_type = sqlc.arg(target_type) AND play_queue.status IN ('queued', 'dispatching')
  AND play_queue.target_id IN (SELECT value FROM json_each(sqlc.arg(target_ids)))
UNION
SELECT target_id FROM play_trails
WHERE play_trails.target_type = sqlc.arg(target_type) AND play_trails.state IN ('starting', 'running', 'waiting')
  AND play_trails.target_id IN (SELECT value FROM json_each(sqlc.arg(target_ids)));

-- name: ListPlayQueueBySweep :many
SELECT * FROM play_queue WHERE sweep_id = ? AND sweep_id != '' ORDER BY sweep_position, id;

-- name: PlayQueueSweepBusy :one
SELECT EXISTS (
    SELECT 1 FROM play_queue q
    WHERE q.sweep_id = ? AND q.sweep_id != '' AND (q.status IN ('queued', 'dispatching')
      OR (q.status = 'started' AND EXISTS (SELECT 1 FROM play_trails t WHERE t.id = q.trail_id AND t.state IN ('starting', 'running'))))
);

-- name: WakePlayQueuePlay :exec
UPDATE play_queue SET not_before = sqlc.arg(now)
WHERE status = 'queued' AND play_id = sqlc.arg(play_id) AND not_before > sqlc.arg(now);

-- name: ListPlayQueuePlaysByTarget :many
-- The plays with an item on a target: what a page of its queue checks readability against, bounded by the plays.
SELECT DISTINCT play_id FROM play_queue WHERE target_type = ? AND target_id = ?;

-- name: PagePlayQueueByTarget :many
SELECT * FROM play_queue
WHERE target_type = sqlc.arg(target_type) AND target_id = sqlc.arg(target_id) AND play_id IN (SELECT value FROM json_each(sqlc.arg(play_ids)))
  AND (sqlc.arg(only_of) = '' OR person_id = sqlc.arg(only_of))
ORDER BY queued_at DESC, id DESC LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: CountPlayQueueByTarget :one
SELECT COUNT(*) FROM play_queue
WHERE target_type = sqlc.arg(target_type) AND target_id = sqlc.arg(target_id) AND play_id IN (SELECT value FROM json_each(sqlc.arg(play_ids)))
  AND (sqlc.arg(only_of) = '' OR person_id = sqlc.arg(only_of));
