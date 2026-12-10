-- name: InsertTicketEvidence :execrows
INSERT INTO ticket_evidence (id, ticket_id, kind, passed, by_agent, author, summary, heads, message_id, attachments, created_at, deploy_id, deploy_commit)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(id) DO NOTHING;

-- name: LatestTicketEvidence :many
SELECT e.id, e.ticket_id, e.kind, e.passed, e.by_agent, e.author, e.summary, e.heads, e.message_id, e.attachments, e.created_at, e.deploy_id, e.deploy_commit
FROM ticket_evidence e
WHERE e.ticket_id IN (sqlc.slice('ids')) AND e.id = (
    SELECT x.id FROM ticket_evidence x LEFT JOIN messages m ON m.id = x.message_id
    WHERE x.ticket_id = e.ticket_id AND x.kind = e.kind AND (x.kind = 'test' OR (m.id IS NOT NULL AND m.deleted_at IS NULL))
    ORDER BY x.created_at DESC, x.id DESC LIMIT 1
);

-- name: LatestTicketEvidenceInProject :many
SELECT e.id, e.ticket_id, e.kind, e.passed, e.by_agent, e.author, e.summary, e.heads, e.message_id, e.attachments, e.created_at, e.deploy_id, e.deploy_commit
FROM ticket_evidence e JOIN tickets t ON t.id = e.ticket_id
WHERE t.project_id = ? AND e.id = (
    SELECT x.id FROM ticket_evidence x LEFT JOIN messages m ON m.id = x.message_id
    WHERE x.ticket_id = e.ticket_id AND x.kind = e.kind AND (x.kind = 'test' OR (m.id IS NOT NULL AND m.deleted_at IS NULL))
    ORDER BY x.created_at DESC, x.id DESC LIMIT 1
);

-- name: TicketOfThread :one
SELECT t.id, t.project_id FROM conversations c JOIN tickets t ON t.id = c.ticket_id WHERE c.id = ?;
