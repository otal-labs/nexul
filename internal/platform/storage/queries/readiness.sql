-- Each reads every column this binary expects, so a migrated schema missing one fails readiness, not a user's page.

-- name: ReadinessUsers :many
SELECT * FROM users LIMIT 1;

-- name: ReadinessWorkspaces :many
SELECT * FROM workspaces LIMIT 1;

-- name: ReadinessProjects :many
SELECT * FROM projects LIMIT 1;

-- name: ReadinessTickets :many
SELECT * FROM tickets LIMIT 1;

-- name: ReadinessDocs :many
SELECT * FROM docs LIMIT 1;

-- name: ReadinessMessages :many
SELECT * FROM messages LIMIT 1;
