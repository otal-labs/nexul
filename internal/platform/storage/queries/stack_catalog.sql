-- name: ListStackCatalog :many
-- One row per given stack with what its scorecard and the catalog read, each derived from the records that hold it.
SELECT s.id,
    COALESCE(o.owner_id, '') AS owner_id,
    COALESCE(u.login, '') AS owner_login,
    CAST(COALESCE(o.owner_id, '') <> '' AS INTEGER) AS has_owner,
    CAST((SELECT COUNT(*) FROM stack_runbooks r WHERE r.stack_id = s.id) AS INTEGER) AS runbooks,
    CAST(EXISTS (SELECT 1 FROM stack_checks c WHERE c.stack_id = s.id AND c.enabled = 1) AS INTEGER) AS has_check,
    s.crash_tickets,
    s.error_rate_enabled,
    CAST(EXISTS (SELECT 1 FROM backup_settings b WHERE b.enabled = 1) AS INTEGER) AS backups_on,
    CAST(EXISTS (SELECT 1 FROM status_page_stacks p WHERE p.stack_id = s.id) AS INTEGER) AS on_status_page,
    CAST((SELECT COUNT(*) FROM stack_crash_tickets k JOIN tickets t ON t.id = k.ticket_id LEFT JOIN statuses st ON st.id = t.status
        WHERE k.stack_id = s.id AND t.finished_at IS NULL AND COALESCE(st.kind, '') <> 'done') AS INTEGER) AS open_tickets,
    CAST(EXISTS (SELECT 1 FROM service_outages so WHERE so.stack_id = s.id AND so.ended_at IS NULL)
        OR EXISTS (SELECT 1 FROM stack_checks c WHERE c.stack_id = s.id AND c.enabled = 1 AND c.failing_since IS NOT NULL) AS INTEGER) AS down,
    CAST(EXISTS (SELECT 1 FROM error_rate_episodes e WHERE e.stack_id = s.id AND e.ended_at IS NULL) AS INTEGER) AS degraded,
    CAST(COALESCE((SELECT d.status FROM deploys d WHERE d.stack_id = s.id ORDER BY d.created_at DESC, d.id DESC LIMIT 1), '') AS TEXT) AS last_deploy_status,
    CAST(COALESCE((SELECT d.created_at FROM deploys d WHERE d.stack_id = s.id ORDER BY d.created_at DESC, d.id DESC LIMIT 1), 0) AS INTEGER) AS last_deploy_at
FROM stacks s
LEFT JOIN stack_ownership o ON o.stack_id = s.id
LEFT JOIN users u ON u.id = o.owner_id
WHERE s.id IN (SELECT value FROM json_each(sqlc.arg(stack_ids)))
ORDER BY s.name, s.id;
