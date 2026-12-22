-- name: ListVisualPages :many
-- A project lists at most MaxVisualPages of them.
SELECT path FROM visual_pages WHERE project_id = ? AND removed_at = 0 ORDER BY position;

-- name: RemoveVisualPages :exec
UPDATE visual_pages SET removed_at = sqlc.arg(removed_at) WHERE project_id = sqlc.arg(project_id) AND removed_at = 0;

-- name: SaveVisualPage :exec
INSERT INTO visual_pages (project_id, path, position, created_at) VALUES (?, ?, ?, ?)
ON CONFLICT (project_id, path) DO UPDATE SET position = excluded.position, removed_at = 0;

-- name: VisualPageListed :one
SELECT COUNT(*) FROM visual_pages WHERE project_id = ? AND path = ? AND removed_at = 0;

-- name: SaveVisualPicture :one
-- Answers the row already holding the same pixels, when there is one.
INSERT INTO visual_pictures (id, project_id, pixels, width, height, size, data, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (project_id, pixels) DO UPDATE SET pixels = excluded.pixels
RETURNING id;

-- name: GetVisualPicture :one
SELECT * FROM visual_pictures WHERE id = ?;

-- name: SaveVisualShot :exec
INSERT INTO visual_shots (ticket_id, project_id, path, width, picture_id, compared_to, changed_pixels, deploy_id, deploy_commit, author, by_agent, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (ticket_id, project_id, path, width) DO UPDATE SET picture_id = excluded.picture_id, compared_to = excluded.compared_to,
    changed_pixels = excluded.changed_pixels, deploy_id = excluded.deploy_id, deploy_commit = excluded.deploy_commit,
    author = excluded.author, by_agent = excluded.by_agent, created_at = excluded.created_at;

-- name: ListVisualShots :many
-- Only the listed pages of the project the ticket is in now.
SELECT sqlc.embed(s), p.width AS picture_width, p.height AS picture_height FROM visual_shots s
JOIN tickets t ON t.id = s.ticket_id AND t.project_id = s.project_id
JOIN visual_pages g ON g.project_id = s.project_id AND g.path = s.path AND g.removed_at = 0
JOIN visual_pictures p ON p.id = s.picture_id
WHERE s.ticket_id = ?
ORDER BY g.position, s.width;

-- name: VisualShotPicture :one
SELECT picture_id FROM visual_shots WHERE ticket_id = ? AND project_id = ? AND path = ? AND width = ?;

-- name: ListVisualBaselines :many
-- The current baseline of every listed page and width of a project; the ticket's columns are null once it left the project.
SELECT sqlc.embed(b), p.width AS picture_width, p.height AS picture_height, t.id AS ticket, t.number, t.finished_at, j.prefix
FROM visual_baselines b
JOIN visual_pages g ON g.project_id = b.project_id AND g.path = b.path AND g.removed_at = 0
JOIN visual_pictures p ON p.id = b.picture_id
JOIN projects j ON j.id = b.project_id
LEFT JOIN tickets t ON t.id = b.ticket_id AND t.project_id = b.project_id
WHERE b.project_id = ? AND NOT EXISTS (
    SELECT 1 FROM visual_baselines n WHERE n.project_id = b.project_id AND n.path = b.path AND n.width = b.width AND n.id > b.id)
ORDER BY g.position, b.width;

-- name: CurrentVisualBaseline :many
-- One row, or none before the first approval.
SELECT id, picture_id FROM visual_baselines WHERE project_id = ? AND path = ? AND width = ? ORDER BY id DESC LIMIT 1;

-- name: GetVisualBaseline :one
SELECT * FROM visual_baselines WHERE id = ?;

-- name: CreateVisualBaseline :exec
INSERT INTO visual_baselines (id, project_id, path, width, picture_id, ticket_id, approved_by, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: DeleteVisualBaseline :execrows
DELETE FROM visual_baselines WHERE id = ?;

-- name: TrimVisualBaselines :exec
DELETE FROM visual_baselines WHERE id IN (
    SELECT o.id FROM visual_baselines o WHERE o.project_id = sqlc.arg(project_id) AND o.path = sqlc.arg(path) AND o.width = sqlc.arg(width)
    ORDER BY o.id DESC LIMIT -1 OFFSET sqlc.arg(keep));

-- name: VisualBytes :one
-- What a project's pictures weigh, each once however many tickets show it.
SELECT CAST(COALESCE(SUM(size), 0) AS INTEGER) FROM visual_pictures WHERE project_id = ?;

-- name: DeleteOldestVisualShot :execrows
-- Passes over a shot of a baseline's picture, which would free nothing, and of the picture being kept.
DELETE FROM visual_shots WHERE rowid = (
    SELECT o.rowid FROM visual_shots o WHERE o.project_id = sqlc.arg(project_id) AND o.picture_id <> sqlc.arg(keep)
      AND NOT EXISTS (SELECT 1 FROM visual_baselines b WHERE b.picture_id = o.picture_id)
    ORDER BY o.created_at, o.ticket_id LIMIT 1);

-- name: DeleteOldestSpareVisualBaseline :execrows
-- A baseline a newer one replaced, or one of a page off the list.
DELETE FROM visual_baselines WHERE id = (
    SELECT o.id FROM visual_baselines o JOIN visual_pages g ON g.project_id = o.project_id AND g.path = o.path
    WHERE o.project_id = ? AND (g.removed_at > 0 OR EXISTS (
        SELECT 1 FROM visual_baselines n WHERE n.project_id = o.project_id AND n.path = o.path AND n.width = o.width AND n.id > o.id))
    ORDER BY o.id LIMIT 1);

-- name: DeleteOldVisualShots :execrows
DELETE FROM visual_shots WHERE created_at < ?;

-- name: DeleteOldVisualPages :exec
-- Pages off the list since before then, with their shots and baselines.
DELETE FROM visual_pages WHERE removed_at > 0 AND removed_at < ?;

-- name: DeleteUnusedVisualPictures :exec
-- Pictures no ticket shows and no baseline holds.
DELETE FROM visual_pictures
WHERE NOT EXISTS (SELECT 1 FROM visual_shots s WHERE s.picture_id = visual_pictures.id)
  AND NOT EXISTS (SELECT 1 FROM visual_baselines b WHERE b.picture_id = visual_pictures.id);
