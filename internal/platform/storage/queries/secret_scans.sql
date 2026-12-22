-- name: GetSecretScan :one
-- A push reads it, so an archived workspace's repository has none.
SELECT * FROM secret_scans WHERE owner = ? AND repo = ?
  AND NOT EXISTS (SELECT 1 FROM projects p JOIN workspaces w ON w.id = p.workspace_id WHERE p.id = secret_scans.project_id AND w.archived_at IS NOT NULL);

-- name: ListSecretScansByProject :many
SELECT * FROM secret_scans WHERE project_id = ? ORDER BY owner, repo;

-- name: PutSecretScan :exec
INSERT INTO secret_scans (project_id, owner, repo, enabled, changed_by, changed_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(owner, repo) DO UPDATE SET
  project_id = excluded.project_id, enabled = excluded.enabled, changed_by = excluded.changed_by, changed_at = excluded.changed_at;

-- name: MarkSecretScanned :exec
UPDATE secret_scans SET scanned_commit = ?, scanned_at = ? WHERE owner = ? AND repo = ?;

-- name: SkipSecretScan :exec
UPDATE secret_scans SET skipped = skipped + 1, skip_reason = ? WHERE owner = ? AND repo = ?;

-- name: InsertSecretFinding :execrows
INSERT INTO secret_findings (id, project_id, owner, repo, commit_sha, path, line, kind, held, excerpt, found_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(owner, repo, commit_sha, path, line, kind) DO NOTHING;

-- name: ListSecretFindings :many
SELECT f.*, COALESCE(u.login, '') AS dismissed_by_login FROM secret_findings f
LEFT JOIN users u ON u.id = f.dismissed_by
WHERE f.project_id = sqlc.arg(project_id) AND f.owner = sqlc.arg(owner) AND f.repo = sqlc.arg(repo)
  AND (sqlc.arg(dismissed) = 1 OR f.dismissed_at IS NULL)
ORDER BY f.found_at DESC, f.path, f.line
LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: CountSecretFindings :one
SELECT COUNT(*) FROM secret_findings
WHERE project_id = sqlc.arg(project_id) AND owner = sqlc.arg(owner) AND repo = sqlc.arg(repo)
  AND (sqlc.arg(dismissed) = 1 OR dismissed_at IS NULL);

-- name: CountOpenSecretFindingsByProject :many
SELECT owner, repo, COUNT(*) AS open FROM secret_findings
WHERE project_id = ? AND dismissed_at IS NULL GROUP BY owner, repo;

-- name: GetSecretFinding :one
SELECT f.*, COALESCE(u.login, '') AS dismissed_by_login FROM secret_findings f
LEFT JOIN users u ON u.id = f.dismissed_by WHERE f.id = ?;

-- name: DismissSecretFinding :execrows
UPDATE secret_findings SET dismissed_by = ?, dismiss_reason = ?, dismissed_at = ? WHERE id = ?;

-- name: RestoreSecretFinding :execrows
UPDATE secret_findings SET dismissed_by = '', dismiss_reason = '', dismissed_at = NULL WHERE id = ?;
