-- name: GetStatusPage :one
SELECT * FROM status_pages WHERE project_id = ?;

-- name: GetStatusPageBySite :one
SELECT p.* FROM status_pages p
JOIN projects pr ON pr.id = p.project_id
JOIN workspaces w ON w.id = pr.workspace_id
WHERE p.site = ? AND p.site <> '' AND w.archived_at IS NULL;

-- name: UpsertStatusPage :exec
INSERT INTO status_pages (project_id, site, title, version, updated_by, updated_at) VALUES (?, ?, ?, 1, ?, ?)
ON CONFLICT (project_id) DO UPDATE SET site = excluded.site, title = excluded.title, version = version + 1,
    updated_by = excluded.updated_by, updated_at = excluded.updated_at;

-- name: TouchStatusPage :execrows
UPDATE status_pages SET version = version + 1, updated_by = ?, updated_at = ? WHERE project_id = ?;

-- name: DeleteStatusPageStacks :exec
DELETE FROM status_page_stacks WHERE project_id = ?;

-- name: InsertStatusPageStack :exec
INSERT INTO status_page_stacks (project_id, stack_id, name, position) VALUES (?, ?, ?, ?);

-- name: ListStatusPageStacks :many
SELECT l.stack_id, l.name FROM status_page_stacks l
JOIN stacks s ON s.id = l.stack_id AND s.project_id = l.project_id
WHERE l.project_id = ? ORDER BY l.position, l.stack_id;

-- name: UpsertStatusPageNote :exec
INSERT INTO status_page_notes (project_id, incident_id, summary, updated_by, updated_at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (project_id, incident_id) DO UPDATE SET summary = excluded.summary, updated_by = excluded.updated_by,
    updated_at = excluded.updated_at;

-- name: DeleteStatusPageNote :exec
DELETE FROM status_page_notes WHERE project_id = ? AND incident_id = ?;

-- name: ListStatusPageNotes :many
SELECT incident_id, summary, updated_at FROM status_page_notes
WHERE project_id = sqlc.arg(project_id) AND incident_id IN (SELECT value FROM json_each(sqlc.arg(incident_ids)));

-- name: ListStatusStretches :many
-- A page's listed stacks' stretches: every open one first, then those that ended since, newest first, so an incident
-- that began before the window keeps its first stretch's id. Each source is searched by (stack, ended_at), never with
-- an OR, which lets the planner scan a table.
WITH listed AS (
    SELECT l.stack_id FROM status_page_stacks l
    JOIN stacks s ON s.id = l.stack_id AND s.project_id = l.project_id
    WHERE l.project_id = sqlc.arg(project_id)
)
SELECT kind, id, stack_id, started_at, ended_at FROM (
    SELECT 'outage' AS kind, o.id, o.stack_id, o.started_at, o.ended_at FROM service_outages o INDEXED BY idx_service_outages_stack_ended
    WHERE o.stack_id IN (SELECT stack_id FROM listed) AND o.ended_at >= sqlc.arg(since)
    UNION ALL
    SELECT 'outage', o.id, o.stack_id, o.started_at, o.ended_at FROM service_outages o INDEXED BY idx_service_outages_stack_ended
    WHERE o.stack_id IN (SELECT stack_id FROM listed) AND o.ended_at IS NULL
    UNION ALL
    SELECT 'error_rate', e.id, e.stack_id, e.started_at, e.ended_at FROM error_rate_episodes e
    WHERE e.stack_id IN (SELECT stack_id FROM listed) AND e.ended_at >= sqlc.arg(since)
    UNION ALL
    SELECT 'error_rate', e.id, e.stack_id, e.started_at, e.ended_at FROM error_rate_episodes e
    WHERE e.stack_id IN (SELECT stack_id FROM listed) AND e.ended_at IS NULL
    UNION ALL
    SELECT 'degraded', d.id, d.stack_id, d.started_at, d.ended_at FROM degraded_episodes d
    WHERE d.stack_id IN (SELECT stack_id FROM listed) AND d.ended_at >= sqlc.arg(since)
    UNION ALL
    SELECT 'degraded', d.id, d.stack_id, d.started_at, d.ended_at FROM degraded_episodes d
    WHERE d.stack_id IN (SELECT stack_id FROM listed) AND d.ended_at IS NULL
    UNION ALL
    SELECT 'check', c.id, c.stack_id, c.started_at, c.ended_at FROM stack_check_episodes c
    WHERE c.stack_id IN (SELECT stack_id FROM listed) AND c.ended_at >= sqlc.arg(since)
    UNION ALL
    SELECT 'check', k.episode_id, k.stack_id, k.failing_since, NULL FROM stack_checks k
    WHERE k.stack_id IN (SELECT stack_id FROM listed) AND k.enabled = 1 AND k.failing_since IS NOT NULL
)
ORDER BY ended_at IS NULL DESC, started_at DESC, id LIMIT sqlc.arg(max_rows);

-- name: InsertCheckEpisode :exec
INSERT OR IGNORE INTO stack_check_episodes (id, check_id, stack_id, started_at, ended_at) VALUES (?, ?, ?, ?, ?);
