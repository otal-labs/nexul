-- name: CreateStack :exec
INSERT INTO stacks (id, project_id, name, slug, machine, strategy, compose_path,
    env, docker_network, ports, mounts, command,
    build_repo_owner, build_repo_name, build_branch, build_dockerfile, build_compose_path,
    branch_deploy_rules, derived_from, branch, managed, crash_tickets,
    error_rate_enabled, error_rate_percent, error_rate_minutes, error_rate_min_requests,
    crash_notice_conversation_id, crash_notice_bot_id, template, compose_file, build_machine, require_login, containers_machine,
    build_railpack, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetStack :one
SELECT * FROM stacks WHERE id = ?;

-- name: GetStackBySlugAndMachine :one
SELECT * FROM stacks WHERE slug = ? AND machine = ?;

-- name: ListStacksByName :many
SELECT * FROM stacks WHERE name = ? ORDER BY created_at;

-- name: ListStacksByProject :many
SELECT * FROM stacks WHERE (sqlc.arg(project_id) = '' OR project_id = sqlc.arg(project_id)) ORDER BY name;

-- name: ListStacksByWorkspace :many
SELECT * FROM stacks WHERE project_id IN (SELECT id FROM projects WHERE workspace_id = ?) ORDER BY name;

-- name: ListReachedStacks :many
SELECT * FROM stacks
WHERE derived_from = ''
  AND (sqlc.arg(project_id) = '' OR project_id = sqlc.arg(project_id))
  AND (sqlc.arg(workspace_id) = '' OR project_id IN (SELECT id FROM projects WHERE workspace_id = sqlc.arg(workspace_id)))
  AND (sqlc.arg(all_stacks) = 1
    OR (COALESCE(project_id, '') = '' AND sqlc.arg(anywhere) = 1
        AND (sqlc.arg(all_machines) = 1 OR machine IN (SELECT name FROM machines WHERE id IN (SELECT value FROM json_each(sqlc.arg(machines))))))
    OR (project_id IN (SELECT value FROM json_each(sqlc.arg(project_ids))) AND id NOT IN (SELECT value FROM json_each(sqlc.arg(denied))))
    OR id IN (SELECT value FROM json_each(sqlc.arg(allowed))))
ORDER BY name;

-- name: GetStackRuleScope :one
SELECT COALESCE(s.project_id, '') AS project_id, s.derived_from, s.machine, COALESCE(p.workspace_id, '') AS workspace_id
FROM stacks s LEFT JOIN projects p ON p.id = s.project_id WHERE s.id = ?;

-- name: DeleteStackRules :exec
DELETE FROM permission_overwrites WHERE resource_type = 'stack' AND resource_id = ?;

-- name: ListStacksByBuildRepo :many
SELECT * FROM stacks WHERE derived_from = '' AND build_repo_owner = ? AND build_repo_name = ?
  AND NOT EXISTS (SELECT 1 FROM projects p JOIN workspaces w ON w.id = p.workspace_id WHERE p.id = stacks.project_id AND w.archived_at IS NOT NULL)
  AND NOT EXISTS (SELECT 1 FROM project_repos r JOIN projects rp ON rp.id = r.project_id JOIN projects sp ON sp.id = stacks.project_id
    WHERE lower(r.owner) = lower(stacks.build_repo_owner) AND lower(r.name) = lower(stacks.build_repo_name) AND rp.workspace_id <> sp.workspace_id)
ORDER BY name;

-- name: ListStacksByDerivedFrom :many
SELECT * FROM stacks WHERE derived_from = ? ORDER BY created_at;

-- name: UpdateStack :execrows
UPDATE stacks SET project_id = ?, name = ?, slug = ?, machine = ?, strategy = ?, compose_path = ?,
    env = ?, docker_network = ?, ports = ?, mounts = ?, command = ?,
    build_repo_owner = ?, build_repo_name = ?, build_branch = ?, build_dockerfile = ?, build_compose_path = ?,
    branch_deploy_rules = ?, derived_from = ?, branch = ?, managed = ?, crash_tickets = ?,
    error_rate_enabled = ?, error_rate_percent = ?, error_rate_minutes = ?, error_rate_min_requests = ?,
    crash_notice_conversation_id = ?, crash_notice_bot_id = ?, template = ?, compose_file = ?, build_machine = ?, containers_machine = ?, build_railpack = ?,
    updated_at = ?
WHERE id = ?;

-- name: DeleteStack :execrows
DELETE FROM stacks WHERE id = ?;

-- name: ListUnsealedStackSecrets :many
SELECT id, env, branch_deploy_rules FROM stacks
WHERE (env NOT IN ('{}', '') AND env NOT LIKE 'enc1:%')
   OR (branch_deploy_rules NOT IN ('[]', '') AND branch_deploy_rules NOT LIKE 'enc1:%');

-- name: SetStackSecrets :exec
UPDATE stacks SET env = ?, branch_deploy_rules = ? WHERE id = ?;

-- name: SetStacksRequireLogin :many
UPDATE stacks SET require_login = sqlc.arg(require_login)
WHERE id IN (SELECT value FROM json_each(sqlc.arg(ids))) AND require_login <> sqlc.arg(require_login) RETURNING id;

-- name: SetStackSecretsChanged :execrows
UPDATE stacks SET secrets_changed = ? WHERE id = ?;

-- name: StackPostsNoticesTo :one
SELECT EXISTS (SELECT 1 FROM stacks WHERE id = sqlc.arg(id) AND crash_notice_conversation_id = sqlc.arg(conversation_id) AND crash_notice_bot_id = sqlc.arg(bot_id));

-- name: ListStacksByIDs :many
SELECT * FROM stacks WHERE id IN (SELECT value FROM json_each(sqlc.arg(ids)));
