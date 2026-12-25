-- name: ListStackCatalog :many
-- One row per given stack with what its scorecard and the catalog read, each derived from the records that hold it. A role
-- owns a stack only in its own workspace: one moved to another leaves it behind.
SELECT s.id,
    COALESCE(o.owner_id, '') AS owner_id,
    COALESCE(u.login, ro.name, '') AS owner_login,
    CAST(COALESCE(o.owner_id, '') <> '' OR ro.id IS NOT NULL AS INTEGER) AS has_owner,
    CAST(COALESCE((SELECT json_group_array(r.doc_id) FROM stack_runbooks r CROSS JOIN docs d ON d.id = r.doc_id
        WHERE r.stack_id = s.id AND d.project_id = s.project_id AND d.archived = 0 AND d.deleted_at IS NULL), '[]') AS TEXT) AS runbook_doc_ids,
    CAST(EXISTS (SELECT 1 FROM stack_checks c WHERE c.stack_id = s.id AND c.enabled = 1) AS INTEGER) AS has_check,
    s.crash_tickets,
    s.error_rate_enabled,
    CAST(EXISTS (SELECT 1 FROM backup_settings b WHERE b.enabled = 1) AS INTEGER) AS backups_on,
    CAST(EXISTS (SELECT 1 FROM status_page_stacks p JOIN status_pages sp ON sp.project_id = p.project_id
        WHERE p.project_id = s.project_id AND p.stack_id = s.id AND sp.site <> '') AS INTEGER) AS on_status_page,
    CAST((SELECT COUNT(*) FROM stack_crash_tickets k JOIN tickets t ON t.id = k.ticket_id LEFT JOIN statuses st ON st.id = t.status
        WHERE k.stack_id = s.id AND t.finished_at IS NULL AND COALESCE(st.kind, '') <> 'done') AS INTEGER) AS open_tickets,
    CAST(EXISTS (SELECT 1 FROM service_outages so WHERE so.stack_id = s.id AND so.ended_at IS NULL)
        OR EXISTS (SELECT 1 FROM stack_checks c WHERE c.stack_id = s.id AND c.enabled = 1 AND c.failing_since IS NOT NULL) AS INTEGER) AS down,
    CAST(EXISTS (SELECT 1 FROM error_rate_episodes e WHERE e.stack_id = s.id AND e.ended_at IS NULL)
        OR EXISTS (SELECT 1 FROM degraded_episodes h WHERE h.stack_id = s.id AND h.ended_at IS NULL) AS INTEGER) AS degraded,
    CAST(COALESCE((SELECT d.status FROM deploys d WHERE d.stack_id = s.id ORDER BY d.created_at DESC, d.id DESC LIMIT 1), '') AS TEXT) AS last_deploy_status,
    CAST(COALESCE((SELECT d.created_at FROM deploys d WHERE d.stack_id = s.id ORDER BY d.created_at DESC, d.id DESC LIMIT 1), 0) AS INTEGER) AS last_deploy_at
FROM stacks s
LEFT JOIN stack_ownership o ON o.stack_id = s.id
LEFT JOIN users u ON u.id = o.owner_id
LEFT JOIN projects pj ON pj.id = s.project_id
LEFT JOIN roles ro ON ro.id = o.owner_role_id AND ro.workspace_id = pj.workspace_id
WHERE s.id IN (SELECT value FROM json_each(sqlc.arg(stack_ids)))
ORDER BY s.name, s.id;
