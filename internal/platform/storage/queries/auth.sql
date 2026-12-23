-- name: CountUsers :one
SELECT COUNT(*) FROM users;

-- name: InsertUser :exec
INSERT INTO users (id, login, name, avatar_url, first_login_done, created_at, updated_at)
VALUES (?, ?, ?, ?, 0, ?, ?);

-- A person is read without their uploaded picture, which runs to megabytes: picture_bytes says whether there is one.
-- name: GetUserByIdentity :one
SELECT u.id, u.login, u.name, u.avatar_url, u.first_login_done, u.display_name, CAST(COALESCE((SELECT octet_length(p.picture) FROM user_pictures p WHERE p.user_id = u.id), -1) AS INTEGER) AS picture_bytes, u.account_status, u.created_at, u.updated_at, u.timezone FROM users u JOIN user_identities i ON i.user_id = u.id
WHERE i.provider = ? AND i.provider_user_id = ?;

-- name: InsertIdentity :exec
INSERT INTO user_identities (user_id, provider, provider_user_id, login, name, username, avatar_url, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: SyncIdentity :exec
UPDATE user_identities SET login = ?, name = ?, username = ?, avatar_url = ? WHERE provider = ? AND provider_user_id = ?;

-- name: SyncUserFromFirstIdentity :exec
UPDATE users SET login = ?, name = ?, avatar_url = ?, updated_at = ?
WHERE id = sqlc.arg(user_id)
  AND sqlc.arg(provider) = (SELECT provider FROM user_identities WHERE user_id = sqlc.arg(user_id) ORDER BY created_at, provider LIMIT 1);

-- name: ListIdentitiesByUser :many
SELECT * FROM user_identities WHERE user_id = ? ORDER BY created_at, provider;

-- name: ListIdentityProviders :many
SELECT user_id, provider, login, name, username FROM user_identities ORDER BY user_id, created_at, provider;

-- name: CountIdentitiesByUser :one
SELECT COUNT(*) FROM user_identities WHERE user_id = ?;

-- name: DeleteIdentity :execrows
DELETE FROM user_identities WHERE user_id = ? AND provider = ?;

-- name: SetAccountStatus :execrows
UPDATE users SET account_status = ?, updated_at = ? WHERE id = ?;

-- name: ListActiveOwnerIDs :many
SELECT DISTINCT mr.user_id FROM member_roles mr
JOIN roles r ON r.id = mr.role_id AND r.is_owner_role = 1
JOIN users u ON u.id = mr.user_id AND u.account_status = 'active'
ORDER BY mr.user_id;

-- name: ListActiveWorkspaceOwnerIDs :many
SELECT DISTINCT mr.user_id FROM member_roles mr
JOIN roles r ON r.id = mr.role_id AND r.is_owner_role = 1
JOIN users u ON u.id = mr.user_id AND u.account_status = 'active'
WHERE mr.workspace_id = ?
ORDER BY mr.user_id;

-- The active Owner of one workspace who has held the role longest.
-- name: FirstActiveWorkspaceOwner :one
SELECT mr.user_id FROM member_roles mr
JOIN roles r ON r.id = mr.role_id AND r.is_owner_role = 1
JOIN users u ON u.id = mr.user_id AND u.account_status = 'active'
WHERE mr.workspace_id = ?
ORDER BY mr.created_at, mr.user_id LIMIT 1;

-- name: DeleteAccountMemberships :exec
DELETE FROM workspace_members WHERE user_id = ?;

-- name: DeleteAccountOverwrites :exec
DELETE FROM permission_overwrites WHERE user_id = ?;

-- name: DeleteAccountPrivateChannels :exec
-- DeleteMemberPrivateChannels in every workspace.
DELETE FROM conversation_participants WHERE conversation_participants.user_id = sqlc.arg(user_id)
  AND conversation_id IN (SELECT c.id FROM conversations c WHERE c.private = 1 AND c.kind IN ('channel', 'voice_channel'));

-- name: RevokeAccountPATs :exec
UPDATE personal_access_tokens SET revoked_at = ? WHERE user_id = ? AND revoked_at IS NULL;

-- name: DeleteAccountSessions :exec
DELETE FROM sessions WHERE user_id = ?;

-- name: DeleteAccountPairingComputers :exec
DELETE FROM pairing_computers WHERE user_id = ?;

-- name: DeleteAccountPairingDefaults :exec
DELETE FROM pairing_user_defaults WHERE user_id = ?;

-- name: EndAccountInvitations :exec
UPDATE invitations SET expires_at = sqlc.arg(now)
WHERE invited_by = sqlc.arg(invited_by) AND redeemed_at IS NULL AND expires_at > sqlc.arg(now);

-- name: GetUserByID :one
SELECT id, login, name, avatar_url, first_login_done, display_name, CAST(COALESCE((SELECT octet_length(p.picture) FROM user_pictures p WHERE p.user_id = users.id), -1) AS INTEGER) AS picture_bytes, account_status, created_at, updated_at, timezone FROM users WHERE id = ?;

-- name: MarkFirstLoginDone :execrows
UPDATE users SET first_login_done = 1, updated_at = ? WHERE id = ?;

-- name: SetDisplayName :execrows
UPDATE users SET display_name = ?, updated_at = ? WHERE id = ?;

-- name: SetUserTimezone :execrows
UPDATE users SET timezone = ? WHERE id = ?;

-- name: GetUserPicture :one
SELECT p.picture FROM users u LEFT JOIN user_pictures p ON p.user_id = u.id WHERE u.id = ?;

-- name: SetUserPicture :exec
INSERT INTO user_pictures (user_id, picture) VALUES (?, ?) ON CONFLICT(user_id) DO UPDATE SET picture = excluded.picture;

-- name: DeleteUserPicture :exec
DELETE FROM user_pictures WHERE user_id = ?;

-- name: GetUserByLogin :one
SELECT id, login, name, avatar_url, first_login_done, display_name, CAST(COALESCE((SELECT octet_length(p.picture) FROM user_pictures p WHERE p.user_id = users.id), -1) AS INTEGER) AS picture_bytes, account_status, created_at, updated_at, timezone FROM users WHERE lower(login) = lower(?);

-- name: ListUsers :many
SELECT id, login, name, avatar_url, first_login_done, display_name, CAST(COALESCE((SELECT octet_length(p.picture) FROM user_pictures p WHERE p.user_id = users.id), -1) AS INTEGER) AS picture_bytes, account_status, created_at, updated_at, timezone FROM users ORDER BY login;

-- name: ListUsersByIDs :many
SELECT id, login, name, avatar_url, first_login_done, display_name, CAST(COALESCE((SELECT octet_length(p.picture) FROM user_pictures p WHERE p.user_id = users.id), -1) AS INTEGER) AS picture_bytes, account_status, created_at, updated_at, timezone FROM users WHERE id IN (SELECT value FROM json_each(sqlc.arg(user_ids)));

-- name: AddAllowlistMember :exec
INSERT INTO allowlist (login, added_at) VALUES (?, ?);

-- name: RemoveAllowlistMember :execrows
DELETE FROM allowlist WHERE login = ?;

-- name: CountAllowlistMember :one
SELECT COUNT(*) FROM allowlist WHERE login = ?;

-- name: ListAllowlist :many
SELECT login FROM allowlist ORDER BY login;

-- name: GetSettings :one
SELECT * FROM instance_settings WHERE id = 1;

-- name: SetInstanceURL :execrows
UPDATE instance_settings SET instance_url = ?, settings_version = settings_version + 1, updated_at = ? WHERE id = 1;

-- name: SetSettingsGitHubOAuth :execrows
UPDATE instance_settings SET github_oauth_client_id = ?, github_oauth_client_secret = ?, updated_at = ? WHERE id = 1;

-- name: ListUsersWithFirstRunDone :many
SELECT id FROM users WHERE first_login_done = 1 AND id IN (SELECT value FROM json_each(sqlc.arg(user_ids)));

-- name: GetUserIDByIdentityLogin :one
SELECT user_id FROM user_identities WHERE provider = ? AND login = ? COLLATE NOCASE ORDER BY created_at LIMIT 1;
