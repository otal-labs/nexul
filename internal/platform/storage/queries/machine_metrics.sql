-- name: UpsertMachineMetric :exec
INSERT INTO machine_metrics (machine_id, minute, disk_used, disk_total, memory_used, memory_total) VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (machine_id, minute) DO UPDATE SET
    disk_used = excluded.disk_used, disk_total = excluded.disk_total,
    memory_used = excluded.memory_used, memory_total = excluded.memory_total;

-- name: PruneMachineMetrics :exec
DELETE FROM machine_metrics WHERE machine_id = ? AND minute < ?;

-- name: ListMachineMetrics :many
SELECT minute, disk_used, disk_total, memory_used, memory_total FROM machine_metrics
WHERE machine_id = ? AND minute >= ? ORDER BY minute;

-- Switching the rule off ends an open episode.
-- name: SetMachineDiskAlert :execrows
UPDATE machines SET disk_alert = sqlc.arg(enabled), disk_alert_since = CASE WHEN sqlc.arg(enabled) = 1 THEN disk_alert_since END
WHERE id = sqlc.arg(id);

-- name: OpenMachineDiskAlert :execrows
UPDATE machines SET disk_alert_since = ? WHERE id = ? AND disk_alert = 1 AND disk_alert_since IS NULL;

-- name: CloseMachineDiskAlert :execrows
UPDATE machines SET disk_alert_since = NULL WHERE id = ? AND disk_alert_since IS NOT NULL;
