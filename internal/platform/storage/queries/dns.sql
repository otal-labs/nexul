-- name: UpsertServiceHostname :exec
INSERT INTO dns_service_hostnames (service, hostname, zone_id, zone, record_id, record_adopted, record_before, left_records, type, content, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(service) DO UPDATE SET
  hostname = excluded.hostname, zone_id = excluded.zone_id, zone = excluded.zone,
  record_id = excluded.record_id, record_adopted = excluded.record_adopted, record_before = excluded.record_before,
  left_records = excluded.left_records, type = excluded.type, content = excluded.content,
  created_at = excluded.created_at;

-- name: GetServiceHostname :one
SELECT * FROM dns_service_hostnames WHERE service = ?;

-- name: ListServiceHostnames :many
SELECT * FROM dns_service_hostnames ORDER BY created_at;

-- name: DeleteServiceHostname :execrows
DELETE FROM dns_service_hostnames WHERE service = ?;

-- name: SaveTunnel :exec
INSERT INTO dns_tunnels (id, name, account_id, status, hostname, zone_id, zone, record_id, record_adopted, record_before, left_records, service, agent_service_id, token, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
  name = excluded.name, account_id = excluded.account_id, status = excluded.status,
  hostname = excluded.hostname, zone_id = excluded.zone_id, zone = excluded.zone,
  record_id = excluded.record_id, record_adopted = excluded.record_adopted, record_before = excluded.record_before,
  left_records = excluded.left_records, service = excluded.service,
  agent_service_id = excluded.agent_service_id, token = excluded.token,
  updated_at = excluded.updated_at;

-- name: GetTunnel :one
SELECT * FROM dns_tunnels WHERE id = ?;

-- name: ListTunnels :many
SELECT * FROM dns_tunnels ORDER BY created_at;

-- name: UpdateTunnelStatus :exec
UPDATE dns_tunnels SET status = ? WHERE id = ?;

-- name: DeleteTunnel :execrows
DELETE FROM dns_tunnels WHERE id = ?;

-- name: SaveGateway :exec
INSERT INTO dns_gateways (id, kind, docker_network, machine, networks, service_id, service_name, tunnel_id, zone_id, zone, server_address, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
  kind = excluded.kind, docker_network = excluded.docker_network, machine = excluded.machine, networks = excluded.networks,
  service_id = excluded.service_id, service_name = excluded.service_name,
  tunnel_id = excluded.tunnel_id, zone_id = excluded.zone_id, zone = excluded.zone,
  server_address = excluded.server_address, updated_at = excluded.updated_at;

-- name: GetGateway :one
SELECT * FROM dns_gateways WHERE id = ?;

-- name: GetGatewayByNetwork :one
SELECT * FROM dns_gateways WHERE docker_network = ?;

-- name: ListGateways :many
SELECT * FROM dns_gateways ORDER BY created_at;

-- name: ListGatewaysByMachine :many
SELECT * FROM dns_gateways WHERE machine = ? ORDER BY created_at;

-- name: DeleteGateway :execrows
DELETE FROM dns_gateways WHERE id = ?;

-- name: SaveExposure :exec
INSERT INTO dns_exposures (id, gateway_id, hostname, service, service_id, port, zone_id, zone, record_id, record_adopted, record_before, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
  gateway_id = excluded.gateway_id, hostname = excluded.hostname, service = excluded.service, service_id = excluded.service_id,
  port = excluded.port, zone_id = excluded.zone_id, zone = excluded.zone,
  record_id = excluded.record_id, record_adopted = excluded.record_adopted, record_before = excluded.record_before,
  updated_at = excluded.updated_at;

-- name: GetExposure :one
SELECT * FROM dns_exposures WHERE id = ?;

-- name: ListExposures :many
SELECT * FROM dns_exposures ORDER BY created_at;

-- name: ListExposuresByGateway :many
SELECT * FROM dns_exposures WHERE gateway_id = ? ORDER BY created_at;

-- name: ListExposuresByService :many
SELECT * FROM dns_exposures WHERE service_id = ? ORDER BY created_at;

-- name: ListExposuresByServiceName :many
SELECT * FROM dns_exposures WHERE service = ? ORDER BY created_at;

-- name: ListHostnamesInUse :many
-- The wanted hostnames that an exposure, a service or a tunnel has, in lower case.
SELECT CAST(lower(hostname) AS TEXT) AS hostname FROM dns_exposures WHERE lower(hostname) IN (SELECT value FROM json_each(sqlc.arg(hostnames)))
UNION SELECT CAST(lower(hostname) AS TEXT) FROM dns_service_hostnames WHERE lower(hostname) IN (SELECT value FROM json_each(sqlc.arg(hostnames)))
UNION SELECT CAST(lower(hostname) AS TEXT) FROM dns_tunnels WHERE lower(hostname) IN (SELECT value FROM json_each(sqlc.arg(hostnames)));

-- name: ListExposuresByStacks :many
-- A row whose container is gone names its stack by slug or name. On the stack's machine a slug decides over a name; under
-- a gateway elsewhere, as after the stack moved machines, the row is the stack's only when no other stack has that name.
-- <slug>-<slug>-1 is a compose stack's placeholder, whose row an older server dropped on the first deploy.
SELECT s.id AS stack_id, sqlc.embed(e) FROM dns_exposures e
JOIN stacks s ON s.id IN (sqlc.slice('stack_ids'))
LEFT JOIN dns_gateways g ON g.id = e.gateway_id
WHERE e.service_id IN (SELECT c.id FROM services c WHERE c.stack_id = s.id)
  OR (e.service IN (s.slug, s.name, s.slug || '-' || s.slug || '-1')
    AND NOT EXISTS (SELECT 1 FROM services c WHERE c.id = e.service_id)
    AND NOT EXISTS (SELECT 1 FROM stacks o WHERE o.id <> s.id AND e.service IN (o.slug, o.name, o.slug || '-' || o.slug || '-1')
      AND (COALESCE(g.machine, '') <> s.machine
        OR (o.machine = s.machine AND (o.slug = e.service OR s.slug <> e.service)))))
ORDER BY e.created_at;

-- name: DeleteExposure :execrows
DELETE FROM dns_exposures WHERE id = ?;

-- name: SaveAccessServiceToken :exec
INSERT INTO dns_access_service_token (id, token_id, client_id, client_secret, created_at, updated_at)
VALUES (1, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
  token_id = excluded.token_id, client_id = excluded.client_id,
  client_secret = excluded.client_secret, updated_at = excluded.updated_at;

-- name: GetAccessServiceToken :one
SELECT * FROM dns_access_service_token WHERE id = 1;

-- name: DeleteAccessServiceToken :execrows
DELETE FROM dns_access_service_token WHERE id = 1;

-- name: SaveTrial :exec
INSERT INTO dns_trials (id, gateway_id, exposure_id, label, actor_id, state, keep_record, keep_stack, prev_route, deadline, created_at)
VALUES (?, ?, ?, ?, ?, 'pending', ?, ?, ?, ?, ?);

-- name: JoinTrial :execrows
UPDATE dns_trials SET exposure_id = ?, label = ?, keep_record = ?, prev_route = ?
WHERE id = ? AND state = 'pending';

-- name: AddTrialRemoved :exec
UPDATE dns_trials SET removed = CASE WHEN removed = '' THEN sqlc.arg(what) ELSE removed || ', ' || sqlc.arg(what) END
WHERE id = sqlc.arg(id);

-- name: GetTrial :one
SELECT * FROM dns_trials WHERE id = ?;

-- name: ListDueTrials :many
SELECT * FROM dns_trials WHERE state IN ('pending', 'reverting') AND deadline <= ? ORDER BY deadline, id;

-- name: ClaimTrial :execrows
UPDATE dns_trials SET state = 'reverting' WHERE id = ? AND state = 'pending' AND deadline <= ?;

-- name: NextTrialDeadline :one
-- A revert a delete began early and a restart cut off waits for its deadline; one already due failed, and is retried by the loop's own pause.
SELECT CAST(COALESCE(MIN(deadline), 0) AS INTEGER) FROM dns_trials WHERE state = 'pending' OR (state = 'reverting' AND deadline > ?);

-- name: BringTrialForward :exec
UPDATE dns_trials SET deadline = sqlc.arg(now) WHERE id = sqlc.arg(id) AND state = 'reverting' AND deadline > sqlc.arg(now);

-- name: KeepOpenTrials :many
-- In a restored copy, before a server opens it: nobody settled these there, so settled_by stays empty. The copy may be
-- on an older schema, so it returns no column added since.
UPDATE dns_trials SET state = 'confirmed', settled_at = ? WHERE state IN ('pending', 'reverting') RETURNING id;

-- name: SettleTrial :execrows
UPDATE dns_trials SET state = sqlc.arg(to_state), settled_by = sqlc.arg(settled_by), settled_at = sqlc.arg(settled_at)
WHERE id = sqlc.arg(id) AND state = sqlc.arg(from_state);

-- name: GetTrialSettings :one
SELECT * FROM dns_trial_settings WHERE id = 1;

-- name: SaveTrialSettings :exec
INSERT INTO dns_trial_settings (id, enabled, window_seconds, updated_by, updated_at) VALUES (1, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET enabled = excluded.enabled, window_seconds = excluded.window_seconds,
  updated_by = excluded.updated_by, updated_at = excluded.updated_at;

-- name: KeepPendingTrials :many
-- A trial past its deadline is left for the revert loop, as ConfirmTrial refuses it.
UPDATE dns_trials SET state = 'confirmed', settled_by = ?, settled_at = ? WHERE state = 'pending' AND deadline > ? RETURNING *;

-- name: TrialsLive :one
-- Switching trials off confirms every pending trial still in its window, so with it off only a due revert is open.
-- shortcut: the reverting check scans dns_trials, one row per change made on trial; index it if that grows large.
SELECT CAST(EXISTS (SELECT 1 FROM dns_trial_settings WHERE enabled = 1)
    OR EXISTS (SELECT 1 FROM dns_trials WHERE state = 'pending')
    OR EXISTS (SELECT 1 FROM dns_trials WHERE state = 'reverting') AS INTEGER) AS live;

-- name: ListOpenTrials :many
SELECT * FROM dns_trials WHERE state IN ('pending', 'reverting') ORDER BY deadline, id;

-- name: ListTrialsToShow :many
-- A failed revert waits on a person only while something it left is still there; deleted by hand, it is settled.
SELECT * FROM dns_trials t WHERE t.state IN ('pending', 'reverting') OR (t.state = 'failed' AND (
    EXISTS (SELECT 1 FROM dns_gateways g WHERE g.id = t.gateway_id) OR EXISTS (SELECT 1 FROM dns_exposures e WHERE e.id = t.exposure_id)))
ORDER BY t.deadline, t.id;

-- name: GatewayOnTrial :one
SELECT COUNT(*) FROM dns_trials WHERE gateway_id = ? AND id != ? AND state IN ('pending', 'reverting', 'failed');

-- name: ListClosedGatewayIDs :many
SELECT gateway_id FROM dns_trials WHERE gateway_id != '' AND state IN ('pending', 'reverting', 'failed');

-- name: HostnameHeld :one
SELECT COUNT(*) FROM dns_exposures WHERE hostname = ? AND id != ?;

-- name: ExposureExists :one
SELECT COUNT(*) FROM dns_exposures WHERE id = ?;
