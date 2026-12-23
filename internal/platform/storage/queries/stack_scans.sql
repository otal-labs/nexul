-- name: GetImageScansEnabled :one
SELECT enabled FROM image_scan_settings WHERE id = 1;

-- name: SetImageScansEnabled :exec
INSERT INTO image_scan_settings (id, enabled, updated_by, updated_at) VALUES (1, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET enabled = excluded.enabled, updated_by = excluded.updated_by, updated_at = excluded.updated_at;

-- name: ListDueStackScans :many
-- A branch copy is never due: it is short-lived and runs what its stack does.
SELECT s.id, s.machine FROM stacks s
LEFT JOIN stack_scans c ON c.stack_id = s.id
LEFT JOIN projects p ON p.id = s.project_id
LEFT JOIN workspaces w ON w.id = p.workspace_id
WHERE s.derived_from = '' AND w.archived_at IS NULL AND COALESCE(c.due_at, 0) <= CAST(sqlc.arg(now) AS INTEGER)
  AND EXISTS (SELECT 1 FROM services v WHERE v.stack_id = s.id AND v.container_name <> '')
ORDER BY COALESCE(c.due_at, 0), s.id;

-- name: NextStackScanDue :one
SELECT MIN(due_at) FROM stack_scans WHERE due_at > ?;

-- name: SetStackScanDue :exec
INSERT INTO stack_scans (stack_id, due_at) VALUES (?, ?)
ON CONFLICT (stack_id) DO UPDATE SET due_at = excluded.due_at;

-- name: GetStackScan :one
SELECT * FROM stack_scans WHERE stack_id = ?;

-- name: SaveStackScan :exec
INSERT INTO stack_scans (stack_id, due_at, scanned_at, ended_at, error, list_built_at, list_note, images, left_out)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (stack_id) DO UPDATE SET due_at = excluded.due_at, scanned_at = excluded.scanned_at, ended_at = excluded.ended_at,
    error = excluded.error, list_built_at = excluded.list_built_at, list_note = excluded.list_note, images = excluded.images, left_out = excluded.left_out;

-- name: ListAllStackFindings :many
SELECT * FROM stack_findings WHERE stack_id = ?;

-- name: SaveStackFinding :exec
INSERT INTO stack_findings (id, stack_id, image, vulnerability, package, kind, installed, fixed, severity, place, url, first_seen_at, last_seen_at, gone, told_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (stack_id, image, vulnerability, package) DO UPDATE SET kind = excluded.kind, installed = excluded.installed, fixed = excluded.fixed,
    severity = excluded.severity, place = excluded.place, url = excluded.url, last_seen_at = excluded.last_seen_at, gone = excluded.gone, told_at = excluded.told_at;

-- name: DropOldStackFindings :exec
DELETE FROM stack_findings WHERE stack_id = ? AND gone = 1 AND last_seen_at < ?;

-- name: PageStackFindings :many
SELECT * FROM stack_findings WHERE stack_id = sqlc.arg(stack_id) AND gone = 0 AND (accepted_at IS NOT NULL) = CAST(sqlc.arg(accepted) AS INTEGER)
ORDER BY place, id LIMIT sqlc.arg(limit) OFFSET sqlc.arg(offset);

-- name: CountStackFindings :many
SELECT severity, accepted_at IS NOT NULL AS accepted, fixed <> '' AS fixable, COUNT(*) AS findings
FROM stack_findings WHERE stack_id = ? AND gone = 0 GROUP BY 1, 2, 3;

-- name: AcceptStackFinding :execrows
UPDATE stack_findings SET accepted_at = ?, accepted_by = ?, accepted_reason = ? WHERE id = ? AND stack_id = ?;

-- name: ListStacksWithVulnerability :many
SELECT DISTINCT stack_id FROM stack_findings
WHERE stack_id IN (SELECT value FROM json_each(sqlc.arg(stack_ids))) AND gone = 0 AND vulnerability = sqlc.arg(vulnerability) COLLATE NOCASE;
