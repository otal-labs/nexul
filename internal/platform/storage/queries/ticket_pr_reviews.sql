-- name: InsertTicketPRReview :exec
INSERT INTO ticket_pr_reviews (pr_owner, pr_repo, pr_number, head_sha, ticket_id, comment_url, reviewer_id, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: CompleteTicketPRReview :execrows
UPDATE ticket_pr_reviews SET comment_url = ?
WHERE pr_owner = ? AND pr_repo = ? AND pr_number = ? AND head_sha = ? AND comment_url = '';

-- name: ReleaseTicketPRReview :exec
DELETE FROM ticket_pr_reviews WHERE pr_owner = ? AND pr_repo = ? AND pr_number = ? AND head_sha = ? AND comment_url = '';
