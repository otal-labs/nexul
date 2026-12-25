-- An episode's timeline (ADR 0259) reads each source between the episode's window and a (time, id) cursor, newest
-- first. Each list is one statement however long the episode ran, bounded by its limit.

-- name: EpisodeGetOutage :one
SELECT * FROM service_outages WHERE id = ?;

-- name: EpisodeGetErrorRate :one
SELECT * FROM error_rate_episodes WHERE id = ?;

-- name: EpisodeGetDegraded :one
SELECT * FROM degraded_episodes WHERE id = ?;

-- name: EpisodeCrashTicket :one
-- Done is a done-stage column or a legacy done or closed status, as the crash ticket desk reads it.
SELECT t.id, t.project_id, t.title, t.number, t.created_at, p.prefix,
    CAST(t.status IN ('done', 'closed') OR COALESCE(s.kind, '') = 'done' AS INTEGER) AS done
FROM stack_crash_tickets AS c
JOIN tickets AS t ON t.id = c.ticket_id
JOIN projects AS p ON p.id = t.project_id
LEFT JOIN statuses AS s ON s.id = t.status
WHERE c.stack_id = ? AND c.subject = ?;

-- name: EpisodeDeploys :many
SELECT * FROM deploys
WHERE stack_id = sqlc.arg(stack_id) AND created_at >= sqlc.arg(since) AND created_at <= sqlc.arg(until)
    AND (created_at < sqlc.arg(until) OR id < sqlc.arg(before_id))
ORDER BY created_at DESC, id DESC LIMIT sqlc.arg(lim);

-- name: EpisodeTrails :many
SELECT id, workspace_id, project_id, play_id, play_label, starter_id, state, started_at, ended_at FROM play_trails
WHERE target_type = 'stack' AND target_id = sqlc.arg(stack_id) AND started_at >= sqlc.arg(since) AND started_at <= sqlc.arg(until)
    AND (started_at < sqlc.arg(until) OR id < sqlc.arg(before_id))
ORDER BY started_at DESC, id DESC LIMIT sqlc.arg(lim);

-- name: EpisodeTicketComments :many
SELECT m.id, m.author_id, m.author_kind, substr(m.body, 1, 600) AS body, m.created_at FROM messages AS m
WHERE m.conversation_id = (SELECT c.id FROM conversations AS c WHERE c.ticket_id = sqlc.arg(ticket_id))
    AND m.deleted_at IS NULL AND m.created_at >= sqlc.arg(since) AND m.created_at <= sqlc.arg(until)
    AND (m.created_at < sqlc.arg(until) OR m.id < sqlc.arg(before_id))
ORDER BY m.created_at DESC, m.id DESC LIMIT sqlc.arg(lim);

-- name: EpisodeErrorGroups :many
-- A group first seen in the window was seen last at or after its start, which keeps the read on the stack's index.
SELECT id, title, culprit, event_count, first_seen FROM error_groups INDEXED BY idx_error_groups_stack_seen
WHERE stack_id = sqlc.arg(stack_id) AND last_seen >= sqlc.arg(since) AND first_seen >= sqlc.arg(since) AND first_seen <= sqlc.arg(until)
    AND (first_seen < sqlc.arg(until) OR id < sqlc.arg(before_id))
ORDER BY first_seen DESC, id DESC LIMIT sqlc.arg(lim);

-- name: EpisodeSends :many
-- Never the destination's name or address: a line says only that a kind of destination was told.
SELECT n.id, n.event, n.status, n.created_at, d.kind FROM notification_destinations AS d
JOIN notification_deliveries AS n ON n.destination_id = d.id
WHERE d.workspace_id = sqlc.arg(workspace_id) AND n.subject_type = 'stack' AND n.subject_id = sqlc.arg(stack_id)
    AND n.created_at >= sqlc.arg(since) AND n.created_at <= sqlc.arg(until)
    AND (n.created_at < sqlc.arg(until) OR n.id < sqlc.arg(before_id))
ORDER BY n.created_at DESC, n.id DESC LIMIT sqlc.arg(lim);

-- name: EpisodeLesson :one
SELECT id, project_id, title, state, proposed_at FROM memory_proposals WHERE ticket_id = ?;

-- name: EpisodeAcknowledgeOutage :execrows
-- Only an open outage takes one, and a live acknowledgement (at or after live_after) holds, so a second press is a no-op.
UPDATE service_outages SET acknowledged_by = sqlc.arg(by), acknowledged_at = sqlc.arg(at)
WHERE id = sqlc.arg(id) AND ended_at IS NULL AND (acknowledged_at = 0 OR acknowledged_at < sqlc.arg(live_after));

-- name: EpisodeAcknowledgeErrorRate :execrows
UPDATE error_rate_episodes SET acknowledged_by = sqlc.arg(by), acknowledged_at = sqlc.arg(at)
WHERE id = sqlc.arg(id) AND ended_at IS NULL AND (acknowledged_at = 0 OR acknowledged_at < sqlc.arg(live_after));

-- name: EpisodeUnacknowledgeOutage :execrows
UPDATE service_outages SET acknowledged_by = '', acknowledged_at = 0 WHERE id = ? AND ended_at IS NULL AND acknowledged_at > 0;

-- name: EpisodeUnacknowledgeErrorRate :execrows
UPDATE error_rate_episodes SET acknowledged_by = '', acknowledged_at = 0 WHERE id = ? AND ended_at IS NULL AND acknowledged_at > 0;

-- name: EpisodeLinkRetrospectiveOutage :execrows
-- Only over the link the writer read (none, or a doc since trashed), so two writers never both link one.
UPDATE service_outages SET retrospective_doc_id = sqlc.arg(doc_id) WHERE id = sqlc.arg(id) AND retrospective_doc_id = sqlc.arg(was);

-- name: EpisodeLinkRetrospectiveErrorRate :execrows
UPDATE error_rate_episodes SET retrospective_doc_id = sqlc.arg(doc_id) WHERE id = sqlc.arg(id) AND retrospective_doc_id = sqlc.arg(was);

-- name: EpisodeLinkRetrospectiveDegraded :execrows
UPDATE degraded_episodes SET retrospective_doc_id = sqlc.arg(doc_id) WHERE id = sqlc.arg(id) AND retrospective_doc_id = sqlc.arg(was);

-- name: EpisodesOfRetrospective :one
-- The != '' lets each part use its partial index.
SELECT CAST((SELECT COUNT(*) FROM service_outages AS o WHERE o.retrospective_doc_id = sqlc.arg(doc_id) AND o.retrospective_doc_id != '')
    + (SELECT COUNT(*) FROM error_rate_episodes AS e WHERE e.retrospective_doc_id = sqlc.arg(doc_id) AND e.retrospective_doc_id != '')
    + (SELECT COUNT(*) FROM degraded_episodes AS d WHERE d.retrospective_doc_id = sqlc.arg(doc_id) AND d.retrospective_doc_id != '') AS INTEGER);
