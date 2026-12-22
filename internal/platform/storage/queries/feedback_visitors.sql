-- name: PruneFeedbackVisitors :exec
DELETE FROM feedback_visitors WHERE seen_at < ?;

-- name: PruneFeedbackSignIns :exec
DELETE FROM feedback_sign_ins WHERE created_at < ?;

-- name: DeleteFeedbackShipMail :exec
DELETE FROM feedback_ship_mails WHERE request_id = ? AND client = ?;
