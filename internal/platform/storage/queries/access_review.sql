-- name: ListAccessReviewPeople :many
-- Stale first: an active account with no sign-in since the cutoff (one never signed in counts from its creation), or
-- holding a live token unused since then; a run's own token is left out, it is revoked when its run ends.
SELECT u.id, u.login, u.name, COALESCE(u.display_name, '') AS display_name, u.avatar_url,
    COALESCE(u.avatar_override_url, '') AS avatar_override_url, u.account_status, u.created_at,
    CAST(COALESCE((SELECT MAX(ss.last_active_at) FROM sessions ss WHERE ss.user_id = u.id), 0) AS INTEGER) AS signed_in_at,
    CAST((SELECT COUNT(*) FROM personal_access_tokens p WHERE p.user_id = u.id AND p.revoked_at IS NULL
        AND (p.expires_at IS NULL OR p.expires_at > sqlc.arg(now)) AND p.run_trail_id = '') AS INTEGER) AS live_tokens,
    CAST(u.account_status = 'active' AND (
        COALESCE((SELECT MAX(ss.last_active_at) FROM sessions ss WHERE ss.user_id = u.id), u.created_at) < sqlc.arg(cutoff)
        OR EXISTS (SELECT 1 FROM personal_access_tokens p WHERE p.user_id = u.id AND p.revoked_at IS NULL
            AND (p.expires_at IS NULL OR p.expires_at > sqlc.arg(now)) AND p.run_trail_id = ''
            AND COALESCE(p.last_used_at, p.created_at) < sqlc.arg(cutoff))) AS INTEGER) AS stale
FROM users u
WHERE u.account_status != 'removed'
ORDER BY stale DESC, signed_in_at, u.login, u.id
LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: CountAccessReviewPeople :one
SELECT COUNT(*) FROM users WHERE account_status != 'removed';

-- name: ListAccessReviewRoles :many
SELECT mr.user_id, w.name AS workspace_name, r.name AS role_name, r.is_owner_role
FROM member_roles mr
JOIN roles r ON r.id = mr.role_id
JOIN workspaces w ON w.id = mr.workspace_id
WHERE mr.user_id IN (sqlc.slice('user_ids'))
ORDER BY mr.user_id, w.name, r.name;

-- name: ListAccessReviewTokens :many
SELECT id, user_id, name, computer_id, oauth_client_id, project_ids, created_at, last_used_at
FROM personal_access_tokens
WHERE user_id IN (sqlc.slice('user_ids')) AND revoked_at IS NULL
    AND (expires_at IS NULL OR expires_at > sqlc.arg(now)) AND run_trail_id = ''
ORDER BY user_id, COALESCE(last_used_at, created_at), id;
