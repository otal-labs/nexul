-- name: CreateCategory :exec
-- A slot another create took first sends this one to the end, so two creates racing on one list never share a position.
INSERT INTO categories (id, project_id, name, position, color, starts_on, ends_on, created_at, updated_at)
VALUES (sqlc.arg(id), sqlc.arg(project_id), sqlc.arg(name), CASE WHEN EXISTS (SELECT 1 FROM categories o WHERE o.project_id = sqlc.arg(project_id) AND o.position = sqlc.arg(position))
        THEN (SELECT MAX(o.position) + 1 FROM categories o WHERE o.project_id = sqlc.arg(project_id)) ELSE sqlc.arg(position) END, sqlc.arg(color), sqlc.arg(starts_on), sqlc.arg(ends_on), sqlc.arg(created_at), sqlc.arg(updated_at));

-- name: GetCategory :one
SELECT * FROM categories WHERE id = ?;

-- name: ListCategoriesByProject :many
SELECT * FROM categories WHERE project_id = ? ORDER BY position, id;

-- name: ListCategories :many
SELECT * FROM categories ORDER BY project_id, position, id;

-- name: UpdateCategory :execrows
UPDATE categories SET name = ?, color = ?, starts_on = ?, ends_on = ?, updated_at = ? WHERE id = ?;

-- name: AppendCategoryTicketsToUncategorized :exec
-- Runs before the delete: its cards drop into the uncategorized lane, so each column's go after the last card there, in their order.
UPDATE tickets SET position = position + 1 + COALESCE((
    SELECT MAX(o.position) FROM tickets o WHERE o.status = tickets.status AND o.category_id IS NULL), -1)
WHERE tickets.category_id = sqlc.arg(category_id);

-- name: DeleteCategory :execrows
DELETE FROM categories WHERE id = ?;

-- name: ReorderCategoryPosition :execrows
UPDATE categories SET position = ?, updated_at = ? WHERE id = ? AND project_id = ?;

-- name: CountCategoryTickets :one
SELECT COUNT(*) FROM tickets WHERE category_id = ?;

-- name: CategoryCycleClash :many
-- Read inside the write that sets a cycle's days, so two saves at once cannot both land overlapping cycles.
SELECT name, starts_on, ends_on FROM categories
WHERE project_id = sqlc.arg(project_id) AND id != sqlc.arg(id) AND starts_on != ''
  AND starts_on <= sqlc.arg(ends_on) AND ends_on >= sqlc.arg(starts_on)
LIMIT 1;
