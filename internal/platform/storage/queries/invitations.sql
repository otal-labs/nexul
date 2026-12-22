-- name: CreateInvitation :exec
INSERT INTO invitations (id, token_hash, invited_by, created_at, expires_at)
VALUES (?, ?, ?, ?, ?);

-- name: CreateInvitationGrant :exec
INSERT INTO invitation_grants (invitation_id, workspace_id, role_id) VALUES (?, ?, ?);

-- name: GetInvitationByTokenHash :one
-- A link admits nobody while its creator's account is closed, and works again once it is active.
SELECT i.id, i.token_hash, i.invited_by, i.created_at, i.expires_at, i.redeemed_at, i.redeemed_by
FROM invitations i
WHERE i.token_hash = ? AND NOT EXISTS (SELECT 1 FROM users u WHERE u.id = i.invited_by AND u.account_status <> 'active');

-- name: GetInvitationByID :one
SELECT id, token_hash, invited_by, created_at, expires_at, redeemed_at, redeemed_by
FROM invitations
WHERE id = ?;

-- name: GetAdmittingInvitationByID :one
-- The invitation a sign-in is accepting; like its link, it admits nobody while its creator's account is closed.
SELECT i.id, i.token_hash, i.invited_by, i.created_at, i.expires_at, i.redeemed_at, i.redeemed_by
FROM invitations i
WHERE i.id = ? AND NOT EXISTS (SELECT 1 FROM users u WHERE u.id = i.invited_by AND u.account_status <> 'active');

-- name: ListManageableInvitationHeaders :many
SELECT sqlc.embed(i), EXISTS (SELECT 1 FROM users u WHERE u.id = i.invited_by AND u.account_status <> 'active') AS creator_inactive
FROM invitations i
WHERE i.redeemed_at IS NULL
  AND i.expires_at > ?
  AND NOT EXISTS (
      SELECT 1
      FROM invitation_grants g
      WHERE g.invitation_id = i.id
        AND NOT EXISTS (
            SELECT 1
            FROM member_roles mr
            JOIN roles r ON r.id = mr.role_id
            WHERE mr.workspace_id = g.workspace_id
              AND mr.user_id = ?
              AND (r.is_owner_role = 1 OR instr(r.permissions, '"members:write"') > 0)
        )
  )
ORDER BY i.created_at, i.id
LIMIT ?;

-- name: ListManageableInvitationHistory :many
-- The links accepted, or expired or ended early, since a time, newest first, among those the actor may manage.
SELECT i.id, i.token_hash, i.invited_by, i.created_at, i.expires_at, i.redeemed_at, i.redeemed_by
FROM invitations i
WHERE (i.redeemed_at > sqlc.arg(since) OR (i.redeemed_at IS NULL AND i.expires_at > sqlc.arg(since) AND i.expires_at <= sqlc.arg(now)))
  AND EXISTS (SELECT 1 FROM invitation_grants g WHERE g.invitation_id = i.id)
  AND NOT EXISTS (
      SELECT 1
      FROM invitation_grants g
      WHERE g.invitation_id = i.id
        AND NOT EXISTS (
            SELECT 1
            FROM member_roles mr
            JOIN roles r ON r.id = mr.role_id
            WHERE mr.workspace_id = g.workspace_id
              AND mr.user_id = sqlc.arg(user_id)
              AND (r.is_owner_role = 1 OR instr(r.permissions, '"members:write"') > 0)
        )
  )
ORDER BY COALESCE(i.redeemed_at, i.expires_at) DESC, i.id
LIMIT sqlc.arg(limit);

-- name: ListInvitationJoins :many
-- Each person's first accepted invitation; SQLite takes invited_by from the row MIN picks.
SELECT redeemed_by, invited_by, MIN(redeemed_at) AS redeemed_at
FROM invitations
WHERE redeemed_by IS NOT NULL AND redeemed_at IS NOT NULL
GROUP BY redeemed_by;

-- name: ListInvitationGrantsByInvitation :many
SELECT *
FROM invitation_grants
WHERE invitation_id = ?
ORDER BY workspace_id, role_id;

-- name: EndInvitation :execrows
-- Ending a link early moves its expiry to now, so it stays on record as an expired link.
UPDATE invitations SET expires_at = sqlc.arg(now)
WHERE id = sqlc.arg(id) AND redeemed_at IS NULL AND expires_at > sqlc.arg(now);

-- name: GetWorkspaceForInvitationGrant :one
SELECT w.id, w.name
FROM workspaces w
WHERE w.id = ?;

-- name: GetRoleForInvitationGrant :one
SELECT id, workspace_id, name, description, is_owner_role, created_at, updated_at, permissions
FROM roles
WHERE id = ? AND workspace_id = ?;

-- name: ListInvitationCreatorWorkspaceAccess :many
SELECT COALESCE(r.is_owner_role, 0) AS is_owner_role, COALESCE(r.permissions, '[]') AS permissions
FROM workspace_members m
LEFT JOIN member_roles mr ON mr.workspace_id = m.workspace_id AND mr.user_id = m.user_id
LEFT JOIN roles r ON r.id = mr.role_id
WHERE m.workspace_id = ? AND m.user_id = ?;

-- name: AddInvitationMember :exec
INSERT INTO workspace_members (user_id, workspace_id, created_at)
VALUES (?, ?, ?)
ON CONFLICT(user_id, workspace_id) DO NOTHING;

-- name: MarkInvitationRedeemed :execrows
UPDATE invitations
SET redeemed_at = ?, redeemed_by = ?
WHERE id = ? AND redeemed_at IS NULL AND expires_at > ?;

-- name: SetInvitationRedeemedBy :execrows
UPDATE invitations SET redeemed_by = ? WHERE id = ? AND redeemed_at IS NOT NULL;

-- name: GetOAuthHandoffByState :one
SELECT id, invitation_id, oauth_state_hash, acceptance_hash, provider, provider_user_id, login, name, avatar_url, existing_user_id, admitted_user_id, completed_at, created_at, expires_at
FROM invitation_oauth_handoffs
WHERE oauth_state_hash = ?;

-- name: GetOAuthHandoffByAcceptanceHash :one
SELECT id, invitation_id, oauth_state_hash, acceptance_hash, provider, provider_user_id, login, name, avatar_url, existing_user_id, admitted_user_id, completed_at, created_at, expires_at
FROM invitation_oauth_handoffs
WHERE acceptance_hash = ?;

-- name: CreateOAuthHandoff :exec
INSERT INTO invitation_oauth_handoffs (id, invitation_id, oauth_state_hash, acceptance_hash, provider, created_at, expires_at)
VALUES (?, ?, ?, NULL, ?, ?, ?);

-- name: CompleteOAuthHandoffTransition :execrows
UPDATE invitation_oauth_handoffs
SET oauth_state_hash = NULL,
    acceptance_hash = ?,
    provider_user_id = ?,
    login = ?,
    name = ?,
    avatar_url = ?,
    existing_user_id = ?,
    expires_at = ?
WHERE oauth_state_hash = ? AND expires_at > ? AND acceptance_hash IS NULL;

-- name: CompleteOAuthHandoffRedemption :execrows
UPDATE invitation_oauth_handoffs
SET admitted_user_id = ?, completed_at = ?
WHERE acceptance_hash = ? AND completed_at IS NULL AND expires_at > ?;

-- name: ListInvitationRoleProjects :many
-- The projects whose rules let any of the roles in (projects:open), each once, in the order the projects list them.
SELECT DISTINCT p.workspace_id, p.id, p.name, p.position
FROM permission_overwrites po
JOIN roles r ON r.id = po.role_id
JOIN projects p ON p.id = po.resource_id AND p.workspace_id = r.workspace_id
WHERE po.role_id IN (SELECT value FROM json_each(sqlc.arg(role_ids)))
  AND po.resource_type = 'project' AND po.target = 'role'
  AND EXISTS (SELECT 1 FROM json_each(po.allow) a WHERE a.value = 'projects:open')
ORDER BY p.workspace_id, p.position, p.id;

-- name: CountInvitationMails :one
SELECT CAST(COALESCE((SELECT sent FROM invitation_mails WHERE invitation_id = ?), 0) AS INTEGER);

-- name: AddInvitationMail :exec
INSERT INTO invitation_mails (invitation_id, sent) VALUES (?, 1)
ON CONFLICT (invitation_id) DO UPDATE SET sent = sent + 1;
