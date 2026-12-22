-- name: InsertPasskey :exec
INSERT INTO user_passkeys (id, user_id, name, rp_id, credential, created_at) VALUES (?, ?, ?, ?, ?, ?);

-- name: GetPasskey :one
SELECT * FROM user_passkeys WHERE id = ?;

-- name: ListPasskeysByUser :many
SELECT * FROM user_passkeys WHERE user_id = ? ORDER BY created_at, id;

-- name: UpdatePasskeyUse :execrows
UPDATE user_passkeys SET credential = ?, last_used_at = ? WHERE id = ?;

-- name: RenamePasskey :execrows
UPDATE user_passkeys SET name = ? WHERE id = ? AND user_id = ?;

-- name: DeletePasskey :execrows
DELETE FROM user_passkeys WHERE id = ? AND user_id = ?;

-- name: CountInstanceOwnerPasskeys :one
-- The passkeys that let an instance Owner in on one domain: an active account holding the Owner role of the workspace.
SELECT COUNT(DISTINCT p.id) FROM user_passkeys p
JOIN users u ON u.id = p.user_id AND u.account_status = 'active'
JOIN member_roles mr ON mr.user_id = p.user_id AND mr.workspace_id = sqlc.arg(workspace_id)
JOIN roles r ON r.id = mr.role_id AND r.is_owner_role = 1
WHERE p.rp_id = sqlc.arg(rp_id);

-- name: CountSingleSignOnOnly :one
SELECT (SELECT COUNT(*) FROM sso_settings WHERE sso_only = 1) + (SELECT COUNT(*) FROM saml_settings WHERE saml_only = 1);
