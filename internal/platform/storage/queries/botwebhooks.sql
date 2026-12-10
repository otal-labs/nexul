-- name: CreateBotwebhook :exec
INSERT INTO botwebhooks (id, conversation_id, name, avatar, token, created_by, created_at, updated_at, kind, mail_token, mail_senders)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetBotwebhook :one
SELECT * FROM botwebhooks WHERE id = ?;

-- name: ListBotwebhooks :many
SELECT * FROM botwebhooks WHERE conversation_id = ? AND (deleted_at IS NOT NULL) = sqlc.arg(deleted) ORDER BY created_at, id;

-- name: UpdateBotwebhook :execrows
UPDATE botwebhooks SET name = ?, avatar = ?, token = ?, updated_at = ?, deleted_at = ?, deleted_by = ?, mail_token = ?, mail_senders = ? WHERE id = ?;

-- name: CountBotwebhookPost :execrows
UPDATE botwebhooks SET post_count = post_count + 1, last_post_at = ? WHERE id = ? AND deleted_at IS NULL;

-- name: GetBotwebhookByMailToken :one
SELECT * FROM botwebhooks WHERE mail_token = sqlc.arg(token) AND mail_token <> '' AND kind = 'email' AND deleted_at IS NULL;

-- name: AddBotwebhookFilesLeftOut :exec
UPDATE botwebhooks SET
  mail_files_left = CASE WHEN sqlc.arg(at) - mail_files_window >= 3600 THEN sqlc.arg(n) ELSE mail_files_left + sqlc.arg(n) END,
  mail_files_window = CASE WHEN sqlc.arg(at) - mail_files_window >= 3600 THEN sqlc.arg(at) ELSE mail_files_window END
WHERE id = sqlc.arg(id);
