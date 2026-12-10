-- name: CountOpenDocChangeRequests :one
SELECT COUNT(*) FROM doc_change_requests WHERE doc_id = ? AND state = 'open';

-- name: InsertDocChangeRequest :exec
INSERT INTO doc_change_requests (id, doc_id, edits, base_version, proposed_by, proposed_via, proposed_at)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: GetDocChangeRequest :one
SELECT * FROM doc_change_requests WHERE id = ?;

-- name: ListOpenDocChangeRequests :many
SELECT * FROM doc_change_requests WHERE doc_id = ? AND state = 'open' ORDER BY proposed_at, id;

-- name: DecideDocChangeRequest :execrows
UPDATE doc_change_requests SET state = ?, decided_by = ?, decided_at = ?, version = ? WHERE id = ? AND state = 'open';
