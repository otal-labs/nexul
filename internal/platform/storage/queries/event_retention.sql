-- name: DeleteProcessedEventsBefore :execrows
-- Keeps the receipts of an event whose row can still be delivered again, or the handlers that succeeded would run twice: it has
-- a dead letter, or its replay waits for the relay. A receipt is the consumer, a colon and the event's id.
DELETE FROM processed_events WHERE rowid IN (
    SELECT p.rowid FROM processed_events AS p
    WHERE p.processed_at < sqlc.arg(before) AND NOT EXISTS (SELECT 1 FROM outbox AS o WHERE o.id = substr(p.event_id, instr(p.event_id, ':') + 1)
      AND (o.published = 0 OR EXISTS (SELECT 1 FROM dead_letters AS d WHERE d.id = o.id)))
    LIMIT sqlc.arg(max_rows));

-- name: DeleteOutboxBefore :execrows
-- Keeps every row an automation that runs and is subscribed to something has not yet read (one stopped by its workspace or its
-- creator's account skips them when it may run again), and the event its cursor stands on, which the next read starts from.
-- Keeps a dead letter's event since replayable too: a replay goes back through its row, which alone says what it was held to.
-- The + 0 keeps the read on the created_at index, so a pass with nothing to delete does not walk the table.
DELETE FROM outbox WHERE id IN (
    SELECT o.id FROM outbox AS o
    WHERE o.published = 1 AND o.created_at < sqlc.arg(before) AND NOT EXISTS (SELECT 1 FROM dead_letters AS d WHERE d.id = o.id AND o.created_at >= sqlc.arg(replayable))
      AND NOT EXISTS (SELECT 1 FROM dead_letters AS d WHERE d.event_id <> '' AND d.event_id = o.id AND o.created_at >= sqlc.arg(replayable))
      AND NOT EXISTS (SELECT 1 FROM automation_replays AS r WHERE r.event_id = o.id AND o.created_at >= sqlc.arg(replayable))
      AND o.rowid + 0 < COALESCE((SELECT MIN(COALESCE((SELECT e.rowid FROM outbox AS e WHERE e.id = c.last_event_id), (SELECT MAX(e.rowid) + 1 FROM outbox AS e WHERE e.created_at <= c.last_created_at), 0))
        FROM automation_cursors AS c JOIN automations AS a ON a.id = c.automation_id WHERE a.enabled = 1 AND json_array_length(CAST(a.subscriptions AS TEXT)) > 0
          AND NOT EXISTS (SELECT 1 FROM workspaces AS w WHERE w.id = a.workspace_id AND w.archived_at IS NOT NULL)
          AND NOT EXISTS (SELECT 1 FROM users AS u WHERE u.id = a.created_by AND u.account_status <> 'active')), 9223372036854775807)
    LIMIT sqlc.arg(max_rows));

-- name: DeleteIntegrationDeliveriesBefore :execrows
-- Finished ones only: a delivery still being tried is kept however old.
DELETE FROM integration_deliveries WHERE id IN (
    SELECT d.id FROM integration_deliveries AS d WHERE d.status IN ('delivered', 'dead') AND d.created_at < sqlc.arg(before) LIMIT sqlc.arg(max_rows));

-- name: DeleteDeployLogLinesBefore :execrows
DELETE FROM deploy_log_lines WHERE seq IN (SELECT l.seq FROM deploy_log_lines AS l WHERE l.ts < sqlc.arg(before) LIMIT sqlc.arg(max_rows));
