-- name: ListAccessReviewPeople :many
-- Stale first: an active account with no sign-in, live or ended, and no token used since the cutoff (one never seen
-- counts from its creation), or holding a live token unused since then. A token is live until revoked or expired, an MCP
-- client's grant while its refresh token can still mint (grant_after); a run's own token is revoked when its run ends.
SELECT u.id, u.login, u.name, COALESCE(u.display_name, '') AS display_name, u.avatar_url,
    CAST(COALESCE((SELECT octet_length(p.picture) FROM user_pictures p WHERE p.user_id = u.id), -1) AS INTEGER) AS picture_bytes, u.account_status, u.created_at, u.updated_at,
    CAST(MAX(COALESCE((SELECT MAX(ss.last_active_at) FROM sessions ss WHERE ss.user_id = u.id), 0), COALESCE(u.last_signed_in_at, 0)) AS INTEGER) AS signed_in_at,
    CAST(u.account_status = 'active' AND ((
        COALESCE(NULLIF(MAX(COALESCE((SELECT MAX(ss.last_active_at) FROM sessions ss WHERE ss.user_id = u.id), 0), COALESCE(u.last_signed_in_at, 0)), 0), u.created_at) < sqlc.arg(cutoff)
        AND NOT EXISTS (SELECT 1 FROM personal_access_tokens p WHERE p.user_id = u.id AND p.revoked_at IS NULL
            AND p.run_trail_id = '' AND p.last_used_at >= sqlc.arg(cutoff)
            AND (p.expires_at IS NULL OR p.expires_at > sqlc.arg(now) OR (p.refresh_hash IS NOT NULL AND p.expires_at > sqlc.arg(grant_after)))))
        OR EXISTS (SELECT 1 FROM personal_access_tokens p WHERE p.user_id = u.id AND p.revoked_at IS NULL
            AND p.run_trail_id = '' AND COALESCE(p.last_used_at, p.created_at) < sqlc.arg(cutoff)
            AND (p.expires_at IS NULL OR p.expires_at > sqlc.arg(now) OR (p.refresh_hash IS NOT NULL AND p.expires_at > sqlc.arg(grant_after)))))
        AS INTEGER) AS stale
FROM users u
WHERE u.account_status != 'removed'
ORDER BY stale DESC, signed_in_at, u.login, u.id
LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: CountAccessReviewPeople :one
SELECT COUNT(*) FROM users WHERE account_status != 'removed';

-- name: ListAccessReviewRoles :many
SELECT mr.user_id, w.name AS workspace_name, r.name AS role_name, r.is_owner_role
FROM member_roles mr
JOIN roles r ON r.id = mr.role_id
JOIN workspaces w ON w.id = mr.workspace_id
WHERE mr.user_id IN (sqlc.slice('user_ids'))
ORDER BY mr.user_id, w.name, r.name;

-- name: ListAccessReviewTokens :many
SELECT id, user_id, name, computer_id, oauth_client_id, project_ids, created_at, last_used_at
FROM personal_access_tokens
-- The named arguments come before the slice: sqlc numbers them, and a slice ahead of them would shift their numbers.
WHERE (expires_at IS NULL OR expires_at > sqlc.arg(now) OR (refresh_hash IS NOT NULL AND expires_at > sqlc.arg(grant_after)))
    AND revoked_at IS NULL AND run_trail_id = '' AND user_id IN (sqlc.slice('user_ids'))
ORDER BY user_id, COALESCE(last_used_at, created_at), id;

-- name: ListAccessReviewProjectKeys :many
SELECT id, prefix FROM projects WHERE id IN (sqlc.slice('ids'));

-- name: ListAccessReviewCredentials :many
-- Every live credential no person signs in with, in one statement with its total, stale first: one whose use is
-- recorded and unused since the cutoff (never used counts from when it was made). last_used_at is 0 when unrecorded.
SELECT c.kind, c.id, c.name, c.place, c.workspace_slug, c.project_id, c.target_id, c.maker_id,
    COALESCE(u.login, '') AS maker_login, COALESCE(u.name, '') AS maker_name,
    CAST(c.created_at AS INTEGER) AS created_at, CAST(COALESCE(c.last_used_at, 0) AS INTEGER) AS last_used_at, CAST(c.tracks_use AS INTEGER) AS tracks_use,
    CAST(c.tracks_use = 1 AND MAX(COALESCE(c.last_used_at, 0), c.created_at) < CAST(sqlc.arg(cutoff) AS INTEGER) AS INTEGER) AS stale,
    CAST(COUNT(*) OVER () AS INTEGER) AS total
FROM (
    SELECT 'integration_token' AS kind, t.id AS id, i.name AS name, '' AS place, '' AS workspace_slug, '' AS project_id,
        i.id AS target_id, i.created_by AS maker_id, t.created_at AS created_at, t.last_used_at AS last_used_at, 1 AS tracks_use
    FROM integration_tokens t JOIN integration_installs i ON i.id = t.install_id
    WHERE t.revoked_at IS NULL AND i.revoked_at IS NULL
    UNION ALL
    SELECT 'automation_token', a.id, a.name, w.name, w.slug, '', a.id, a.created_by, a.created_at, 0, 0
    FROM automations a JOIN workspaces w ON w.id = a.workspace_id
    WHERE a.token_hash <> '' AND a.token_revoked_at IS NULL
    UNION ALL
    SELECT 'doc_share_link', l.id, d.title, p.name, w.slug, p.id, d.id, l.created_by, l.created_at,
        COALESCE(CAST(strftime('%s', NULLIF(l.last_used_on, '')) AS INTEGER), 0), 1
    FROM doc_share_links l JOIN docs d ON d.id = l.doc_id JOIN projects p ON p.id = d.project_id JOIN workspaces w ON w.id = p.workspace_id
    WHERE l.expires_at > sqlc.arg(now) AND d.deleted_at IS NULL
    UNION ALL
    SELECT 'published_folder', f.id, f.name, p.name, w.slug, p.id, f.id, pb.published_by, pb.published_at, 0, 0
    FROM doc_publications pb JOIN doc_folders f ON f.id = pb.folder_id JOIN projects p ON p.id = f.project_id JOIN workspaces w ON w.id = p.workspace_id
    UNION ALL
    SELECT 'calendar_feed', c.user_id, '', '', '', '', c.user_id, c.user_id, c.created_at, 0, 0
    FROM calendar_feeds c
    UNION ALL
    SELECT 'notification_destination', n.id, n.name, w.name, w.slug, n.project_id, n.id, n.owner_id, n.created_at, 0, 0
    FROM notification_destinations n JOIN workspaces w ON w.id = n.workspace_id
    UNION ALL
    SELECT 'ci_report_token', c.project_id, p.name, w.name, w.slug, p.id, p.id, c.created_by, c.created_at,
        COALESCE((SELECT MAX(r.created_at) FROM ci_reports r WHERE r.project_id = c.project_id), 0), 1
    FROM ci_report_tokens c JOIN projects p ON p.id = c.project_id JOIN workspaces w ON w.id = p.workspace_id
    UNION ALL
    SELECT 'email_bot', b.id, b.name, COALESCE(cv.name, ''), w.slug, COALESCE(cv.project_id, ''), cv.id, b.created_by, b.created_at, COALESCE(b.last_post_at, 0), 1
    FROM botwebhooks b JOIN conversations cv ON cv.id = b.conversation_id JOIN workspaces w ON w.id = cv.workspace_id
    WHERE b.kind = 'email' AND b.deleted_at IS NULL
    UNION ALL
    SELECT 'status_page', s.project_id, s.title, p.name, w.slug, p.id, p.id, s.updated_by, s.updated_at, 0, 0
    FROM status_pages s JOIN projects p ON p.id = s.project_id JOIN workspaces w ON w.id = p.workspace_id
    UNION ALL
    SELECT 'stack_token', t.id, st.name, p.name, w.slug, p.id, st.id, sc.granted_by, t.created_at, t.last_used_at, 1
    FROM stack_tokens t JOIN stack_credentials sc ON sc.stack_id = t.stack_id JOIN stacks st ON st.id = sc.stack_id
    JOIN projects p ON p.id = sc.project_id JOIN workspaces w ON w.id = p.workspace_id
) AS c LEFT JOIN users u ON u.id = c.maker_id
ORDER BY stale DESC, c.kind, c.created_at, c.id
LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: AddAccessReviewSignOff :exec
INSERT INTO access_review_sign_offs (id, user_id, signed_off_at) VALUES (?, ?, ?);

-- name: ListAccessReviewSignOffs :many
SELECT s.id, s.user_id, COALESCE(u.login, '') AS login, COALESCE(NULLIF(u.display_name, ''), u.name, '') AS name, s.signed_off_at
FROM access_review_sign_offs s LEFT JOIN users u ON u.id = s.user_id
ORDER BY s.signed_off_at DESC, s.id DESC LIMIT ? OFFSET ?;

-- name: CountAccessReviewSignOffs :one
SELECT COUNT(*) FROM access_review_sign_offs;

-- name: GetAccessReviewReminder :one
SELECT sent_through FROM access_review_reminder WHERE id = 1;

-- name: AddAccessReviewReminder :exec
-- Turning it on again keeps the month already reminded of.
INSERT INTO access_review_reminder (id, sent_through) VALUES (1, ?) ON CONFLICT (id) DO NOTHING;

-- name: DeleteAccessReviewReminder :exec
DELETE FROM access_review_reminder;

-- name: MarkAccessReviewReminder :execrows
UPDATE access_review_reminder SET sent_through = sqlc.arg(through) WHERE id = 1 AND sent_through < sqlc.arg(through);
