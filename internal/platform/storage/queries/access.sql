-- name: GetOverwrite :one
SELECT * FROM permission_overwrites WHERE resource_type = ? AND resource_id = ? AND user_id = ?;

-- name: ListOverwritesByResource :many
SELECT * FROM permission_overwrites WHERE resource_type = ? AND resource_id = ? ORDER BY target, coalesce(user_id, role_id);

-- name: UpsertOverwrite :execrows
INSERT INTO permission_overwrites (resource_type, resource_id, target, user_id, allow, deny, created_at, updated_at)
VALUES (sqlc.arg(resource_type), sqlc.arg(resource_id), 'person', sqlc.arg(user_id), sqlc.arg(allow), sqlc.arg(deny), sqlc.arg(now), sqlc.arg(now))
ON CONFLICT(resource_type, resource_id, target, coalesce(user_id, role_id)) DO UPDATE SET
  allow = excluded.allow, deny = excluded.deny, updated_at = excluded.updated_at;

-- name: DeleteOverwrite :execrows
DELETE FROM permission_overwrites WHERE resource_type = ? AND resource_id = ? AND user_id = ?;

-- name: GetRoleOverwrite :one
SELECT * FROM permission_overwrites WHERE resource_type = ? AND resource_id = ? AND target = 'role' AND role_id = ?;

-- name: UpsertRoleOverwrite :execrows
INSERT INTO permission_overwrites (resource_type, resource_id, target, role_id, allow, deny, created_at, updated_at)
VALUES (sqlc.arg(resource_type), sqlc.arg(resource_id), 'role', sqlc.arg(role_id), sqlc.arg(allow), sqlc.arg(deny), sqlc.arg(now), sqlc.arg(now))
ON CONFLICT(resource_type, resource_id, target, coalesce(user_id, role_id)) DO UPDATE SET
  allow = excluded.allow, deny = excluded.deny, updated_at = excluded.updated_at;

-- name: DeleteRoleOverwrite :execrows
DELETE FROM permission_overwrites WHERE resource_type = ? AND resource_id = ? AND target = 'role' AND role_id = ?;

-- name: DeleteOverwritesByResource :exec
DELETE FROM permission_overwrites WHERE resource_type = ? AND resource_id = ?;

-- name: CountOverwriteAllowAny :one
SELECT COUNT(*) FROM (
  SELECT 1 FROM permission_overwrites po
  WHERE po.user_id = sqlc.arg(user_id) AND po.resource_type = sqlc.arg(resource_type) AND instr(po.allow, sqlc.arg(quoted_action)) > 0
  UNION ALL
  SELECT 1 FROM permission_overwrites pr
  WHERE pr.role_id IN (SELECT mr.role_id FROM member_roles mr WHERE mr.user_id = sqlc.arg(user_id))
    AND pr.resource_type = sqlc.arg(resource_type) AND instr(pr.allow, sqlc.arg(quoted_action)) > 0
);

-- name: ListOverwriteRules :many
SELECT po.* FROM permission_overwrites po
WHERE po.resource_type = sqlc.arg(resource_type)
  AND (po.user_id = sqlc.arg(user_id) OR po.role_id IN (SELECT mr.role_id FROM member_roles mr WHERE mr.user_id = sqlc.arg(user_id)))
  AND po.resource_id IN (sqlc.slice('resource_ids'));

-- name: ListOverwriteRulesInResource :many
SELECT po.* FROM permission_overwrites po
WHERE po.resource_type = sqlc.arg(resource_type) AND po.resource_id = sqlc.arg(resource_id)
  AND (po.user_id = sqlc.arg(user_id) OR po.role_id IN (SELECT mr.role_id FROM member_roles mr WHERE mr.user_id = sqlc.arg(user_id)));

-- name: ListOverwriteRulesOfType :many
SELECT po.* FROM permission_overwrites po WHERE po.user_id = sqlc.arg(user_id) AND po.resource_type = sqlc.arg(resource_type)
UNION ALL
SELECT pr.* FROM permission_overwrites pr
WHERE pr.role_id IN (SELECT mr.role_id FROM member_roles mr WHERE mr.user_id = sqlc.arg(user_id)) AND pr.resource_type = sqlc.arg(resource_type);

-- name: ListOwnOverwrites :many
SELECT * FROM permission_overwrites WHERE user_id = ? AND resource_type = 'project';

-- name: ListOwnOverwritesInProject :many
SELECT * FROM permission_overwrites WHERE user_id = ? AND resource_type = 'project' AND resource_id = ?;

-- name: ListRoleOverwrites :many
SELECT * FROM permission_overwrites
WHERE role_id IN (SELECT value FROM json_each(sqlc.arg(role_ids))) AND resource_type = sqlc.arg(resource_type);

-- name: ListEveryRoleOverwrite :many
-- Every rule naming one of the roles, on anything that still exists: what giving or taking the role opens. A rule left
-- behind by something deleted opens and closes nothing.
SELECT * FROM permission_overwrites
WHERE role_id IN (SELECT value FROM json_each(sqlc.arg(role_ids)))
  AND CASE resource_type
    WHEN 'channel' THEN EXISTS (SELECT 1 FROM conversations t WHERE t.id = resource_id)
    WHEN 'play' THEN EXISTS (SELECT 1 FROM plays t WHERE t.id = resource_id)
    WHEN 'doc' THEN EXISTS (SELECT 1 FROM docs t WHERE t.id = resource_id)
    WHEN 'folder' THEN EXISTS (SELECT 1 FROM doc_folders t WHERE t.id = resource_id)
    WHEN 'project' THEN EXISTS (SELECT 1 FROM projects t WHERE t.id = resource_id)
    WHEN 'stack' THEN EXISTS (SELECT 1 FROM stacks t WHERE t.id = resource_id)
    WHEN 'machine' THEN EXISTS (SELECT 1 FROM machines t WHERE t.id = resource_id)
    ELSE 1 END
ORDER BY resource_type, resource_id, role_id;

-- name: ListRoleOverwritesInResource :many
SELECT * FROM permission_overwrites
WHERE resource_type = sqlc.arg(resource_type) AND resource_id = sqlc.arg(resource_id) AND target = 'role'
  AND role_id IN (SELECT value FROM json_each(sqlc.arg(role_ids)))
ORDER BY role_id;

-- name: ListDocChainRules :many
WITH RECURSIVE chain AS (
  SELECT d.id AS doc_id, d.folder_id AS folder_id, 0 AS depth FROM docs d WHERE d.id IN (SELECT value FROM json_each(sqlc.arg(doc_ids)))
  UNION ALL
  SELECT c.doc_id, f.parent_id, c.depth + 1 FROM chain c JOIN doc_folders f ON f.id = c.folder_id
  WHERE f.parent_id != '' AND c.depth < 100
)
SELECT po.resource_id AS doc_id, CAST(-1 AS INTEGER) AS depth, po.* FROM permission_overwrites po
WHERE po.resource_type = 'doc' AND po.resource_id IN (SELECT value FROM json_each(sqlc.arg(doc_ids)))
  AND (po.user_id = sqlc.arg(user_id) OR po.role_id IN (SELECT mr.role_id FROM member_roles mr WHERE mr.user_id = sqlc.arg(user_id)))
UNION ALL
SELECT c.doc_id, c.depth, pf.* FROM chain c JOIN permission_overwrites pf ON pf.resource_type = 'folder' AND pf.resource_id = c.folder_id
WHERE pf.user_id = sqlc.arg(user_id) OR pf.role_id IN (SELECT mr.role_id FROM member_roles mr WHERE mr.user_id = sqlc.arg(user_id));

-- name: ListDocRuleTurns :many
WITH RECURSIVE folder_own AS (
  SELECT u.resource_id, COALESCE(MAX(CASE WHEN u.by_role = 0 THEN u.state END), MAX(CASE WHEN u.by_role = 1 THEN u.state END)) AS state,
    COALESCE(MAX(CASE WHEN u.by_role = 0 THEN u.read_state END), MAX(CASE WHEN u.by_role = 1 THEN u.read_state END)) AS read_state
  FROM (
    SELECT po.resource_id, 0 AS by_role,
      CASE WHEN instr(po.deny, sqlc.arg(quoted_action)) > 0 THEN 0 WHEN instr(po.allow, sqlc.arg(quoted_action)) > 0 THEN 1 END AS state,
      CASE WHEN instr(po.deny, '"docs:read"') > 0 THEN 0 WHEN instr(po.allow, '"docs:read"') > 0 THEN 1 END AS read_state
    FROM permission_overwrites po JOIN doc_folders rf ON rf.id = po.resource_id
    WHERE po.user_id = sqlc.arg(user_id) AND po.resource_type = 'folder' AND po.target = 'person'
      AND rf.project_id IN (SELECT value FROM json_each(sqlc.arg(ruled)))
    UNION ALL
    SELECT pr.resource_id, 1 AS by_role,
      CASE WHEN instr(pr.deny, sqlc.arg(quoted_action)) > 0 THEN 0 WHEN instr(pr.allow, sqlc.arg(quoted_action)) > 0 THEN 1 END AS state,
      CASE WHEN instr(pr.deny, '"docs:read"') > 0 THEN 0 WHEN instr(pr.allow, '"docs:read"') > 0 THEN 1 END AS read_state
    FROM member_roles mr CROSS JOIN permission_overwrites pr CROSS JOIN doc_folders rf CROSS JOIN projects rp
    WHERE mr.user_id = sqlc.arg(user_id) AND pr.role_id = mr.role_id AND pr.resource_type = 'folder' AND rf.id = pr.resource_id
      AND rp.id = rf.project_id AND rp.workspace_id = mr.workspace_id
      AND rf.project_id IN (SELECT value FROM json_each(sqlc.arg(ruled)))
  ) u
  GROUP BY u.resource_id
), folder_states AS (
  SELECT f.id AS resource_id, fo.state AS state,
    COALESCE(fo.read_state, CASE WHEN f.project_id IN (SELECT value FROM json_each(sqlc.arg(read_denied))) THEN 0 END) AS read_state, 0 AS depth FROM doc_folders f LEFT JOIN folder_own fo ON fo.resource_id = f.id
  WHERE f.parent_id = '' AND f.project_id IN (SELECT value FROM json_each(sqlc.arg(ruled)))
  UNION ALL
  SELECT f.id, COALESCE(fo.state, p.state), COALESCE(fo.read_state, p.read_state), p.depth + 1 FROM folder_states p JOIN doc_folders f ON f.parent_id = p.resource_id
  LEFT JOIN folder_own fo ON fo.resource_id = f.id
  WHERE p.depth < 100
), doc_states AS (
  SELECT u.resource_id, COALESCE(MAX(CASE WHEN u.by_role = 0 THEN u.state END), MAX(CASE WHEN u.by_role = 1 THEN u.state END)) AS state,
    COALESCE(MAX(CASE WHEN u.by_role = 0 THEN u.read_state END), MAX(CASE WHEN u.by_role = 1 THEN u.read_state END)) AS read_state
  FROM (
    SELECT po.resource_id, 0 AS by_role,
      CASE WHEN instr(po.deny, sqlc.arg(quoted_action)) > 0 THEN 0 WHEN instr(po.allow, sqlc.arg(quoted_action)) > 0 THEN 1 END AS state,
      CASE WHEN instr(po.deny, '"docs:read"') > 0 THEN 0 WHEN instr(po.allow, '"docs:read"') > 0 THEN 1 END AS read_state
    FROM permission_overwrites po JOIN docs rd ON rd.id = po.resource_id
    WHERE po.user_id = sqlc.arg(user_id) AND po.resource_type = 'doc' AND po.target = 'person'
      AND rd.project_id IN (SELECT value FROM json_each(sqlc.arg(ruled)))
    UNION ALL
    SELECT pr.resource_id, 1 AS by_role,
      CASE WHEN instr(pr.deny, sqlc.arg(quoted_action)) > 0 THEN 0 WHEN instr(pr.allow, sqlc.arg(quoted_action)) > 0 THEN 1 END AS state,
      CASE WHEN instr(pr.deny, '"docs:read"') > 0 THEN 0 WHEN instr(pr.allow, '"docs:read"') > 0 THEN 1 END AS read_state
    FROM member_roles mr CROSS JOIN permission_overwrites pr CROSS JOIN docs rd CROSS JOIN projects rp
    WHERE mr.user_id = sqlc.arg(user_id) AND pr.role_id = mr.role_id AND pr.resource_type = 'doc' AND rd.id = pr.resource_id
      AND rp.id = rd.project_id AND rp.workspace_id = mr.workspace_id
      AND rd.project_id IN (SELECT value FROM json_each(sqlc.arg(ruled)))
  ) u
  GROUP BY u.resource_id
)
SELECT 'folder' AS kind, t.resource_id, t.state FROM (
  SELECT fs.resource_id, CASE WHEN fs.read_state = 0 THEN 0 ELSE COALESCE(fs.state, f.project_id IN (SELECT value FROM json_each(sqlc.arg(acting)))) END AS state,
    f.project_id IN (SELECT value FROM json_each(sqlc.arg(acting))) AND f.project_id NOT IN (SELECT value FROM json_each(sqlc.arg(read_denied))) AS in_project
  FROM folder_states fs JOIN doc_folders f ON f.id = fs.resource_id
) t
WHERE t.state != t.in_project
UNION ALL
SELECT 'doc' AS kind, t.resource_id, t.state FROM (
  SELECT ds.resource_id,
    CASE WHEN COALESCE(ds.read_state, fs.read_state, CASE WHEN d.project_id IN (SELECT value FROM json_each(sqlc.arg(read_denied))) THEN 0 END) = 0 THEN 0
      ELSE COALESCE(ds.state, fs.state, d.project_id IN (SELECT value FROM json_each(sqlc.arg(acting)))) END AS state,
    CASE WHEN COALESCE(fs.read_state, CASE WHEN d.project_id IN (SELECT value FROM json_each(sqlc.arg(read_denied))) THEN 0 END) = 0 THEN 0
      ELSE COALESCE(fs.state, d.project_id IN (SELECT value FROM json_each(sqlc.arg(acting)))) END AS folder_state
  FROM doc_states ds JOIN docs d ON d.id = ds.resource_id
  LEFT JOIN folder_states fs ON fs.resource_id = d.folder_id
) t
WHERE t.state != t.folder_state
ORDER BY kind, resource_id;

-- name: ListStackRuleTurns :many
SELECT r.stack_id, r.held FROM (
SELECT u.resource_id AS stack_id, st.project_id IN (SELECT value FROM json_each(sqlc.arg(acting))) AND st.project_id NOT IN (SELECT value FROM json_each(sqlc.arg(read_denied))) AS in_project,
  CASE WHEN COALESCE(MAX(CASE WHEN u.by_role = 0 THEN u.read_state END), MAX(CASE WHEN u.by_role = 1 THEN u.read_state END),
      CASE WHEN st.project_id IN (SELECT value FROM json_each(sqlc.arg(read_denied))) THEN 0 END) = 0 THEN 0
    ELSE COALESCE(MAX(CASE WHEN u.by_role = 0 THEN u.state END), MAX(CASE WHEN u.by_role = 1 THEN u.state END),
      st.project_id IN (SELECT value FROM json_each(sqlc.arg(acting)))) END AS held
FROM (
  SELECT po.resource_id, 0 AS by_role,
    CASE WHEN instr(po.deny, sqlc.arg(quoted_action)) > 0 THEN 0 WHEN instr(po.allow, sqlc.arg(quoted_action)) > 0 THEN 1 END AS state,
    CASE WHEN instr(po.deny, '"stacks:read"') > 0 THEN 0 WHEN instr(po.allow, '"stacks:read"') > 0 THEN 1 END AS read_state
  FROM permission_overwrites po
  WHERE po.user_id = sqlc.arg(user_id) AND po.resource_type = 'stack' AND po.target = 'person'
    AND (instr(po.allow || po.deny, sqlc.arg(quoted_action)) > 0 OR instr(po.allow || po.deny, '"stacks:read"') > 0)
  UNION ALL
  SELECT pr.resource_id, 1 AS by_role,
    CASE WHEN instr(pr.deny, sqlc.arg(quoted_action)) > 0 THEN 0 WHEN instr(pr.allow, sqlc.arg(quoted_action)) > 0 THEN 1 END AS state,
    CASE WHEN instr(pr.deny, '"stacks:read"') > 0 THEN 0 WHEN instr(pr.allow, '"stacks:read"') > 0 THEN 1 END AS read_state
  FROM member_roles mr CROSS JOIN permission_overwrites pr CROSS JOIN stacks rs CROSS JOIN projects rp
  WHERE mr.user_id = sqlc.arg(user_id) AND pr.role_id = mr.role_id AND pr.resource_type = 'stack'
    AND (instr(pr.allow || pr.deny, sqlc.arg(quoted_action)) > 0 OR instr(pr.allow || pr.deny, '"stacks:read"') > 0)
    AND rs.id = pr.resource_id
    AND rp.id = rs.project_id AND rp.workspace_id = mr.workspace_id
) u JOIN stacks st ON st.id = u.resource_id
WHERE st.project_id IN (SELECT value FROM json_each(sqlc.arg(ruled)))
GROUP BY u.resource_id
) r WHERE r.held != r.in_project;

-- name: GetAccessSetup :one
SELECT w.access_setup_finished, w.access_setup_by, w.access_setup_at, COALESCE(u.login, '') AS finished_by_login
FROM workspaces w LEFT JOIN users u ON u.id = w.access_setup_by
WHERE w.id = ?;

-- name: ListAccessGridProjects :many
SELECT id, name, prefix FROM projects WHERE workspace_id = ? ORDER BY position, id;

-- name: ListAccessGridRoles :many
SELECT r.id, r.name, (SELECT COUNT(*) FROM member_roles mr WHERE mr.role_id = r.id) AS holders
FROM roles r WHERE r.workspace_id = ? AND r.is_owner_role = 0 ORDER BY r.created_at, r.id;

-- name: ListAccessGridChannels :many
SELECT id, name, kind FROM conversations
WHERE workspace_id = ? AND kind IN ('channel', 'voice_channel') AND private = 0
ORDER BY is_general DESC, kind, name, id;

-- name: ListAccessGridMembers :many
SELECT user_id FROM workspace_members WHERE workspace_id = ?;

-- name: ListAccessGridRules :many
SELECT po.* FROM permission_overwrites po JOIN projects p ON p.id = po.resource_id
WHERE po.resource_type = 'project' AND p.workspace_id = sqlc.arg(workspace_id)
UNION ALL
SELECT co.* FROM permission_overwrites co JOIN conversations c ON c.id = co.resource_id
WHERE co.resource_type = 'channel' AND c.workspace_id = sqlc.arg(workspace_id);

-- name: UpsertOverwritesFromJSON :exec
INSERT INTO permission_overwrites (resource_type, resource_id, target, user_id, role_id, allow, deny, created_at, updated_at)
SELECT json_extract(j.value, '$.resource_type'), json_extract(j.value, '$.resource_id'), json_extract(j.value, '$.target'),
       json_extract(j.value, '$.user_id'), json_extract(j.value, '$.role_id'), json_extract(j.value, '$.allow'),
       json_extract(j.value, '$.deny'), sqlc.arg(now), sqlc.arg(now)
FROM json_each(sqlc.arg(rules)) j WHERE true
ON CONFLICT(resource_type, resource_id, target, coalesce(user_id, role_id)) DO UPDATE SET
  allow = excluded.allow, deny = excluded.deny, updated_at = excluded.updated_at;

-- name: DeleteOverwritesFromJSON :exec
DELETE FROM permission_overwrites WHERE rowid IN (
  SELECT po.rowid FROM json_each(sqlc.arg(rules)) j JOIN permission_overwrites po
    ON po.resource_type = json_extract(j.value, '$.resource_type') AND po.resource_id = json_extract(j.value, '$.resource_id')
   AND po.target = json_extract(j.value, '$.target')
   AND coalesce(po.user_id, po.role_id) = coalesce(json_extract(j.value, '$.user_id'), json_extract(j.value, '$.role_id'))
);

-- name: FinishAccessSetup :exec
UPDATE workspaces SET access_setup_finished = 1, access_setup_by = ?, access_setup_at = ? WHERE id = ?;

-- name: GetComputerAccess :one
-- One fresh read per computer check (ADR 0148): its owner, and the rule naming the caller while both are active and share a workspace.
SELECT c.user_id AS owner_id, CAST(coalesce(po.allow, '') AS TEXT) AS rule_allow
FROM pairing_computers c
JOIN users caller ON caller.id = sqlc.arg(user_id) AND caller.account_status = 'active'
LEFT JOIN permission_overwrites po ON po.resource_type = 'computer' AND po.resource_id = c.id AND po.target = 'person'
    AND po.user_id = sqlc.arg(user_id)
    AND EXISTS (SELECT 1 FROM users o WHERE o.id = c.user_id AND o.account_status = 'active')
    AND EXISTS (SELECT 1 FROM workspace_members a JOIN workspace_members b ON b.workspace_id = a.workspace_id
                WHERE a.user_id = sqlc.arg(user_id) AND b.user_id = c.user_id)
WHERE c.id = sqlc.arg(computer_id) AND (c.user_id = sqlc.arg(user_id) OR po.allow IS NOT NULL);

-- name: ComputerRuleTargetShares :one
-- Whether a computer rule may name person: an active account sharing a workspace with the computer's owner.
SELECT EXISTS (
    SELECT 1 FROM users p
    JOIN workspace_members a ON a.user_id = p.id
    JOIN workspace_members b ON b.workspace_id = a.workspace_id AND b.user_id = sqlc.arg(owner_id)
    WHERE p.id = sqlc.arg(person_id) AND p.account_status = 'active'
);

-- name: ListEndedComputerRules :many
-- The computer rules no longer live: either account not active, or the two sharing no workspace.
SELECT po.resource_id AS computer_id, c.user_id AS owner_id, CAST(po.user_id AS TEXT) AS user_id
FROM permission_overwrites po
JOIN pairing_computers c ON c.id = po.resource_id
WHERE po.resource_type = 'computer'
  AND (NOT EXISTS (SELECT 1 FROM users o WHERE o.id = c.user_id AND o.account_status = 'active')
    OR NOT EXISTS (SELECT 1 FROM users p WHERE p.id = po.user_id AND p.account_status = 'active')
    OR NOT EXISTS (SELECT 1 FROM workspace_members a JOIN workspace_members b ON b.workspace_id = a.workspace_id
                   WHERE a.user_id = po.user_id AND b.user_id = c.user_id));

-- name: ListUsersInAProject :many
-- Who of user_ids is in at least one project: an Owner of a workspace with a project, or a member a project's rule
-- lets in (projects:open) by name, or through a role they hold unless a rule naming them keeps them out (ADR 0148).
-- Starts from the person's own roles and rules: starting from the projects reads every project for every person.
SELECT u.id FROM users u
WHERE u.id IN (SELECT value FROM json_each(sqlc.arg(user_ids)))
  AND (
    EXISTS (SELECT 1 FROM member_roles mr JOIN roles r ON r.id = mr.role_id
            WHERE mr.user_id = u.id AND r.is_owner_role = 1 AND EXISTS (SELECT 1 FROM projects p WHERE p.workspace_id = mr.workspace_id))
    OR EXISTS (SELECT 1 FROM permission_overwrites o CROSS JOIN projects p ON p.id = o.resource_id
               JOIN workspace_members wm ON wm.user_id = o.user_id AND wm.workspace_id = p.workspace_id
               WHERE o.user_id = u.id AND o.resource_type = 'project'
                 AND EXISTS (SELECT 1 FROM json_each(o.allow) WHERE value = 'projects:open'))
    OR EXISTS (SELECT 1 FROM member_roles mr CROSS JOIN permission_overwrites o ON o.role_id = mr.role_id AND o.resource_type = 'project'
               CROSS JOIN projects p ON p.id = o.resource_id AND p.workspace_id = mr.workspace_id
               WHERE mr.user_id = u.id AND EXISTS (SELECT 1 FROM json_each(o.allow) WHERE value = 'projects:open')
                 AND NOT EXISTS (SELECT 1 FROM permission_overwrites d
                                 WHERE d.user_id = u.id AND d.resource_type = 'project' AND d.resource_id = p.id
                                   AND EXISTS (SELECT 1 FROM json_each(d.deny) WHERE value = 'projects:open')))
  );

-- name: ListFolderChains :many
-- Each folder with every folder it sits inside, outermost first, and where it lives.
WITH RECURSIVE up AS (
  SELECT f.id AS leaf, f.id AS id, f.parent_id AS parent_id, 0 AS depth FROM doc_folders f WHERE f.id IN (SELECT value FROM json_each(sqlc.arg(ids)))
  UNION ALL
  SELECT up.leaf, f.id, f.parent_id, up.depth + 1 FROM up JOIN doc_folders f ON f.id = up.parent_id WHERE up.depth < 100
)
SELECT up.leaf, up.id, up.depth, f.project_id, p.workspace_id FROM up JOIN doc_folders f ON f.id = up.leaf JOIN projects p ON p.id = f.project_id
ORDER BY up.leaf, up.depth DESC;

-- name: ListStackRuleScopes :many
SELECT s.id, COALESCE(s.project_id, '') AS project_id, s.derived_from, s.machine, COALESCE(p.workspace_id, '') AS workspace_id
FROM stacks s LEFT JOIN projects p ON p.id = s.project_id WHERE s.id IN (SELECT value FROM json_each(sqlc.arg(ids)));

-- name: ListChannelRuleScopes :many
SELECT c.id, c.workspace_id, c.private,
  CAST((SELECT json_group_array(cp.user_id) FROM conversation_participants cp WHERE c.private = 1 AND cp.conversation_id = c.id) AS TEXT) AS member_ids
FROM conversations c WHERE c.kind IN ('channel', 'voice_channel') AND c.id IN (SELECT value FROM json_each(sqlc.arg(ids)));

-- name: ListPlayWorkspaces :many
SELECT id, workspace_id FROM plays WHERE id IN (SELECT value FROM json_each(sqlc.arg(ids)));
