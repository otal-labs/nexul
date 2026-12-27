-- name: CreatePAT :exec
INSERT INTO personal_access_tokens (id, user_id, name, token_hash, prefix, created_at, computer_id, oauth_client_id, refresh_hash, expires_at, toolset, ask_tools, project_ids, run_computer_id, run_trail_id, writes_memories)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetPATByHash :one
SELECT * FROM personal_access_tokens WHERE token_hash = ?;

-- name: ListActiveRunPATs :many
-- A run's own token is the only kind with an expiry and no sign-in client (ADR 0210, ADR 0228).
SELECT * FROM personal_access_tokens WHERE revoked_at IS NULL AND expires_at IS NOT NULL AND oauth_client_id = '';

-- name: RunTokenOnThread :one
SELECT EXISTS (SELECT 1 FROM play_trails t JOIN personal_access_tokens p ON p.run_trail_id = t.id AND p.run_computer_id = t.computer_id
    WHERE t.harness_session_id = sqlc.arg(thread) AND t.harness_session_id != '' AND t.computer_id = sqlc.arg(computer_id)
      AND t.state IN ('starting', 'running', 'waiting') AND p.revoked_at IS NULL);

-- name: ListPATsByUser :many
SELECT * FROM personal_access_tokens WHERE user_id = ? ORDER BY created_at DESC, rowid DESC;

-- name: RevokePAT :execrows
UPDATE personal_access_tokens SET revoked_at = ? WHERE id = ? AND user_id = ? AND revoked_at IS NULL;

-- name: TouchPATLastUsed :exec
UPDATE personal_access_tokens SET last_used_at = ? WHERE id = ? AND revoked_at IS NULL;

-- name: GetActiveComputerPAT :one
SELECT * FROM personal_access_tokens
WHERE user_id = ? AND computer_id = ? AND computer_id != '' AND revoked_at IS NULL;

-- name: RotatePATByRefresh :one
UPDATE personal_access_tokens
SET token_hash = sqlc.arg(token_hash), refresh_hash = sqlc.arg(refresh_hash), expires_at = sqlc.arg(expires_at), prefix = sqlc.arg(prefix),
    previous_refresh_hash = refresh_hash
WHERE refresh_hash = sqlc.arg(old_refresh_hash) AND oauth_client_id = sqlc.arg(oauth_client_id) AND revoked_at IS NULL
    AND expires_at > sqlc.arg(expires_after)
    AND EXISTS (SELECT 1 FROM users u WHERE u.id = user_id AND u.account_status = 'active')
RETURNING *;

-- name: GetPATByPreviousRefresh :one
SELECT * FROM personal_access_tokens WHERE previous_refresh_hash = ? AND revoked_at IS NULL;

-- name: SetPATAskTools :execrows
UPDATE personal_access_tokens SET ask_tools = ? WHERE id = ? AND user_id = ? AND revoked_at IS NULL;

-- name: SetPATProjects :execrows
UPDATE personal_access_tokens SET project_ids = ? WHERE id = ? AND user_id = ? AND revoked_at IS NULL;

-- name: GetNewestComputerPAT :one
SELECT * FROM personal_access_tokens
WHERE user_id = ? AND computer_id = ? AND computer_id != ''
ORDER BY created_at DESC, rowid DESC LIMIT 1;

-- name: ListRunAskTools :many
-- The ask-first lists a new run of the person takes: every token of theirs but a run's own, unrevoked or the newest of
-- its computer, since setting that computer up again carries it on.
SELECT p.ask_tools FROM personal_access_tokens p
WHERE p.user_id = sqlc.arg(user_id) AND p.ask_tools != '[]' AND NOT (p.expires_at IS NOT NULL AND p.oauth_client_id = '')
    AND (p.revoked_at IS NULL OR (p.computer_id != '' AND p.id = (
        SELECT n.id FROM personal_access_tokens n WHERE n.user_id = p.user_id AND n.computer_id = p.computer_id
        ORDER BY n.created_at DESC, n.rowid DESC LIMIT 1)));
