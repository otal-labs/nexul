-- name: CreateRelease :exec
INSERT INTO releases (id, project_id, name, released_on, state, notes_doc_id, archived, created_by, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetRelease :one
SELECT * FROM releases WHERE id = ?;

-- name: GetReleaseByNotesDoc :one
SELECT * FROM releases WHERE notes_doc_id = ? AND notes_doc_id <> '' LIMIT 1;

-- name: DeleteRelease :execrows
-- Its tickets leave it by cascade.
DELETE FROM releases WHERE id = ?;

-- name: CountReleases :one
SELECT COUNT(*) FROM releases WHERE project_id = ? AND archived = ?;

-- name: PageReleases :many
SELECT * FROM releases WHERE project_id = ? AND archived = ? ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?;

-- name: UpdateRelease :execrows
UPDATE releases SET name = ?, released_on = ?, state = ?, notes_doc_id = ?, archived = ?, updated_at = ? WHERE id = ?;

-- name: GetTicketRelease :one
SELECT release_id FROM release_tickets WHERE ticket_id = ?;

-- name: SetTicketRelease :exec
INSERT INTO release_tickets (ticket_id, release_id, added_at) VALUES (?, ?, ?)
ON CONFLICT (ticket_id) DO UPDATE SET release_id = excluded.release_id, added_at = excluded.added_at;

-- name: DeleteTicketRelease :exec
DELETE FROM release_tickets WHERE ticket_id = ?;

-- name: ReleaseProjectsShareWorkspace :one
SELECT COUNT(DISTINCT workspace_id) = 1 FROM projects WHERE id IN (sqlc.arg(a), sqlc.arg(b));

-- name: SearchReleasesInWorkspace :many
SELECT r.* FROM releases r JOIN projects p ON p.id = r.project_id
WHERE p.workspace_id = sqlc.arg(workspace_id) AND r.archived = 0 AND instr(lower(r.name), sqlc.arg(needle)) > 0
ORDER BY r.updated_at DESC, r.id DESC
LIMIT sqlc.arg(row_limit);

-- name: DeleteTicketReleaseOutsideWorkspace :execrows
-- A ticket moved to another workspace leaves a release of its old one, which would otherwise list it.
DELETE FROM release_tickets WHERE ticket_id = sqlc.arg(ticket_id) AND release_id NOT IN (
    SELECT r.id FROM releases r JOIN projects p ON p.id = r.project_id
    WHERE p.workspace_id = (SELECT np.workspace_id FROM projects np WHERE np.id = sqlc.arg(project_id)));
