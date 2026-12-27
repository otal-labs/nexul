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
INSERT INTO goal_run_pieces (ticket_id, goal_id, play_id, person_id, standing, on_piece, item_id, agreed_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (ticket_id) DO UPDATE SET goal_id = excluded.goal_id, play_id = excluded.play_id, person_id = excluded.person_id,
    standing = excluded.standing, on_piece = excluded.on_piece, item_id = excluded.item_id, agreed_at = excluded.agreed_at;

-- name: SpendGoalPiece :exec
UPDATE goal_run_pieces SET item_id = ? WHERE ticket_id = ?;

-- name: DeleteGoalPieceOf :exec
DELETE FROM goal_run_pieces WHERE ticket_id = ? AND person_id = ?;

-- name: ListGoalsWithYesOf :many
-- The approved goals with a piece a person agreed to run, or that their standing yes covers.
SELECT DISTINCT g.goal_id, COALESCE(t.project_id, '') AS project_id, pl.workspace_id
FROM goal_runs g
JOIN plays pl ON pl.id = g.play_id
JOIN ticket_links l ON l.target_id = g.goal_id AND l.kind = 'parent'
JOIN tickets t ON t.id = l.ticket_id
WHERE EXISTS (SELECT 1 FROM goal_run_pieces gp WHERE gp.ticket_id = t.id AND gp.person_id = sqlc.arg(person_id))
   OR (t.developer = sqlc.arg(person_id) AND EXISTS (SELECT 1 FROM goal_run_opt_ins o WHERE o.user_id = sqlc.arg(person_id) AND o.play_id = g.play_id));

-- name: DeleteGoalPiecesOfPerson :exec
DELETE FROM goal_run_pieces WHERE person_id = ?;

-- name: DeleteGoalOptInsOfPerson :exec
DELETE FROM goal_run_opt_ins WHERE user_id = ?;

-- name: ListGoalsWithYesOfMember :many
-- ListGoalsWithYesOf in one workspace.
SELECT DISTINCT g.goal_id, COALESCE(t.project_id, '') AS project_id, pl.workspace_id
FROM goal_runs g
JOIN plays pl ON pl.id = g.play_id AND pl.workspace_id = sqlc.arg(workspace_id)
JOIN ticket_links l ON l.target_id = g.goal_id AND l.kind = 'parent'
JOIN tickets t ON t.id = l.ticket_id
WHERE EXISTS (SELECT 1 FROM goal_run_pieces gp WHERE gp.ticket_id = t.id AND gp.person_id = sqlc.arg(person_id))
   OR (t.developer = sqlc.arg(person_id) AND EXISTS (SELECT 1 FROM goal_run_opt_ins o WHERE o.user_id = sqlc.arg(person_id) AND o.play_id = g.play_id));

-- name: DeleteGoalPiecesOfMember :exec
DELETE FROM goal_run_pieces WHERE person_id = sqlc.arg(person_id) AND play_id IN (SELECT id FROM plays WHERE workspace_id = sqlc.arg(workspace_id));

-- name: DeleteGoalOptInsOfMember :exec
DELETE FROM goal_run_opt_ins WHERE user_id = sqlc.arg(person_id) AND play_id IN (SELECT id FROM plays WHERE workspace_id = sqlc.arg(workspace_id));

-- name: DeleteGoalPiecesOfOtherPlays :exec
-- A yes was to the play the approval named then; naming it again later does not bring the yes back.
DELETE FROM goal_run_pieces WHERE goal_id = ? AND play_id != ?;

-- name: InsertGoalRefusal :exec
INSERT INTO goal_run_refusals (ticket_id, goal_id, person_id)
SELECT sqlc.arg(ticket_id), g.goal_id, sqlc.arg(person_id) FROM goal_runs g WHERE g.goal_id = sqlc.arg(goal_id)
ON CONFLICT DO NOTHING;

-- name: DeleteGoalRefusal :exec
DELETE FROM goal_run_refusals WHERE ticket_id = ? AND person_id = ?;

-- name: ListQueuedOfOptIn :many
-- The runs a standing yes queued that have not started.
SELECT q.* FROM goal_run_pieces gp JOIN play_queue q ON q.id = gp.item_id
WHERE gp.person_id = ? AND gp.play_id = ? AND gp.standing = 1 AND q.status = 'queued';

-- name: InsertGoalOptIn :exec
INSERT INTO goal_run_opt_ins (user_id, play_id, created_at) VALUES (?, ?, ?) ON CONFLICT DO NOTHING;

-- name: DeleteGoalOptIn :exec
DELETE FROM goal_run_opt_ins WHERE user_id = ? AND play_id = ?;

-- name: HasGoalOptIn :one
SELECT EXISTS (SELECT 1 FROM goal_run_opt_ins WHERE user_id = ? AND play_id = ?);

-- name: ListDueGoalPieces :many
-- The pieces of approved goals whose run may be queued now, each on the one person whose yes stands: one given for the
-- piece and not spent, or, where none was, its developer's standing opt-in on a piece nothing has run on. A run started
-- since a yes was given spends it, whoever started it; a closed account's never counts. ListGoalPieces shows the same.
-- Never a piece done, blocked, under a live claim, or with a run waiting or going, nor one of a goal that is done. ticket_id narrows it to one.
-- CROSS JOIN starts from the approved goals: every pass of the queue asks this, and few of all parent links are theirs.
SELECT t.id AS ticket_id, t.project_id, g.goal_id, g.play_id, pl.workspace_id, pl.label AS play_label, u.id AS person_id,
    CAST(gp.ticket_id IS NULL AS INTEGER) AS standing, CAST(COALESCE(gp.on_piece, 0) AS INTEGER) AS on_piece
FROM goal_runs g
JOIN plays pl ON pl.id = g.play_id
CROSS JOIN ticket_links l ON l.target_id = g.goal_id AND l.kind = 'parent'
CROSS JOIN tickets t ON t.id = l.ticket_id
JOIN tickets gt ON gt.id = g.goal_id AND gt.finished_at IS NULL
LEFT JOIN statuses gs ON gs.id = gt.status
LEFT JOIN statuses s ON s.id = t.status
LEFT JOIN goal_run_pieces gp ON gp.ticket_id = t.id
JOIN users u ON u.id = COALESCE(gp.person_id, t.developer) AND u.account_status = 'active'
WHERE (sqlc.arg(ticket_id) = '' OR t.id = sqlc.arg(ticket_id)) AND COALESCE(gs.kind, '') != 'done'
  AND COALESCE(s.kind, '') != 'done' AND t.finished_at IS NULL AND t.claimed_until IS NULL
  AND ((gp.item_id = '' AND gp.goal_id = g.goal_id AND gp.play_id = g.play_id
      AND NOT EXISTS (SELECT 1 FROM play_trails ran WHERE ran.target_type = 'ticket' AND ran.target_id = t.id AND ran.started_at >= gp.agreed_at))
    OR (gp.ticket_id IS NULL
      AND EXISTS (SELECT 1 FROM goal_run_opt_ins o WHERE o.user_id = t.developer AND o.play_id = g.play_id)
      AND NOT EXISTS (SELECT 1 FROM goal_run_refusals r WHERE r.ticket_id = t.id AND r.person_id = t.developer)
      AND NOT EXISTS (SELECT 1 FROM play_trails ran WHERE ran.target_type = 'ticket' AND ran.target_id = t.id)))
  AND NOT EXISTS (SELECT 1 FROM ticket_links bl JOIN tickets b ON b.id = bl.target_id LEFT JOIN statuses bs ON bs.id = b.status
    WHERE bl.ticket_id = t.id AND bl.kind = 'blocked_by' AND COALESCE(bs.kind, '') != 'done' AND b.finished_at IS NULL)
  AND NOT EXISTS (SELECT 1 FROM play_queue pq WHERE pq.target_type = 'ticket' AND pq.target_id = t.id AND pq.status IN ('queued', 'dispatching'))
  AND NOT EXISTS (SELECT 1 FROM play_trails tr WHERE tr.target_type = 'ticket' AND tr.target_id = t.id AND tr.state IN ('starting', 'running', 'waiting'))
ORDER BY g.goal_id, t.priority DESC, t.number, t.id;

-- name: MarkQueueItemOfGoal :exec
UPDATE play_queue SET goal_id = ? WHERE id = ?;

-- name: GetQueuedGoalPiece :one
-- What the front of the queue asks of a piece's run: no row once its approval, the yes it was queued on, or its person's
-- account is gone, or another run started on the piece since; else whether it must wait.
SELECT g.max_parallel, gp.standing,
    CAST(COALESCE(gs.kind, '') = 'done' OR gt.finished_at IS NOT NULL AS INTEGER) AS goal_done,
    CAST(COALESCE(s.kind, '') = 'done' OR t.finished_at IS NOT NULL AS INTEGER) AS done,
    EXISTS (SELECT 1 FROM ticket_links bl JOIN tickets b ON b.id = bl.target_id LEFT JOIN statuses bs ON bs.id = b.status
      WHERE bl.ticket_id = t.id AND bl.kind = 'blocked_by' AND COALESCE(bs.kind, '') != 'done' AND b.finished_at IS NULL) AS blocked,
    (SELECT COUNT(*) FROM ticket_links gl JOIN play_trails tr ON tr.target_type = 'ticket' AND tr.target_id = gl.ticket_id
      WHERE gl.target_id = g.goal_id AND gl.kind = 'parent' AND tr.state IN ('starting', 'running', 'waiting')) AS going
FROM goal_run_pieces gp
JOIN goal_runs g ON g.goal_id = gp.goal_id AND g.play_id = gp.play_id
JOIN tickets gt ON gt.id = g.goal_id
LEFT JOIN statuses gs ON gs.id = gt.status
JOIN tickets t ON t.id = gp.ticket_id
JOIN ticket_links l ON l.ticket_id = t.id AND l.kind = 'parent' AND l.target_id = g.goal_id
JOIN users u ON u.id = gp.person_id AND u.account_status = 'active'
LEFT JOIN statuses s ON s.id = t.status
WHERE gp.item_id = sqlc.arg(item_id) AND gp.ticket_id = sqlc.arg(ticket_id)
  AND (gp.standing = 0 OR EXISTS (SELECT 1 FROM goal_run_opt_ins o WHERE o.user_id = gp.person_id AND o.play_id = gp.play_id))
  AND NOT EXISTS (SELECT 1 FROM play_trails ran WHERE ran.target_type = 'ticket' AND ran.target_id = t.id AND ran.started_at >= gp.agreed_at);

-- name: ListGoalPieces :many
-- Every piece of a goal with whose yes stands, as ListDueGoalPieces reads it, its newest run that is not put away and its
-- waiting one, in one statement however many there are.
SELECT t.id AS ticket_id, t.developer, CAST(COALESCE(s.kind, '') = 'done' OR t.finished_at IS NOT NULL AS INTEGER) AS done,
    CAST(COALESCE(gs.kind, '') = 'done' OR gt.finished_at IS NOT NULL AS INTEGER) AS goal_done,
    COALESCE(gp.person_id, '') AS giver_id, COALESCE(gp.item_id, '') AS item_id,
    CAST(COALESCE(CASE
      WHEN COALESCE(gs.kind, '') = 'done' OR gt.finished_at IS NOT NULL THEN NULL
      WHEN gp.item_id = '' AND gp.goal_id = g.goal_id AND gp.play_id = g.play_id
        AND NOT EXISTS (SELECT 1 FROM play_trails ran WHERE ran.target_type = 'ticket' AND ran.target_id = t.id AND ran.started_at >= gp.agreed_at) THEN u.id
      WHEN gp.ticket_id IS NULL
        AND EXISTS (SELECT 1 FROM goal_run_opt_ins o WHERE o.user_id = t.developer AND o.play_id = g.play_id)
        AND NOT EXISTS (SELECT 1 FROM goal_run_refusals r WHERE r.ticket_id = t.id AND r.person_id = t.developer)
        AND NOT EXISTS (SELECT 1 FROM play_trails ran WHERE ran.target_type = 'ticket' AND ran.target_id = t.id) THEN u.id
    END, '') AS TEXT) AS agreed_by,
    COALESCE(tr.id, '') AS trail_id, COALESCE(tr.play_id, '') AS trail_play_id, COALESCE(tr.state, '') AS trail_state, COALESCE(tr.starter_id, '') AS trail_starter_id,
    COALESCE(q.id, '') AS queue_item_id, COALESCE(q.play_id, '') AS queue_play_id, COALESCE(q.person_id, '') AS queue_person_id, COALESCE(q.reason, '') AS queue_reason,
    CAST(COALESCE((SELECT json_group_array(b.id) FROM ticket_links bl JOIN tickets b ON b.id = bl.target_id LEFT JOIN statuses bs ON bs.id = b.status
      WHERE bl.ticket_id = t.id AND bl.kind = 'blocked_by' AND COALESCE(bs.kind, '') != 'done' AND b.finished_at IS NULL), '[]') AS TEXT) AS blocked_by
FROM ticket_links l
JOIN tickets t ON t.id = l.ticket_id
JOIN tickets gt ON gt.id = l.target_id
LEFT JOIN statuses gs ON gs.id = gt.status
LEFT JOIN goal_runs g ON g.goal_id = l.target_id
LEFT JOIN statuses s ON s.id = t.status
LEFT JOIN goal_run_pieces gp ON gp.ticket_id = t.id
LEFT JOIN users u ON u.id = COALESCE(gp.person_id, t.developer) AND u.account_status = 'active'
LEFT JOIN play_trails tr ON tr.id = (SELECT x.id FROM play_trails x WHERE x.target_type = 'ticket' AND x.target_id = t.id AND x.archived = 0 ORDER BY x.started_at DESC, x.id DESC LIMIT 1)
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

-- name: ListQueuedWithoutYes :many
-- Runs queued for a goal's piece whose yes has ended since, or whose approval has, whenever they are next due.
SELECT * FROM play_queue q WHERE q.goal_id != '' AND q.status = 'queued'
  AND NOT EXISTS (SELECT 1 FROM goal_run_pieces gp WHERE gp.ticket_id = q.target_id AND gp.item_id = q.id);
