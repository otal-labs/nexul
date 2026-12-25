-- name: CreateProject :exec
-- A slot another create took first sends this one to the end, so two creates racing on one list never share a position.
INSERT INTO projects (id, name, prefix, position, workspace_id, icon, setup_finished, setup_steps, setup_stack_id, setup_env_keys, created_at, updated_at)
VALUES (sqlc.arg(id), sqlc.arg(name), sqlc.arg(prefix), CASE WHEN EXISTS (SELECT 1 FROM projects o WHERE o.workspace_id = sqlc.arg(workspace_id) AND o.position = sqlc.arg(position))
        THEN (SELECT MAX(o.position) + 1 FROM projects o WHERE o.workspace_id = sqlc.arg(workspace_id)) ELSE sqlc.arg(position) END, sqlc.arg(workspace_id), sqlc.arg(icon), sqlc.arg(setup_finished), sqlc.arg(setup_steps), sqlc.arg(setup_stack_id), sqlc.arg(setup_env_keys), sqlc.arg(created_at), sqlc.arg(updated_at));

-- name: InsertProjectCreatorRoleRules :exec
INSERT INTO permission_overwrites (resource_type, resource_id, target, role_id, allow, deny, created_at, updated_at)
SELECT 'project', sqlc.arg(project_id), 'role', mr.role_id, '["projects:open"]', '[]', sqlc.arg(now), sqlc.arg(now)
FROM member_roles mr JOIN roles r ON r.id = mr.role_id
WHERE mr.user_id = sqlc.arg(user_id) AND mr.workspace_id = sqlc.arg(workspace_id) AND r.is_owner_role = 0;

-- name: SeedProjectStatus :exec
INSERT INTO statuses (id, project_id, name, position, kind, icon, created_at, updated_at) VALUES (?, ?, ?, ?, ?, '', ?, ?);

-- name: SeedProjectTicketType :exec
INSERT INTO ticket_types (id, project_id, name, position, color, body_template, created_at, updated_at) VALUES (?, ?, ?, ?, '', ?, ?, ?);

-- name: GetProject :one
SELECT * FROM projects WHERE id = ?;

-- name: ListProjectsByWorkspace :many
SELECT * FROM projects WHERE workspace_id = ? ORDER BY position, id;

-- name: ListProjectIDsByWorkspaces :many
SELECT workspace_id, id FROM projects WHERE workspace_id IN (SELECT value FROM json_each(sqlc.arg(workspace_ids))) ORDER BY workspace_id, position, id;

-- name: ListProjectsByPrefix :many
SELECT * FROM projects WHERE prefix = ? ORDER BY workspace_id, id;

-- name: UpdateProject :execrows
UPDATE projects SET name = ?, prefix = ?, icon = ?, tests_location = ?, updated_at = ? WHERE id = ?;

-- name: UpdateProjectSetup :execrows
UPDATE projects SET setup_finished = ?, setup_steps = ?, setup_stack_id = ?, setup_env_keys = ?, updated_at = ? WHERE id = ?;

-- name: DeleteProjectFolderRules :exec
DELETE FROM permission_overwrites
WHERE resource_type = 'folder' AND resource_id IN (SELECT f.id FROM doc_folders f WHERE f.project_id = ?);

-- name: DeleteProject :execrows
DELETE FROM projects WHERE id = ?;

-- name: ReorderProjectPosition :exec
UPDATE projects SET position = ?, updated_at = ? WHERE id = ?;

-- name: AddProjectRepo :exec
INSERT INTO project_repos (project_id, owner, name, full_name, connector_id, role, github_id, git_host, host_repo_id, hook_version, added_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: RemoveProjectRepo :execrows
DELETE FROM project_repos WHERE owner = ? AND name = ?;

-- name: ListProjectRepos :many
SELECT owner, name, full_name, connector_id, role FROM project_repos WHERE project_id = ? ORDER BY name;

-- name: ListAllProjectRepos :many
SELECT owner, name, full_name, connector_id, role FROM project_repos ORDER BY full_name;

-- name: GetProjectRepoByOwnerAndName :one
-- The git host's names are case-insensitive, so Acme/App is the attachment of acme/app; one attached in both spellings
-- answers with the letters asked for. sqlc names no argument in an ORDER BY, so ?1 and ?2 are the owner and the name.
SELECT project_id, owner, name, full_name, connector_id, role, github_id, host_repo_id, hook_version FROM project_repos WHERE lower(owner) = lower(sqlc.arg(owner)) AND lower(name) = lower(sqlc.arg(name))
ORDER BY owner = ?1 AND name = ?2 DESC LIMIT 1;

-- name: GetProjectRepoByGitHubID :one
SELECT project_id, owner, name, full_name, connector_id, role FROM project_repos WHERE github_id = ?;

-- name: GetProjectRepoOnHost :one
SELECT project_id, owner, name, full_name, connector_id, role, hook_version FROM project_repos WHERE git_host = ? AND host_repo_id = ? AND host_repo_id != 0;

-- name: FillProjectRepoGitHubID :exec
-- Only an attachment with no id yet takes one: an id never moves to another row by name.
UPDATE project_repos SET github_id = ? WHERE lower(owner) = lower(sqlc.arg(owner)) AND lower(name) = lower(sqlc.arg(name)) AND github_id = 0;

-- name: RehomeTicketBoard :execrows
-- Columns, lanes and types are a project's own: a ticket joining another project takes its column of the same kind (its
-- first column when it has none), no lane, and its type of the same name (its first type when none matches).
UPDATE tickets SET
  status = COALESCE(
    (SELECT s.id FROM statuses s WHERE s.project_id = sqlc.arg(project_id)
       AND s.kind = (SELECT o.kind FROM statuses o WHERE o.id = tickets.status) ORDER BY s.position, s.id LIMIT 1),
    (SELECT s.id FROM statuses s WHERE s.project_id = sqlc.arg(project_id)
       ORDER BY CASE s.kind WHEN 'backlog' THEN 0 WHEN 'progress' THEN 1 WHEN 'review' THEN 2 WHEN 'testing' THEN 3 ELSE 4 END, s.position, s.id LIMIT 1),
    tickets.status),
  category_id = NULL,
  type_id = (SELECT y.id FROM ticket_types y WHERE y.project_id = sqlc.arg(project_id)
    ORDER BY y.name = (SELECT o.name FROM ticket_types o WHERE o.id = tickets.type_id) DESC, y.position, y.id LIMIT 1)
WHERE tickets.id = sqlc.arg(id) AND tickets.project_id IS NOT sqlc.arg(project_id);

-- name: MoveTicketProject :execrows
-- A number another ticket of the project holds would leave both without a key that opens them, so the next one is taken.
UPDATE tickets SET revision = revision + 1, project_id = sqlc.arg(project_id),
  number = CASE WHEN EXISTS (SELECT 1 FROM tickets o WHERE o.project_id = sqlc.arg(project_id) AND o.number = tickets.number AND o.id != tickets.id)
    THEN (SELECT MAX(o.number) + 1 FROM tickets o WHERE o.project_id = sqlc.arg(project_id)) ELSE tickets.number END
WHERE tickets.id = sqlc.arg(id);

