-- name: CreateCodeReview :exec
INSERT INTO code_reviews (id, pr_number, repo, status, reviewer, created_at) VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(repo, pr_number) DO NOTHING;

-- name: GetCodeReview :one
SELECT * FROM code_reviews WHERE id = ?;

-- name: UpdateCodeReviewStatus :execrows
-- A merge is final: GitHub still takes a review on a merged pull request, and an event may arrive late.
UPDATE code_reviews SET status = ?, reviewer = ? WHERE id = ? AND status <> 'merged';

-- name: ListCodeReviewsByTicket :many
SELECT r.* FROM code_reviews r
JOIN ticket_pr_links l ON l.pr_owner || '/' || l.pr_repo = r.repo AND l.pr_number = r.pr_number
WHERE l.ticket_id = ? ORDER BY r.created_at;

-- name: ListCodeReviewsByTickets :many
SELECT l.ticket_id, r.id, r.pr_number, r.repo, r.status, r.reviewer, r.created_at FROM code_reviews r
JOIN ticket_pr_links l ON l.pr_owner || '/' || l.pr_repo = r.repo AND l.pr_number = r.pr_number
WHERE l.ticket_id IN (sqlc.slice('ticket_ids')) ORDER BY r.created_at;

-- name: ListCodeReviewsByPR :many
SELECT * FROM code_reviews WHERE repo = ? AND pr_number = ? ORDER BY created_at;

-- name: ListCodeReviewChecks :many
SELECT * FROM code_review_checks WHERE review_id IN (sqlc.slice('review_ids')) ORDER BY review_id, name;

-- name: AskedCodeReviewChecks :execrows
UPDATE code_reviews SET checks_asked_at = sqlc.arg(asked_at) WHERE id = sqlc.arg(id) AND checks_asked_at <= sqlc.arg(asked_at);

-- name: DeleteCodeReviewChecks :exec
DELETE FROM code_review_checks WHERE review_id = ?;

-- name: InsertCodeReviewCheck :exec
INSERT INTO code_review_checks (review_id, name, run_id, head_sha, status, conclusion, url) VALUES (?, ?, ?, ?, ?, ?, ?);
