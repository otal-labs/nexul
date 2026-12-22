-- name: InsertPlayAttempts :exec
INSERT INTO play_attempts (id, workspace_id, ticket_id, play_id, play_label, person_id, via, own_device, held_to, branch, press, wanted, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetPlayAttempts :one
SELECT * FROM play_attempts WHERE id = ?;

-- name: ListPlayAttemptsByTicket :many
SELECT * FROM play_attempts WHERE ticket_id = ? ORDER BY created_at DESC, id DESC LIMIT sqlc.arg(lim);

-- name: ListPlayAttemptItems :many
SELECT q.attempts_id, q.attempt, q.id AS item_id, q.status, q.reason, q.trail_id FROM play_queue q
WHERE q.attempts_id != '' AND q.attempts_id IN (sqlc.slice('ids')) ORDER BY q.attempts_id, q.attempt;

-- name: ListPlayAttemptTrails :many
SELECT r.attempts_id, r.attempt, r.id AS trail_id, r.state, r.started_at, r.ended_at, r.last_error, r.archived FROM play_trails r
WHERE r.attempts_id != '' AND r.attempts_id IN (sqlc.slice('ids')) ORDER BY r.attempts_id, r.attempt;

-- name: ListDuePlayAttempts :many
-- The presses whose next attempt may be queued: the one before it ended by itself, nobody stopped or cancelled one, none
-- is kept, and the ticket is not done. An empty id reads every open press, any other that one, inside the write that queues it.
SELECT sqlc.embed(a), CAST(t.project_id AS TEXT) AS project_id FROM play_attempts a
JOIN tickets t ON t.id = a.ticket_id AND t.finished_at IS NULL
LEFT JOIN statuses s ON s.id = t.status
JOIN workspaces w ON w.id = a.workspace_id AND w.archived_at IS NULL
WHERE a.open = 1 AND COALESCE(s.kind, '') != 'done' AND a.queued < a.wanted AND a.kept_trail_id = '' AND (CAST(sqlc.arg(id) AS TEXT) = '' OR a.id = CAST(sqlc.arg(id) AS TEXT))
  AND NOT EXISTS (SELECT 1 FROM play_queue q WHERE q.attempts_id != '' AND q.attempts_id = a.id AND q.status != 'started')
  AND NOT EXISTS (SELECT 1 FROM play_trails r WHERE r.attempts_id != '' AND r.attempts_id = a.id AND r.state NOT IN ('done', 'failed'));

-- name: ListSpentPlayAttempts :many
-- The open presses that start no more: an attempt was stopped, cancelled or refused, or the ticket is done. What ended one
-- closes its press too; this finds the ones a restart cut off in between, and the tickets, which nothing here hears of.
SELECT sqlc.embed(a), CAST(t.project_id AS TEXT) AS project_id FROM play_attempts a
JOIN tickets t ON t.id = a.ticket_id
LEFT JOIN statuses s ON s.id = t.status
WHERE a.open = 1 AND (COALESCE(s.kind, '') = 'done' OR t.finished_at IS NOT NULL
  OR EXISTS (SELECT 1 FROM play_queue q WHERE q.attempts_id != '' AND q.attempts_id = a.id AND q.status IN ('cancelled', 'skipped', 'didnt_run'))
  OR EXISTS (SELECT 1 FROM play_trails r WHERE r.attempts_id != '' AND r.attempts_id = a.id AND r.state = 'interrupted'));

-- name: WhyTicketTakesNoAttempts :one
-- What keeps a press of several attempts off a ticket, read in the write that starts one.
SELECT CAST(COALESCE(s.kind, '') = 'done' OR t.finished_at IS NOT NULL AS INTEGER) AS done,
    CAST(EXISTS (SELECT 1 FROM pipeline_runs p WHERE p.ticket_id = t.id AND p.state IN ('running', 'waiting', 'stopped')) AS INTEGER) AS pipeline
FROM tickets t LEFT JOIN statuses s ON s.id = t.status WHERE t.id = ?;

-- name: WhyAttemptStartsNoRun :one
-- What keeps an attempt from starting, read in the write that records its run.
SELECT CAST(a.kept_trail_id != '' AS INTEGER) AS kept, CAST(COALESCE(s.kind, '') = 'done' OR t.finished_at IS NOT NULL AS INTEGER) AS done
FROM play_attempts a JOIN tickets t ON t.id = a.ticket_id LEFT JOIN statuses s ON s.id = t.status WHERE a.id = ?;

-- name: AttemptsLeftOnTicket :one
SELECT CAST(EXISTS (SELECT 1 FROM play_attempts a WHERE a.ticket_id = ? AND a.open = 1) AS INTEGER);

-- name: CountPlayAttemptQueued :execrows
UPDATE play_attempts SET queued = queued + 1, open = CASE WHEN queued + 1 < wanted THEN 1 ELSE 0 END WHERE id = sqlc.arg(id) AND queued = sqlc.arg(queued);

-- name: MarkQueueItemOfAttempts :exec
UPDATE play_queue SET attempts_id = ?, attempt = ? WHERE id = ?;

-- name: EndPlayAttempts :exec
UPDATE play_attempts SET open = 0 WHERE id = ? AND open = 1;

-- name: KeepPlayAttempt :one
UPDATE play_attempts SET kept_trail_id = sqlc.arg(trail_id), open = 0, rev = rev + 1 WHERE id = sqlc.arg(id) AND kept_trail_id = '' RETURNING rev;

-- name: UnkeepPlayAttempt :one
UPDATE play_attempts SET kept_trail_id = '', rev = rev + 1 WHERE id = ? AND kept_trail_id != '' RETURNING rev, closed_prs;

-- name: SetPlayAttemptsClosedPRs :execrows
UPDATE play_attempts SET closed_prs = ? WHERE id = ? AND rev = ?;

-- name: ArchivePlayAttemptTrails :exec
-- Archives every run of the press but the kept one; with no kept one, brings them all back.
UPDATE play_trails SET archived = CASE WHEN sqlc.arg(kept) = '' OR id = sqlc.arg(kept) THEN 0 ELSE 1 END
WHERE attempts_id != '' AND attempts_id = sqlc.arg(attempts_id);

-- name: NewestAttemptSession :one
-- The agent session of a press's newest run that is not put away, with the thread it ran in.
SELECT conversation_id, harness_session_id FROM play_trails
WHERE attempts_id != '' AND attempts_id = ? AND archived = 0 AND harness_session_id != ''
ORDER BY started_at DESC, id DESC LIMIT 1;

-- name: MoveThreadToAttempt :exec
-- Unless the thread moved on to a session of no attempt since. How far the one before was read says nothing of this one, so
-- that starts over.
UPDATE conversations SET agent_thread_id = sqlc.arg(session_id),
    agent_seen = CASE WHEN agent_seen LIKE '{%' THEN json_set(agent_seen, '$.since', '') ELSE '' END
WHERE conversations.id = sqlc.arg(conversation_id) AND conversations.agent_thread_id != sqlc.arg(session_id)
  AND conversations.agent_thread_id IN (SELECT o.harness_session_id FROM play_trails o WHERE o.attempts_id != '' AND o.attempts_id = sqlc.arg(attempts_id) AND o.harness_session_id != '');
