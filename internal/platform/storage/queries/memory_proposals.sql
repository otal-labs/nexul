-- name: CountOpenMemoryProposals :one
SELECT COUNT(*) FROM memory_proposals WHERE project_id = ? AND state = 'open' AND expires_at > ?;

-- name: InsertMemoryProposal :exec
INSERT INTO memory_proposals (id, workspace_id, project_id, ticket_id, ticket_key, title, when_to_use, body, evidence,
    proposed_by, proposed_via, proposed_at, expires_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetMemoryProposal :one
SELECT * FROM memory_proposals WHERE id = ?;

-- name: ListOpenMemoryProposals :many
SELECT * FROM memory_proposals WHERE project_id = ? AND state = 'open' AND expires_at > ? ORDER BY proposed_at, id;

-- name: DecideMemoryProposal :execrows
UPDATE memory_proposals SET state = ?, memory_id = ?, decided_by = ?, decided_at = ?
WHERE id = ? AND state = 'open' AND expires_at > ?;
