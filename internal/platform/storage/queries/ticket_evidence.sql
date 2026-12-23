-- name: InsertTicketEvidence :execrows
INSERT INTO ticket_evidence (id, ticket_id, kind, passed, by_agent, author, summary, heads, message_id, attachments, created_at, deploy_id, deploy_commit, note, classification, classified_by, classified_by_person)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(id) DO NOTHING;

-- name: LatestTicketEvidence :many
-- Picks each ticket's two rows once: asked per evidence row, a ticket's whole history would be read for each of its rows.
SELECT e.id, e.ticket_id, e.kind, e.passed, e.by_agent, e.author, e.summary, e.heads, e.message_id, e.attachments, e.created_at, e.deploy_id, e.deploy_commit, e.note, e.classification, e.classified_by, e.classified_by_person
FROM tickets t CROSS JOIN ticket_evidence e ON e.id IN (
    (SELECT x.id FROM ticket_evidence x WHERE x.ticket_id = t.id AND x.kind = 'test' ORDER BY x.created_at DESC, x.id DESC LIMIT 1),
    (SELECT x.id FROM ticket_evidence x JOIN messages m ON m.id = x.message_id WHERE x.ticket_id = t.id AND x.kind = 'note' AND m.deleted_at IS NULL ORDER BY x.created_at DESC, x.id DESC LIMIT 1))
WHERE t.id IN (sqlc.slice('ids'));

-- name: LatestTicketEvidenceInProject :many
-- Of the tickets with a test result and a note, the only ones that can be proven: most tickets have notes and no test.
-- done_body is the ticket's body only where it may hold a Definition of done, so the board reads no other body.
SELECT sqlc.embed(e), CAST(CASE WHEN instr(lower(t.body), 'definition of done') > 0 THEN t.body ELSE '' END AS TEXT) AS done_body
FROM tickets t CROSS JOIN ticket_evidence e ON e.id IN (
    (SELECT x.id FROM ticket_evidence x WHERE x.ticket_id = t.id AND x.kind = 'test' ORDER BY x.created_at DESC, x.id DESC LIMIT 1),
    (SELECT x.id FROM ticket_evidence x JOIN messages m ON m.id = x.message_id WHERE x.ticket_id = t.id AND x.kind = 'note' AND m.deleted_at IS NULL ORDER BY x.created_at DESC, x.id DESC LIMIT 1))
WHERE t.id IN (SELECT r.ticket_id FROM ticket_evidence r WHERE r.kind = 'test')
  AND EXISTS (SELECT 1 FROM ticket_evidence n WHERE n.ticket_id = t.id AND n.kind = 'note')
  AND t.project_id = ?;

-- name: TicketTestHistory :many
-- Served by idx_ticket_evidence_ticket; a ticket tested more than a hundred times shows its newest hundred.
SELECT e.id, e.ticket_id, e.kind, e.passed, e.by_agent, e.author, e.summary, e.heads, e.message_id, e.attachments, e.created_at, e.deploy_id, e.deploy_commit, e.note, e.classification, e.classified_by, e.classified_by_person
FROM ticket_evidence e
WHERE e.ticket_id = ? AND e.kind = 'test'
ORDER BY e.created_at DESC, e.id DESC LIMIT 100;

-- name: TicketTestBefore :many
-- The test result just before one, by (created_at, id); served by idx_ticket_evidence_ticket.
SELECT e.id, e.ticket_id, e.kind, e.passed, e.by_agent, e.author, e.summary, e.heads, e.message_id, e.attachments, e.created_at, e.deploy_id, e.deploy_commit, e.note, e.classification, e.classified_by, e.classified_by_person
FROM ticket_evidence e
WHERE e.ticket_id = sqlc.arg(ticket_id) AND e.kind = 'test'
  AND (e.created_at < sqlc.arg(created_at) OR (e.created_at = sqlc.arg(created_at) AND e.id < sqlc.arg(id)))
ORDER BY e.created_at DESC, e.id DESC LIMIT 1;

-- name: TicketTestAfter :many
-- The test result just after one, by (created_at, id); served by idx_ticket_evidence_ticket.
SELECT e.id, e.ticket_id, e.kind, e.passed, e.by_agent, e.author, e.summary, e.heads, e.message_id, e.attachments, e.created_at, e.deploy_id, e.deploy_commit, e.note, e.classification, e.classified_by, e.classified_by_person
FROM ticket_evidence e
WHERE e.ticket_id = sqlc.arg(ticket_id) AND e.kind = 'test'
  AND (e.created_at > sqlc.arg(created_at) OR (e.created_at = sqlc.arg(created_at) AND e.id > sqlc.arg(id)))
ORDER BY e.created_at, e.id LIMIT 1;

-- name: TicketOfThread :one
SELECT t.id, t.project_id FROM conversations c JOIN tickets t ON t.id = c.ticket_id WHERE c.id = ?;

-- name: TicketTestLabel :one
-- A failed test result's label provenance; only a failed result takes a label.
SELECT classified_by_person FROM ticket_evidence WHERE id = ? AND ticket_id = ? AND kind = 'test' AND passed = 0;

-- name: ClassifyTicketTest :exec
UPDATE ticket_evidence SET classification = sqlc.arg(classification), classified_by = sqlc.arg(classified_by),
    classified_by_person = sqlc.arg(classified_by_person)
WHERE id = sqlc.arg(id) AND ticket_id = sqlc.arg(ticket_id);
