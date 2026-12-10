-- name: CountOpenDocChangeRequests :one
SELECT COUNT(*) FROM doc_change_requests WHERE doc_id = ? AND state = 'open';

-- name: CountOpenDocChangeRequestsByProposer :one
-- The proposer's open requests on docs of the workspace docID is in.
SELECT COUNT(*) FROM doc_change_requests c
JOIN docs d ON d.id = c.doc_id
JOIN projects p ON p.id = d.project_id
WHERE c.proposed_by = sqlc.arg(proposed_by) AND c.state = 'open'
  AND p.workspace_id = (SELECT p2.workspace_id FROM docs d2 JOIN projects p2 ON p2.id = d2.project_id WHERE d2.id = sqlc.arg(doc_id));

-- name: InsertDocChangeRequest :exec
INSERT INTO doc_change_requests (id, doc_id, edits, base_version, proposed_by, proposed_via, proposed_at)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: GetDocChangeRequest :one
SELECT * FROM doc_change_requests WHERE id = ?;

-- name: ListOpenDocChangeRequests :many
SELECT * FROM doc_change_requests WHERE doc_id = ? AND state = 'open' ORDER BY proposed_at, id;

-- name: DecideDocChangeRequest :execrows
UPDATE doc_change_requests SET state = ?, decided_by = ?, decided_at = ?, version = ? WHERE id = ? AND state = 'open';
