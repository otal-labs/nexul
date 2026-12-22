-- name: GetStackOwnership :one
SELECT owner_id, owner_role_id, rules, codeowners FROM stack_ownership WHERE stack_id = ?;

-- name: UpsertStackOwnership :exec
INSERT INTO stack_ownership (stack_id, owner_id, owner_role_id, rules, codeowners, updated_at) VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(stack_id) DO UPDATE SET owner_id = excluded.owner_id, owner_role_id = excluded.owner_role_id, rules = excluded.rules,
    codeowners = excluded.codeowners, updated_at = excluded.updated_at;

-- name: ListLoginsByUserIDs :many
SELECT id, login FROM users WHERE id IN (SELECT value FROM json_each(sqlc.arg(user_ids))) AND account_status = 'active';

-- name: ListUsersByGitHubLogins :many
SELECT lower(login) AS github_login, user_id FROM user_identities
WHERE provider = 'github' AND lower(login) IN (SELECT lower(value) FROM json_each(sqlc.arg(logins)));
