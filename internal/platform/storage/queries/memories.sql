-- name: CreateMemory :exec
INSERT INTO memories (id, workspace_id, project_id, kind, title, when_to_use, body, always_included, footer, version, created_by, created_at, updated_by, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetMemory :one
SELECT sqlc.embed(memories), (SELECT MAX(r.read_at) FROM trail_memory_reads r WHERE r.memory_id = memories.id) AS last_read_at
FROM memories WHERE id = ?;

-- name: ListMemoriesByWorkspace :many
SELECT sqlc.embed(memories), (SELECT MAX(r.read_at) FROM trail_memory_reads r WHERE r.memory_id = memories.id) AS last_read_at
FROM memories WHERE workspace_id = ? ORDER BY project_id, created_at;

-- name: ListMemoryTitles :many
SELECT id, project_id, title, updated_at, published_version, published_title FROM memories WHERE workspace_id = ?;

-- name: ListMemoriesByProject :many
SELECT sqlc.embed(memories), (SELECT MAX(r.read_at) FROM trail_memory_reads r WHERE r.memory_id = memories.id) AS last_read_at
FROM memories WHERE project_id = ? ORDER BY created_at;

-- name: ListMemoriesPage :many
-- Every column but the two bodies, which no list shows; body_ahead is what they were still needed for.
SELECT id, workspace_id, project_id, title, when_to_use, always_included, version, created_by, created_at, updated_by, updated_at, kind, footer,
       published_version, published_title, published_when_to_use, published_always_included, published_footer, published_by, published_at,
       CAST(CASE WHEN version > published_version THEN body <> published_body ELSE 0 END AS INTEGER) AS body_ahead,
       (SELECT MAX(r.read_at) FROM trail_memory_reads r WHERE r.memory_id = memories.id) AS last_read_at
FROM memories WHERE project_id = ? AND published_version > 0 ORDER BY created_at, id LIMIT ? OFFSET ?;

-- name: CountMemoriesByProject :one
SELECT COUNT(*) FROM memories WHERE project_id = ? AND published_version > 0;

-- name: UpdateMemory :execrows
UPDATE memories SET title = ?, when_to_use = ?, body = ?, always_included = ?, footer = ?, version = ?, updated_by = ?, updated_at = ? WHERE id = ?;

-- name: DeleteMemory :execrows
DELETE FROM memories WHERE id = ?;

-- name: InsertMemoryVersion :exec
-- A version is a draft until PublishNewestMemoryVersion says otherwise, in the same write for a save that publishes.
INSERT INTO memory_versions (id, memory_id, version, title, when_to_use, body, always_included, author_id, author_via, editor_ids, words_added, words_removed, restored_from, created_at, draft)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1);

-- name: ListMemoryVersionSummaries :many
SELECT version, title, author_via, editor_ids, words_added, words_removed, restored_from, created_at, draft FROM memory_versions WHERE memory_id = ? ORDER BY version DESC;

-- name: GetMemoryVersion :one
SELECT id, memory_id, version, title, when_to_use, body, always_included, author_id, author_via, editor_ids, created_at, draft
FROM memory_versions WHERE memory_id = ? AND version = ?;

-- name: ListMemoryVersionNumbers :many
SELECT version FROM memory_versions WHERE memory_id = ? ORDER BY version;

-- name: SetMemoryVersionSize :exec
UPDATE memory_versions SET words_added = ?, words_removed = ? WHERE memory_id = ? AND version = ?;

-- name: MemoryMatchesLatestVersion :one
SELECT EXISTS(
    SELECT 1 FROM memory_versions v
    WHERE v.memory_id = sqlc.arg(for_memory) AND v.title = sqlc.arg(want_title) AND v.when_to_use = sqlc.arg(want_when_to_use)
      AND v.body = sqlc.arg(want_body) AND v.always_included = sqlc.arg(want_always_included)
      AND v.version = (SELECT MAX(l.version) FROM memory_versions l WHERE l.memory_id = sqlc.arg(for_memory))
);

-- name: PruneMemoryVersions :exec
DELETE FROM memory_versions
WHERE memory_versions.memory_id = sqlc.arg(for_memory)
  AND memory_versions.version NOT IN (
    SELECT k.version FROM memory_versions k WHERE k.memory_id = sqlc.arg(for_memory) ORDER BY k.version DESC LIMIT sqlc.arg(keep)
  );

-- name: DeleteMemoryVersionsBetween :exec
DELETE FROM memory_versions WHERE memory_id = sqlc.arg(for_memory) AND version > sqlc.arg(after) AND version < sqlc.arg(before);

-- name: GetMemoryByProjectKind :one
SELECT * FROM memories WHERE project_id = ? AND kind = ?;

-- name: GetInterviewTemplate :one
SELECT * FROM interview_templates WHERE workspace_id = ?;

-- name: UpsertInterviewTemplate :exec
INSERT INTO interview_templates (workspace_id, body, updated_by, updated_at) VALUES (?, ?, ?, ?)
ON CONFLICT (workspace_id) DO UPDATE SET body = excluded.body, updated_by = excluded.updated_by, updated_at = excluded.updated_at;

-- name: DeleteInterviewTemplate :exec
DELETE FROM interview_templates WHERE workspace_id = ?;

-- name: PublishMemory :execrows
UPDATE memories SET published_version = version, published_title = title, published_when_to_use = when_to_use,
    published_body = body, published_always_included = always_included, published_footer = footer, published_by = sqlc.arg(published_by), published_at = sqlc.arg(published_at)
WHERE id = sqlc.arg(id);

-- name: PublishNewestMemoryVersion :exec
-- The newest kept version reads as the working copy, though a save that changed no text left it a lower number.
UPDATE memory_versions SET draft = 0
WHERE memory_versions.memory_id = sqlc.arg(for_memory) AND draft = 1 AND version = (SELECT MAX(n.version) FROM memory_versions n WHERE n.memory_id = sqlc.arg(for_memory));


-- name: MemoryReviewRequired :one
SELECT EXISTS(SELECT 1 FROM memory_review_projects WHERE project_id = ?);

-- name: TurnOnMemoryReview :exec
INSERT INTO memory_review_projects (project_id, turned_on_by, turned_on_at) VALUES (?, ?, ?) ON CONFLICT (project_id) DO NOTHING;

-- name: TurnOffMemoryReview :exec
DELETE FROM memory_review_projects WHERE project_id = ?;
