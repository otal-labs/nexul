-- Concurrent reorders left two cards on one slot; only such cells are renumbered, in the order they showed.
WITH crowded AS (
    SELECT status, COALESCE(category_id, '') AS category FROM tickets
    GROUP BY status, category_id HAVING COUNT(*) > COUNT(DISTINCT position)
),
ranked AS (
    SELECT id, ROW_NUMBER() OVER (PARTITION BY status, category_id ORDER BY position, created_at, id) - 1 AS slot
    FROM tickets WHERE (status, COALESCE(category_id, '')) IN (SELECT status, category FROM crowded)
)
UPDATE tickets SET position = (SELECT slot FROM ranked WHERE ranked.id = tickets.id)
WHERE id IN (SELECT id FROM ranked);

-- Go's zero time was stored where these mean unset; 0 now reads back as that same zero.
UPDATE automation_cursors SET last_created_at = 0 WHERE last_created_at < 0;
UPDATE pairing_computers SET token_expires_at = 0 WHERE token_expires_at < 0;
UPDATE connector_credentials SET expires_at = 0 WHERE expires_at < 0;
UPDATE connector_credentials SET connected_at = 0 WHERE connected_at < 0;
