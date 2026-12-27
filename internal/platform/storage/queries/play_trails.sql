-- name: CreatePlayTrail :one
-- The run records the play's newest instructions version in the same statement that inserts it.
INSERT INTO play_trails (id, workspace_id, play_id, play_label, target_type, target_id, project_id, conversation_id, starter_id, via, selected_memory_ids, custom_instructions, harness_session_id, state, started_at, ended_at, last_error, reply_message_id, activity, computer_id, provider, model, model_options, question, failure_reason, harness_project_id, worktree, passed_over, toolset, held_to, inputs, writes_memories, attempts_id, attempt, mcp_server_ids, instructions_version)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?,
    (SELECT MAX(v.version) FROM play_instruction_versions v WHERE v.play_id = sqlc.arg(version_play_id)))
RETURNING instructions_version;

-- name: GetPlayTrail :one
SELECT * FROM play_trails WHERE id = ?;

-- name: UpdatePlayTrail :execrows
UPDATE play_trails SET conversation_id = ?, harness_session_id = ?, state = ?, ended_at = ?, last_error = ?, reply_message_id = ?, activity = ?, question = ?, teammates_steer = ?, usage = ?
WHERE id = ?;

-- name: ClaimPlayTrail :execrows
-- Moves a run between states only from the one its caller read, so a Stop and an answer racing on it cannot both win. A run
-- set going drops why it had ended, which a boot would read as a Stop.
UPDATE play_trails SET state = sqlc.arg(state), ended_at = sqlc.arg(ended_at),
  last_error = CASE WHEN CAST(sqlc.arg(going) AS INTEGER) = 1 THEN '' ELSE last_error END
WHERE id = sqlc.arg(id) AND state = sqlc.arg(from_state);

-- name: ListPlayTrailsByTarget :many
SELECT * FROM play_trails WHERE target_type = ? AND target_id = ? ORDER BY started_at DESC, id DESC;

-- name: LatestPlayTrailForChoices :one
SELECT * FROM play_trails WHERE starter_id = ? AND play_id = ? AND project_id = ? ORDER BY started_at DESC, id DESC LIMIT 1;

-- name: ListActivePlayTrailsByTargets :many
SELECT * FROM play_trails WHERE target_type = ? AND target_id IN (sqlc.slice('ids')) AND state IN ('starting', 'running', 'waiting');

-- name: LatestPlayTrailInConversation :one
-- Never one put away when another attempt was kept.
SELECT * FROM play_trails WHERE conversation_id = ? AND archived = 0 ORDER BY started_at DESC, id DESC LIMIT 1;

-- name: ListRunningPlayTrails :many
-- The going ones come from idx_play_trails_computer_active alone, as in ListActiveRunTargets: a run's row carries its activity.
SELECT * FROM play_trails WHERE rowid IN (SELECT a.rowid FROM play_trails a WHERE a.state IN ('starting', 'running'));

-- name: ListCutPlayTrails :many
SELECT * FROM play_trails WHERE rowid IN (SELECT a.rowid FROM play_trails a WHERE a.state IN ('starting', 'running', 'waiting'))
  AND (state <> 'waiting' OR last_error <> '');

-- name: ListEndedPlayTrailsWithRunningRound :many
-- The rows the invariant clarification_round_ends_with_its_run reports.
SELECT t.* FROM play_trails t JOIN doc_clarification_rounds r ON r.trail_id = t.id
WHERE r.running = 1 AND t.state IN ('done', 'failed', 'interrupted');

-- name: ListRecentPlayTrails :many
SELECT * FROM play_trails WHERE harness_session_id <> '' AND (ended_at IS NULL OR ended_at >= sqlc.arg(since));

-- name: ListPlayRunsByIDs :many
SELECT sqlc.embed(play_trails),
       CAST(COALESCE(tp.prefix || '-' || t.number, '') AS TEXT) AS target_key,
       COALESCE(t.title, d.title, s.name, ip.name, '') AS target_title,
       CAST(COALESCE((SELECT q.auto_play_id FROM play_queue q WHERE q.trail_id = play_trails.id AND q.trail_id <> '' LIMIT 1), '') AS TEXT) AS auto_play_id
FROM play_trails
LEFT JOIN tickets t ON play_trails.target_type = 'ticket' AND t.id = play_trails.target_id
LEFT JOIN projects tp ON tp.id = t.project_id
LEFT JOIN docs d ON play_trails.target_type = 'doc' AND d.id = play_trails.target_id AND d.deleted_at IS NULL
LEFT JOIN stacks s ON play_trails.target_type = 'stack' AND s.id = play_trails.target_id
LEFT JOIN projects ip ON play_trails.target_type = 'interview' AND ip.id = play_trails.target_id
WHERE play_trails.id IN (SELECT value FROM json_each(sqlc.arg(ids)));

-- name: LatestRunningPlayTrailOn :one
-- Served by idx_play_trails_target: the target's trails newest first, stopping at the starter's running one.
SELECT id, play_label FROM play_trails
WHERE target_type = ? AND target_id = ? AND starter_id = ? AND state IN ('starting', 'running')
ORDER BY started_at DESC, id DESC LIMIT 1;

-- name: RecordTrailMemoryRead :exec
-- Only a memory of the run's own project counts, with the title it has now; a second read of it changes nothing.
INSERT INTO trail_memory_reads (trail_id, memory_id, title, read_at)
SELECT sqlc.arg(trail_id), m.id, m.title, sqlc.arg(read_at) FROM memories m
WHERE m.id = sqlc.arg(memory_id) AND m.project_id = sqlc.arg(project_id)
ON CONFLICT (trail_id, memory_id) DO NOTHING;

-- name: ListTrailMemoryReads :many
-- In read order, each by the memory's current title while it exists and by the one it had when read once it is gone.
SELECT r.memory_id, COALESCE(m.title, r.title) AS title, CAST(m.id IS NULL AS INTEGER) AS deleted
FROM trail_memory_reads r LEFT JOIN memories m ON m.id = r.memory_id
WHERE r.trail_id = ? ORDER BY r.read_at, r.rowid;

-- name: ListWaitingPlayQuestions :many
-- Served by idx_play_trails_waiting: every run waiting on a person, for an answer or for the computer to take one, with
-- when its starter was last reminded.
SELECT id, question, question_reminded_at FROM play_trails
WHERE state = 'waiting' AND question IS NOT NULL
  AND (json_extract(question, '$.answer') IS NULL OR json_extract(question, '$.waits_for') IS NOT NULL);

-- name: ListAnsweredWaitingPlayTrails :many
-- Served by idx_play_trails_waiting: the runs whose answer waits for the resource they share, longest asked first. One
-- whose person's account is closed stays out until it is active again, or the queue would retry it every minute.
SELECT * FROM play_trails
WHERE state = 'waiting' AND question IS NOT NULL AND json_extract(question, '$.answer') IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM users u WHERE u.id = starter_id AND u.account_status <> 'active')
ORDER BY json_extract(question, '$.asked_at'), id;

-- name: MarkPlayQuestionReminded :execrows
-- Only a run still waiting, and not reminded since its question was asked, takes the reminder.
UPDATE play_trails SET question_reminded_at = sqlc.arg(reminded_at)
WHERE id = sqlc.arg(id) AND state = 'waiting' AND COALESCE(question_reminded_at, 0) < sqlc.arg(asked_at);

-- name: ListPlayTrailPlaysByTarget :many
-- The plays that ran on a target, by workspace: what a page of its runs checks readability against, bounded by the plays.
SELECT DISTINCT workspace_id, play_id FROM play_trails WHERE target_type = ? AND target_id = ?;

-- name: ListPlayTrailsByIDs :many
SELECT * FROM play_trails WHERE id IN (SELECT value FROM json_each(sqlc.arg(ids)));

-- name: ListActiveRunTargets :many
-- The targets with a run going or queued, of every project: few, however many runs have ended. The + keeps SQLite from
-- walking every run of the type, so the active ones come from idx_play_trails_computer_active alone.
SELECT r.target_id FROM play_trails r
WHERE +r.target_type = sqlc.arg(target_type) AND r.rowid IN (SELECT a.rowid FROM play_trails a WHERE a.state IN ('starting', 'running', 'waiting'))
UNION
SELECT q.target_id FROM play_queue q WHERE q.status = 'queued' AND +q.target_type = sqlc.arg(target_type);

-- name: CountTicketFiledByRun :execrows
UPDATE play_trails SET tickets_filed = tickets_filed + 1 WHERE id = ? AND tickets_filed < sqlc.arg(most);

-- name: PlayTrailBuiltin :one
-- The built-in key of a run's play, and whether that play is gone.
SELECT CAST(COALESCE(p.builtin_key, '') AS TEXT) AS builtin_key, CAST(p.id IS NULL AS INTEGER) AS play_gone
FROM play_trails t LEFT JOIN plays p ON p.id = t.play_id WHERE t.id = ?;
