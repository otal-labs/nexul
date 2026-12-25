-- name: ExpireToolApprovals :execrows
UPDATE tool_approvals SET status = 'expired'
WHERE token_id = ? AND tool = ? AND arguments_hash = ? AND status = 'pending' AND expires_at <= sqlc.arg(now);

-- name: InsertToolApproval :execrows
INSERT OR IGNORE INTO tool_approvals (id, token_id, user_id, tool, arguments, arguments_hash, status, created_at, expires_at)
VALUES (?, ?, ?, ?, ?, ?, 'pending', ?, ?);

-- name: GetPendingToolApproval :one
SELECT a.*, p.name AS token_name FROM tool_approvals a JOIN personal_access_tokens p ON p.id = a.token_id
WHERE a.token_id = ? AND a.tool = ? AND a.arguments_hash = ? AND a.status = 'pending';

-- name: GetToolApproval :one
SELECT a.*, p.name AS token_name FROM tool_approvals a JOIN personal_access_tokens p ON p.id = a.token_id WHERE a.id = ?;

-- name: UseToolApproval :execrows
UPDATE tool_approvals SET status = 'used', used_at = sqlc.arg(now)
WHERE id = (
    SELECT u.id FROM tool_approvals u
    WHERE u.token_id = sqlc.arg(token_id) AND u.tool = sqlc.arg(tool) AND u.arguments_hash = sqlc.arg(arguments_hash)
        AND u.status = 'approved' AND u.expires_at > sqlc.arg(now)
        AND EXISTS (SELECT 1 FROM personal_access_tokens p WHERE p.id = u.token_id AND p.revoked_at IS NULL)
    ORDER BY u.decided_at LIMIT 1
) AND status = 'approved';

-- name: DecideToolApproval :execrows
UPDATE tool_approvals SET status = sqlc.arg(status), reason = sqlc.arg(reason), decided_by = sqlc.arg(decided_by),
    decided_at = sqlc.arg(decided_at), expires_at = sqlc.arg(use_by)
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id) AND status = 'pending' AND expires_at > sqlc.arg(now);

-- name: ListToolApprovals :many
SELECT a.*, p.name AS token_name FROM tool_approvals a JOIN personal_access_tokens p ON p.id = a.token_id
WHERE a.user_id = sqlc.arg(user_id) AND (CAST(sqlc.arg(token_id) AS TEXT) = '' OR a.token_id = sqlc.arg(token_id)) AND (CAST(sqlc.arg(waiting_only) AS INTEGER) = 0 OR (a.status = 'pending' AND a.expires_at > sqlc.arg(now)))
ORDER BY a.created_at DESC, a.id DESC LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: CountToolApprovals :one
SELECT COUNT(*) FROM tool_approvals a
WHERE a.user_id = sqlc.arg(user_id) AND (CAST(sqlc.arg(token_id) AS TEXT) = '' OR a.token_id = sqlc.arg(token_id)) AND (CAST(sqlc.arg(waiting_only) AS INTEGER) = 0 OR (a.status = 'pending' AND a.expires_at > sqlc.arg(now)));

-- name: TakeDeniedToolApproval :one
UPDATE tool_approvals SET used_at = sqlc.arg(now)
WHERE id = (
    SELECT d.id FROM tool_approvals d
    WHERE d.token_id = sqlc.arg(token_id) AND d.tool = sqlc.arg(tool) AND d.arguments_hash = sqlc.arg(arguments_hash)
        AND d.status = 'denied' AND d.used_at IS NULL
    ORDER BY d.decided_at LIMIT 1
)
RETURNING reason;

-- name: CountOpenToolApprovals :one
SELECT COUNT(*) FROM tool_approvals WHERE token_id = ? AND status = 'pending' AND expires_at > sqlc.arg(now);

-- name: DenyWaitingToolApprovals :many
UPDATE tool_approvals SET status = 'denied', reason = sqlc.arg(reason), decided_by = sqlc.arg(user_id),
    decided_at = sqlc.arg(decided_at), expires_at = sqlc.arg(now)
WHERE token_id = sqlc.arg(token_id) AND user_id = sqlc.arg(user_id) AND status = 'pending' AND expires_at > sqlc.arg(now)
RETURNING id, tool;
