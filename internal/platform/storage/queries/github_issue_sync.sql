-- name: GetIssueSync :one
-- The sweeps, webhooks and pushes read it, so an archived workspace's repository has none.
SELECT * FROM github_issue_sync WHERE owner = ? AND repo = ?
  AND NOT EXISTS (SELECT 1 FROM projects p JOIN workspaces w ON w.id = p.workspace_id WHERE p.id = github_issue_sync.project_id AND w.archived_at IS NOT NULL);

-- name: ListIssueSyncsByProject :many
SELECT * FROM github_issue_sync WHERE project_id = ? ORDER BY owner, repo;

-- name: ListEnabledIssueSyncs :many
SELECT * FROM github_issue_sync WHERE enabled = 1
  AND NOT EXISTS (SELECT 1 FROM projects p JOIN workspaces w ON w.id = p.workspace_id WHERE p.id = github_issue_sync.project_id AND w.archived_at IS NOT NULL)
ORDER BY owner, repo;

-- name: PutIssueSync :exec
INSERT INTO github_issue_sync (project_id, owner, repo, label, mode, enabled, last_swept_at)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(owner, repo) DO UPDATE SET
  project_id = excluded.project_id, label = excluded.label, mode = excluded.mode,
  enabled = excluded.enabled, last_swept_at = excluded.last_swept_at;

-- name: SetIssueSyncSwept :execrows
UPDATE github_issue_sync SET last_swept_at = ? WHERE owner = ? AND repo = ?;

-- name: GetIssueLink :one
SELECT * FROM github_issue_links WHERE owner = ? AND repo = ? AND issue_number = ?;

-- name: PutIssueLink :exec
INSERT INTO github_issue_links (owner, repo, issue_number, issue_id, ticket_id, sync_paused, last_inbound_hash, last_outbound_hash, last_ticket_hash, issue_updated_at, linked_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(owner, repo, issue_number) DO UPDATE SET
  issue_id = excluded.issue_id, ticket_id = excluded.ticket_id, sync_paused = excluded.sync_paused,
  last_inbound_hash = excluded.last_inbound_hash, last_outbound_hash = excluded.last_outbound_hash,
  last_ticket_hash = excluded.last_ticket_hash, issue_updated_at = excluded.issue_updated_at;

-- name: DeleteIssueLink :exec
DELETE FROM github_issue_links WHERE owner = ? AND repo = ? AND issue_number = ?;

-- name: GetIssueCommentLink :one
SELECT * FROM github_comment_links WHERE github_comment_id = ?;

-- name: PutIssueCommentLink :exec
INSERT INTO github_comment_links (github_comment_id, message_id, ticket_id) VALUES (?, ?, ?)
ON CONFLICT(github_comment_id) DO NOTHING;

-- name: DeleteIssueCommentLink :exec
DELETE FROM github_comment_links WHERE github_comment_id = ?;

-- name: DeleteIssueCommentLinksByTicket :exec
DELETE FROM github_comment_links WHERE ticket_id = ?;

-- name: GetIssueLinkByTicket :one
SELECT * FROM github_issue_links WHERE ticket_id = ?;

-- name: GetIssueCommentLinkByMessage :one
SELECT * FROM github_comment_links WHERE message_id = ?;

-- name: QueueIssuePush :exec
INSERT INTO github_issue_pushes (ticket_id, owner, repo, create_issue, due_at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT(ticket_id) DO UPDATE SET
  owner = excluded.owner, repo = excluded.repo, create_issue = MAX(create_issue, excluded.create_issue),
  due_at = excluded.due_at, attempts = 0;

-- name: DueIssuePushes :many
SELECT * FROM github_issue_pushes WHERE due_at <= ? ORDER BY due_at, ticket_id LIMIT ?;

-- name: NextIssuePushDue :one
SELECT MIN(due_at) FROM github_issue_pushes;

-- name: DeferIssuePush :exec
UPDATE github_issue_pushes
SET due_at = CASE WHEN due_at = sqlc.arg(was) THEN sqlc.arg(due) ELSE due_at END, tried_at = COALESCE(tried_at, sqlc.narg(tried_at)), attempts = MAX(attempts, CAST(sqlc.arg(attempts) AS INTEGER))
WHERE ticket_id = sqlc.arg(ticket_id);

-- name: DeleteIssuePush :exec
DELETE FROM github_issue_pushes WHERE ticket_id = ? AND due_at = ?;

-- name: QueueCommentPush :exec
INSERT INTO github_comment_pushes (message_id, ticket_id, due_at) VALUES (?, ?, ?)
ON CONFLICT(message_id) DO UPDATE SET due_at = excluded.due_at, attempts = 0;

-- name: DueCommentPushes :many
SELECT * FROM github_comment_pushes WHERE due_at <= ? ORDER BY due_at, message_id LIMIT ?;

-- name: NextCommentPushDue :one
SELECT MIN(due_at) FROM github_comment_pushes;

-- name: DeferCommentPush :exec
UPDATE github_comment_pushes
SET due_at = CASE WHEN due_at = sqlc.arg(was) THEN sqlc.arg(due) ELSE due_at END, tried_at = COALESCE(tried_at, sqlc.narg(tried_at)), attempts = MAX(attempts, CAST(sqlc.arg(attempts) AS INTEGER))
WHERE message_id = sqlc.arg(message_id);

-- name: DeleteCommentPush :exec
DELETE FROM github_comment_pushes WHERE message_id = ? AND due_at = ?;

-- name: GetIssueMerge :one
SELECT * FROM github_issue_merges WHERE ticket_id = ?;

-- name: PutIssueMerge :exec
INSERT INTO github_issue_merges (ticket_id, step, due_at, attempts, comment_id, comment_tried_at, close_tried_at, was_reopened, closed_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(ticket_id) DO UPDATE SET
  step = excluded.step, due_at = excluded.due_at, attempts = excluded.attempts, comment_id = excluded.comment_id,
  comment_tried_at = excluded.comment_tried_at, close_tried_at = excluded.close_tried_at, was_reopened = excluded.was_reopened, closed_at = excluded.closed_at;

-- name: DeleteIssueMerge :exec
DELETE FROM github_issue_merges WHERE ticket_id = ?;

-- name: DueIssueMerges :many
SELECT ticket_id FROM github_issue_merges WHERE due_at <= ? ORDER BY due_at, ticket_id LIMIT ?;

-- name: DeferIssueMerge :exec
UPDATE github_issue_merges SET due_at = ? WHERE ticket_id = ? AND due_at IS NOT NULL;

-- name: NextIssueMergeDue :one
SELECT MIN(due_at) FROM github_issue_merges;
