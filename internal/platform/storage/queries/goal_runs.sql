-- name: GetGoalRun :one
SELECT * FROM goal_runs WHERE goal_id = ?;

-- name: UpsertGoalRun :exec
INSERT INTO goal_runs (goal_id, play_id, max_parallel, approved_by, approved_at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (goal_id) DO UPDATE SET play_id = excluded.play_id, max_parallel = excluded.max_parallel,
    approved_by = excluded.approved_by, approved_at = excluded.approved_at;

-- name: DeleteGoalRun :execrows
DELETE FROM goal_runs WHERE goal_id = ?;

-- name: ListQueuedOfGoal :many
SELECT * FROM play_queue WHERE goal_id = sqlc.arg(goal_id) AND goal_id != '' AND status = 'queued';

-- name: UpsertGoalPiece :exec
INSERT INTO goal_run_pieces (ticket_id, goal_id, play_id, person_id, standing, withdrawn, item_id, agreed_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (ticket_id) DO UPDATE SET goal_id = excluded.goal_id, play_id = excluded.play_id, person_id = excluded.person_id,
    standing = excluded.standing, withdrawn = excluded.withdrawn, item_id = excluded.item_id, agreed_at = excluded.agreed_at;

-- name: InsertGoalOptIn :exec
INSERT INTO goal_run_opt_ins (user_id, play_id, created_at) VALUES (?, ?, ?) ON CONFLICT DO NOTHING;

-- name: DeleteGoalOptIn :exec
DELETE FROM goal_run_opt_ins WHERE user_id = ? AND play_id = ?;

-- name: HasGoalOptIn :one
SELECT EXISTS (SELECT 1 FROM goal_run_opt_ins WHERE user_id = ? AND play_id = ?);

-- name: ListDueGoalPieces :many
-- The pieces of approved goals whose run may be queued now, each on the one person who agreed to it: an agreement not yet
-- spent, by the piece's developer or, while it has none, by whoever gave it; else the developer's standing opt-in, on a
-- piece nothing has run on. Never one done, blocked, claimed, or with a run waiting or going. ticket_id narrows it to one.
SELECT t.id AS ticket_id, t.project_id, g.goal_id, g.play_id, pl.workspace_id, pl.label AS play_label,
    CAST(CASE WHEN gp.person_id = t.developer OR (gp.person_id IS NOT NULL AND t.developer = '') THEN gp.person_id ELSE t.developer END AS TEXT) AS person_id,
    CAST(CASE WHEN gp.person_id = t.developer OR (gp.person_id IS NOT NULL AND t.developer = '') THEN 0 ELSE 1 END AS INTEGER) AS standing
FROM goal_runs g
JOIN plays pl ON pl.id = g.play_id
JOIN ticket_links l ON l.target_id = g.goal_id AND l.kind = 'parent'
JOIN tickets t ON t.id = l.ticket_id
LEFT JOIN statuses s ON s.id = t.status
LEFT JOIN goal_run_pieces gp ON gp.ticket_id = t.id AND gp.goal_id = g.goal_id AND gp.play_id = g.play_id
WHERE (sqlc.arg(ticket_id) = '' OR t.id = sqlc.arg(ticket_id))
  AND COALESCE(s.kind, '') != 'done' AND t.finished_at IS NULL AND t.claim_id = ''
  AND ((gp.withdrawn = 0 AND gp.item_id = '' AND (t.developer = '' OR t.developer = gp.person_id))
    OR ((gp.ticket_id IS NULL OR (gp.item_id = '' AND gp.person_id != t.developer))
      AND EXISTS (SELECT 1 FROM goal_run_opt_ins o WHERE o.user_id = t.developer AND o.play_id = g.play_id)
      AND NOT EXISTS (SELECT 1 FROM play_trails ran WHERE ran.target_type = 'ticket' AND ran.target_id = t.id)))
  AND NOT EXISTS (SELECT 1 FROM ticket_links bl JOIN tickets b ON b.id = bl.target_id LEFT JOIN statuses bs ON bs.id = b.status
    WHERE bl.ticket_id = t.id AND bl.kind = 'blocked_by' AND COALESCE(bs.kind, '') != 'done' AND b.finished_at IS NULL)
  AND NOT EXISTS (SELECT 1 FROM play_queue pq WHERE pq.target_type = 'ticket' AND pq.target_id = t.id AND pq.status IN ('queued', 'dispatching'))
  AND NOT EXISTS (SELECT 1 FROM play_trails tr WHERE tr.target_type = 'ticket' AND tr.target_id = t.id AND tr.state IN ('starting', 'running', 'waiting'))
ORDER BY g.goal_id, t.priority DESC, t.number, t.id;

-- name: MarkQueueItemOfGoal :exec
UPDATE play_queue SET goal_id = ? WHERE id = ?;

-- name: GetQueuedGoalPiece :one
-- What the front of the queue asks of a piece's run: whether it may still start, and how many runs go on the goal's pieces.
SELECT g.max_parallel, gp.standing, t.developer,
    CAST(COALESCE(s.kind, '') = 'done' OR t.finished_at IS NOT NULL AS INTEGER) AS done,
    EXISTS (SELECT 1 FROM ticket_links bl JOIN tickets b ON b.id = bl.target_id LEFT JOIN statuses bs ON bs.id = b.status
      WHERE bl.ticket_id = t.id AND bl.kind = 'blocked_by' AND COALESCE(bs.kind, '') != 'done' AND b.finished_at IS NULL) AS blocked,
    (SELECT COUNT(*) FROM ticket_links gl JOIN play_trails tr ON tr.target_type = 'ticket' AND tr.target_id = gl.ticket_id
      WHERE gl.target_id = g.goal_id AND gl.kind = 'parent' AND tr.state IN ('starting', 'running', 'waiting')) AS going
FROM goal_run_pieces gp
JOIN goal_runs g ON g.goal_id = gp.goal_id AND g.play_id = gp.play_id
JOIN tickets t ON t.id = gp.ticket_id
JOIN ticket_links l ON l.ticket_id = t.id AND l.kind = 'parent' AND l.target_id = g.goal_id
LEFT JOIN statuses s ON s.id = t.status
WHERE gp.item_id = sqlc.arg(item_id) AND gp.ticket_id = sqlc.arg(ticket_id) AND gp.withdrawn = 0;

-- name: ListGoalPieces :many
-- Every piece of a goal with who agreed to it, its newest run and its waiting one, in one statement however many there are.
SELECT t.id AS ticket_id, t.developer, CAST(COALESCE(s.kind, '') = 'done' OR t.finished_at IS NOT NULL AS INTEGER) AS done,
    COALESCE(gp.person_id, '') AS person_id, COALESCE(gp.play_id, '') AS agreed_play_id, COALESCE(gp.withdrawn, 0) AS withdrawn, COALESCE(gp.item_id, '') AS item_id,
    CAST(EXISTS (SELECT 1 FROM goal_run_opt_ins o JOIN goal_runs g ON g.play_id = o.play_id WHERE g.goal_id = sqlc.arg(goal_id) AND o.user_id = t.developer) AS INTEGER) AS developer_opted_in,
    COALESCE(tr.id, '') AS trail_id, COALESCE(tr.play_id, '') AS trail_play_id, COALESCE(tr.state, '') AS trail_state, COALESCE(tr.starter_id, '') AS trail_starter_id,
    COALESCE(q.id, '') AS queue_item_id, COALESCE(q.play_id, '') AS queue_play_id, COALESCE(q.person_id, '') AS queue_person_id, COALESCE(q.reason, '') AS queue_reason,
    CAST(COALESCE((SELECT json_group_array(b.id) FROM ticket_links bl JOIN tickets b ON b.id = bl.target_id LEFT JOIN statuses bs ON bs.id = b.status
      WHERE bl.ticket_id = t.id AND bl.kind = 'blocked_by' AND COALESCE(bs.kind, '') != 'done' AND b.finished_at IS NULL), '[]') AS TEXT) AS blocked_by
FROM ticket_links l
JOIN tickets t ON t.id = l.ticket_id
LEFT JOIN statuses s ON s.id = t.status
LEFT JOIN goal_run_pieces gp ON gp.ticket_id = t.id AND gp.goal_id = sqlc.arg(goal_id)
LEFT JOIN play_trails tr ON tr.id = (SELECT x.id FROM play_trails x WHERE x.target_type = 'ticket' AND x.target_id = t.id ORDER BY x.started_at DESC, x.id DESC LIMIT 1)
LEFT JOIN play_queue q ON q.id = (SELECT y.id FROM play_queue y WHERE y.target_type = 'ticket' AND y.target_id = t.id AND y.status IN ('queued', 'dispatching') ORDER BY y.queued_at, y.id LIMIT 1)
WHERE l.target_id = sqlc.arg(goal_id) AND l.kind = 'parent'
ORDER BY t.number, t.id;

-- name: ListGoalsOfDeveloper :many
-- The approved goals of a play with a piece the person is the developer of, whose pages their standing yes changes.
SELECT DISTINCT g.goal_id, COALESCE(t.project_id, '') AS project_id, pl.workspace_id
FROM goal_runs g
JOIN plays pl ON pl.id = g.play_id
JOIN ticket_links l ON l.target_id = g.goal_id AND l.kind = 'parent'
JOIN tickets t ON t.id = l.ticket_id
WHERE g.play_id = sqlc.arg(play_id) AND t.developer = sqlc.arg(person_id);
