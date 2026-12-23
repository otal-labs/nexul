-- name: AddIntegrationSubscription :exec
INSERT INTO integration_subscriptions (install_id, topic, created_at) VALUES (?, ?, ?);

-- name: RemoveIntegrationSubscription :execrows
DELETE FROM integration_subscriptions WHERE install_id = ? AND topic = ?;

-- name: ListIntegrationSubscriptionsByInstall :many
SELECT * FROM integration_subscriptions WHERE install_id = ? ORDER BY topic;

-- name: ListIntegrationSubscriptionsByTopic :many
SELECT * FROM integration_subscriptions WHERE topic = ? ORDER BY created_at;

-- name: CreateIntegrationDelivery :exec
INSERT INTO integration_deliveries (id, install_id, topic, event_id, payload, signature, url, status, attempts, next_attempt_at, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(install_id, event_id, topic) DO NOTHING;

-- name: ListDueIntegrationDeliveries :many
SELECT * FROM integration_deliveries
WHERE status IN ('pending', 'failed') AND next_attempt_at <= sqlc.arg(now)
  AND install_id NOT IN (SELECT value FROM json_each(sqlc.arg(except)))
ORDER BY next_attempt_at LIMIT sqlc.arg(lim);

-- name: NextIntegrationDeliveryAttempt :one
-- When the earliest row ListDueIntegrationDeliveries would read comes due.
SELECT MIN(next_attempt_at) FROM integration_deliveries
WHERE status IN ('pending', 'failed') AND install_id NOT IN (SELECT value FROM json_each(sqlc.arg(except)));

-- name: MarkIntegrationDeliveryDelivered :execrows
UPDATE integration_deliveries SET status = 'delivered', delivered_at = ? WHERE id = ?;

-- name: MarkIntegrationDeliveryFailed :execrows
UPDATE integration_deliveries SET status = 'failed', attempts = ?, next_attempt_at = ?, last_error = ? WHERE id = ?;

-- name: MarkIntegrationDeliveryDead :execrows
UPDATE integration_deliveries SET status = 'dead', attempts = attempts + 1, last_error = ? WHERE id = ?;

-- name: RetryDeadIntegrationDeliveries :execrows
-- One the server refused to send ("not sent:", audience.go) did not fail, so it stays as it is.
UPDATE integration_deliveries SET status = 'pending', attempts = 0, next_attempt_at = ?
WHERE install_id = ? AND status = 'dead' AND substr(last_error, 1, 9) <> 'not sent:';

-- name: ListIntegrationDeliveriesByInstall :many
SELECT * FROM integration_deliveries WHERE install_id = ? ORDER BY created_at DESC;
