-- name: GetStackCredential :one
SELECT sqlc.embed(c), COALESCE(u.login, '') AS granter_login, CAST(COALESCE(u.account_status, '') <> 'active' AS INTEGER) AS granter_closed
FROM stack_credentials c LEFT JOIN users u ON u.id = c.granted_by WHERE c.stack_id = ?;

-- name: SaveStackCredential :execrows
-- Only for a base stack that is still in the project the rights were checked in.
INSERT INTO stack_credentials (stack_id, project_id, granted_by, rights, conversation_id, created_at, updated_at)
SELECT s.id, s.project_id, sqlc.arg(granted_by), sqlc.arg(rights), sqlc.arg(conversation_id), sqlc.arg(at), sqlc.arg(at)
FROM stacks s WHERE s.id = sqlc.arg(stack_id) AND s.project_id = sqlc.arg(project_id) AND s.derived_from = ''
ON CONFLICT (stack_id) DO UPDATE SET project_id = excluded.project_id, granted_by = excluded.granted_by,
    rights = excluded.rights, conversation_id = excluded.conversation_id, updated_at = excluded.updated_at;

-- name: DeleteStackCredential :exec
-- Its tokens go with it.
DELETE FROM stack_credentials WHERE stack_id = ?;

-- name: DeleteStackCredentialsOfMember :exec
-- A stack may do no more than whoever gave it its access, which is nothing in a workspace they left.
DELETE FROM stack_credentials WHERE granted_by = sqlc.arg(user_id) AND project_id IN (SELECT id FROM projects WHERE workspace_id = sqlc.arg(workspace_id));

-- name: DeleteStackCredentialOfMoved :exec
-- The rights were given in the project the stack was in, by someone who may hold none in the next.
DELETE FROM stack_credentials WHERE stack_id = sqlc.arg(stack_id) AND project_id IS NOT sqlc.narg(project_id);

-- name: ListStackTokens :many
-- A stack never has more than two: the serving deploy's and the one under way's.
SELECT id, deploy_id, created_at, last_used_at FROM stack_tokens WHERE stack_id = ? ORDER BY created_at DESC, id DESC LIMIT 2;

-- name: DeleteStackTokenOfDeploy :exec
DELETE FROM stack_tokens WHERE deploy_id = ?;

-- name: DeleteOtherStackTokens :exec
-- A healthy deploy's containers have replaced every earlier one's.
DELETE FROM stack_tokens WHERE deploy_id <> sqlc.arg(deploy_id) AND stack_id = (SELECT d.stack_id FROM deploys d WHERE d.id = sqlc.arg(deploy_id));

-- name: CreateStackToken :execrows
-- None for a deploy that has ended, a branch copy, or a stack whose access is off or was given in another project.
INSERT INTO stack_tokens (id, stack_id, deploy_id, token_hash, created_at)
SELECT sqlc.arg(id), c.stack_id, d.id, sqlc.arg(token_hash), sqlc.arg(created_at)
FROM deploys d JOIN stacks s ON s.id = d.stack_id JOIN stack_credentials c ON c.stack_id = s.id AND c.project_id = s.project_id
WHERE d.id = sqlc.arg(deploy_id) AND d.status IN ('pending', 'running') AND s.derived_from = '';

-- name: StackTokenByHash :one
-- Nothing for a stack that moved, an archived workspace or a giver whose account is not active; what the giver may still
-- do is asked of each request. A channel that is no longer in the project's workspace answers empty.
SELECT t.id, t.last_used_at, c.stack_id, c.project_id, c.granted_by, c.rights, s.name AS stack_name, p.workspace_id,
    CAST(COALESCE((SELECT cv.id FROM conversations cv WHERE cv.id = c.conversation_id AND cv.workspace_id = p.workspace_id), '') AS TEXT) AS conversation_id
FROM stack_tokens t
JOIN stack_credentials c ON c.stack_id = t.stack_id
JOIN stacks s ON s.id = c.stack_id AND s.project_id = c.project_id AND s.derived_from = ''
JOIN projects p ON p.id = c.project_id
JOIN workspaces w ON w.id = p.workspace_id AND w.archived_at IS NULL
JOIN users u ON u.id = c.granted_by AND u.account_status = 'active'
WHERE t.token_hash = ?;

-- name: TouchStackToken :exec
UPDATE stack_tokens SET last_used_at = ? WHERE id = ?;

-- name: CountStackWrite :execrows
-- No row is a stack past its cap for the day; the count and the check are one write, so writes at once can't pass it.
UPDATE stack_credentials SET writes = CASE WHEN writes_day = sqlc.arg(day) THEN writes + 1 ELSE 1 END, writes_day = sqlc.arg(day)
WHERE stack_id = sqlc.arg(stack_id) AND (writes_day <> sqlc.arg(day) OR writes < sqlc.arg(cap));
