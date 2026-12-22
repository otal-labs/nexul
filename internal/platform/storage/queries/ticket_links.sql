-- name: InsertTicketLink :exec
INSERT INTO ticket_links (ticket_id, kind, target_id, created_at) VALUES (?, ?, ?, ?);

-- name: DeleteTicketFoundIn :many
DELETE FROM ticket_links WHERE ticket_id = ? AND kind = 'found_in' RETURNING target_id;

-- name: InsertTicketParent :execrows
-- Inside the write, so two saves at one instant can never make a second level or a cycle.
INSERT INTO ticket_links (ticket_id, kind, target_id, created_at)
SELECT sqlc.arg(ticket_id), 'parent', sqlc.arg(target_id), sqlc.arg(created_at)
WHERE NOT EXISTS (
  SELECT 1 FROM ticket_links WHERE kind = 'parent' AND (ticket_id = sqlc.arg(target_id) OR target_id = sqlc.arg(ticket_id))
);

-- name: CountTicketChildren :one
SELECT COUNT(*) FROM ticket_links WHERE kind = 'parent' AND target_id = ?;

-- name: DeleteTicketParent :many
DELETE FROM ticket_links WHERE ticket_id = ? AND kind = 'parent' RETURNING target_id;

-- name: DeleteTicketBlocker :execrows
DELETE FROM ticket_links WHERE ticket_id = ? AND kind = 'blocked_by' AND target_id = ?;

-- name: CountTicketBlockerReaches :one
-- Walked inside the write that adds or moves a blocked_by link, so two such writes at one instant cannot close a cycle.
WITH RECURSIVE waits AS (
  SELECT CAST(sqlc.arg(start) AS TEXT) AS id
  UNION
  SELECT l.target_id AS id FROM waits JOIN ticket_links l ON l.ticket_id = waits.id WHERE l.kind = 'blocked_by' AND l.target_id IS NOT NULL
)
SELECT COUNT(*) FROM tickets WHERE tickets.id = sqlc.arg(target) AND tickets.id IN (SELECT waits.id FROM waits);

-- name: ListTicketBlockerIDs :many
SELECT target_id FROM ticket_links WHERE ticket_id = ? AND kind = 'blocked_by' AND target_id IS NOT NULL;

-- name: ListTicketLinksFrom :many
SELECT l.kind, l.target_id, t.project_id, t.number, t.title, t.status, p.prefix, s.kind AS stage, t.finished_at
FROM ticket_links l
LEFT JOIN tickets t ON t.id = l.target_id
LEFT JOIN projects p ON p.id = t.project_id
LEFT JOIN statuses s ON s.id = t.status
WHERE l.ticket_id = ?
ORDER BY l.created_at, l.target_id;

-- name: ListTicketLinksTo :many
SELECT l.kind, l.ticket_id, t.project_id, t.number, t.title, t.status, p.prefix, s.kind AS stage, t.finished_at,
       EXISTS (SELECT 1 FROM ticket_merges m WHERE m.ticket_id = t.id AND m.state = 'merged') AS merged
FROM ticket_links l
JOIN tickets t ON t.id = l.ticket_id
LEFT JOIN projects p ON p.id = t.project_id
LEFT JOIN statuses s ON s.id = t.status
WHERE l.target_id = ?
ORDER BY l.created_at, l.ticket_id;

-- name: ListUnclearedTicketBlockers :many
-- Both ends in projects the reader may read, so a list never loads a ticket to throw it away.
SELECT l.ticket_id AS blocked_id, t.id, t.project_id, t.number, t.title, t.status, p.prefix
FROM ticket_links l
JOIN tickets b ON b.id = l.ticket_id
JOIN tickets t ON t.id = l.target_id
LEFT JOIN projects p ON p.id = t.project_id
LEFT JOIN statuses s ON s.id = t.status
WHERE l.kind = 'blocked_by' AND COALESCE(s.kind, '') != 'done' AND t.finished_at IS NULL
  AND (sqlc.arg(all_projects) OR (b.project_id IN (SELECT value FROM json_each(sqlc.arg(readable)))
    AND t.project_id IN (SELECT value FROM json_each(sqlc.arg(readable)))))
ORDER BY l.ticket_id, l.created_at, t.id;

-- name: ListUnclearedTicketBlockersOf :many
SELECT l.ticket_id AS blocked_id, t.id, t.project_id, t.number, t.title, t.status, p.prefix
FROM ticket_links l
JOIN tickets t ON t.id = l.target_id
LEFT JOIN projects p ON p.id = t.project_id
LEFT JOIN statuses s ON s.id = t.status
WHERE l.kind = 'blocked_by' AND COALESCE(s.kind, '') != 'done' AND t.finished_at IS NULL AND l.ticket_id IN (sqlc.slice('ids'))
ORDER BY l.ticket_id, l.created_at, t.id;

-- name: CountProjectWorkspaces :one
SELECT COUNT(DISTINCT workspace_id) FROM projects WHERE id IN (sqlc.arg(project_a), sqlc.arg(project_b));

-- name: GetTicketBlockerState :one
SELECT s.kind AS stage, t.finished_at FROM tickets t LEFT JOIN statuses s ON s.id = t.status WHERE t.id = ?;

-- name: ListTicketsWaitingOnlyOn :many
SELECT l.ticket_id, t.project_id
FROM ticket_links l
JOIN tickets t ON t.id = l.ticket_id
LEFT JOIN statuses ts ON ts.id = t.status
WHERE l.kind = 'blocked_by' AND l.target_id = sqlc.arg(blocker_id) AND COALESCE(ts.kind, '') != 'done'
  AND NOT EXISTS (
    SELECT 1 FROM ticket_links o
    JOIN tickets b ON b.id = o.target_id
    LEFT JOIN statuses s ON s.id = b.status
    WHERE o.ticket_id = l.ticket_id AND o.kind = 'blocked_by' AND o.target_id != sqlc.arg(blocker_id)
      AND COALESCE(s.kind, '') != 'done' AND b.finished_at IS NULL
  )
ORDER BY l.ticket_id;

-- name: ListTicketSubProgress :many
-- INDEXED BY, since nothing runs ANALYZE and the planner otherwise scans every link through idx_ticket_links_to.
SELECT l.target_id AS parent_id, COUNT(*) AS total, SUM(CASE WHEN s.kind = 'done' THEN 1 ELSE 0 END) AS done
FROM ticket_links l INDEXED BY idx_ticket_links_parent
JOIN tickets c ON c.id = l.ticket_id
JOIN tickets p ON p.id = l.target_id AND p.project_id = c.project_id
LEFT JOIN statuses s ON s.id = c.status
WHERE l.kind = 'parent' AND (sqlc.arg(all_projects) OR c.project_id IN (SELECT value FROM json_each(sqlc.arg(readable))))
GROUP BY l.target_id;
