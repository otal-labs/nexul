-- name: CreateMachine :exec
INSERT INTO machines (id, name, stack_root, reported_hostname, first_seen, last_seen) VALUES (?, ?, ?, ?, ?, ?);

-- name: GetMachine :one
SELECT * FROM machines WHERE id = ?;

-- name: GetMachineByName :one
SELECT * FROM machines WHERE name = ?;

-- name: ListMachines :many
SELECT * FROM machines ORDER BY name;

-- name: ListMachinesIn :many
SELECT * FROM machines WHERE id IN (SELECT value FROM json_each(sqlc.arg(ids))) ORDER BY name;

-- name: RenameMachine :execrows
UPDATE machines SET name = ? WHERE id = ?;

-- name: RenameMachineInStacks :exec
-- What names a machine by name follows its rename; machineNameColumns in the tests lists every such column.
UPDATE stacks SET machine = sqlc.arg(new_name) WHERE machine = sqlc.arg(old_name);

-- name: RenameBuildMachineInStacks :exec
UPDATE stacks SET build_machine = sqlc.arg(new_name) WHERE build_machine = sqlc.arg(old_name);

-- name: RenameContainersMachineInStacks :exec
UPDATE stacks SET containers_machine = sqlc.arg(new_name) WHERE containers_machine = sqlc.arg(old_name);

-- name: RenameMachineInDeploys :exec
-- A stack whose last deploy was on another machine than its own has moved and not deployed there yet.
UPDATE deploys SET target = sqlc.arg(new_name) WHERE target = sqlc.arg(old_name);

-- name: RenameMachineInGateways :exec
UPDATE dns_gateways SET machine = sqlc.arg(new_name) WHERE machine = sqlc.arg(old_name);

-- name: RenameMachineInTeardowns :exec
UPDATE pending_stack_teardowns SET machine = sqlc.arg(new_name) WHERE machine = sqlc.arg(old_name);

-- name: RenameMachineInDatabaseDumps :exec
UPDATE stack_database_dumps SET machine = sqlc.arg(new_name) WHERE machine = sqlc.arg(old_name);

-- name: RenameMachineInRunnerEnrollments :exec
UPDATE runner_enrollment_codes SET machine = sqlc.arg(new_name) WHERE machine = sqlc.arg(old_name);

-- name: RenameMachineInAutomationHosts :exec
UPDATE automation_hosts SET machine = sqlc.arg(new_name) WHERE machine = sqlc.arg(old_name);

-- name: RenameMachineInHostEnrollments :exec
UPDATE automation_host_enrollment_codes SET machine = sqlc.arg(new_name) WHERE machine = sqlc.arg(old_name);

-- name: SetMachineStackRoot :execrows
UPDATE machines SET stack_root = ? WHERE id = ?;

-- name: TouchMachine :execrows
UPDATE machines SET last_seen = ?, reported_hostname = ? WHERE id = ?;

-- name: SetMachineSeenAt :execrows
UPDATE machines SET last_seen = MAX(last_seen, CAST(sqlc.arg(seen) AS INTEGER)) WHERE id = sqlc.arg(id);

-- name: ListMachineStackNames :many
SELECT name FROM stacks WHERE machine = sqlc.arg(machine) OR build_machine = sqlc.arg(machine) ORDER BY name;

-- name: ListMachineGatewayNetworks :many
SELECT docker_network FROM dns_gateways WHERE machine = ? ORDER BY created_at;

-- name: DeleteMachine :execrows
DELETE FROM machines WHERE id = ?;

-- name: RevokeMachineRunnerCredentials :exec
UPDATE runner_credentials SET revoked_at = ?
WHERE revoked_at IS NULL AND runner_id IN (SELECT id FROM runners WHERE machine_id = ? AND owner_user_id = '');

-- name: DeleteMachineRunners :exec
DELETE FROM runners WHERE machine_id = ? AND owner_user_id = '';

-- name: DeleteMachineTeardowns :exec
DELETE FROM pending_stack_teardowns WHERE machine = ?;

-- name: DeleteMachineEnrollments :exec
DELETE FROM runner_enrollment_codes WHERE machine = ? AND owner_user_id = '';
