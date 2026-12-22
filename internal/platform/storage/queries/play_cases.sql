-- name: InsertPlayCase :execrows
-- Only while the play keeps fewer live cases than the most it may.
INSERT INTO play_cases (id, play_id, project_id, ticket_id, trail_id, ticket_key, title, body, stranger, custom_instructions, told_by, inputs, check_command, base_commit, created_by, created_at)
SELECT sqlc.arg(id), sqlc.arg(play_id), sqlc.arg(project_id), sqlc.arg(ticket_id), sqlc.arg(trail_id), sqlc.arg(ticket_key), sqlc.arg(title), sqlc.arg(body), sqlc.arg(stranger),
    sqlc.arg(custom_instructions), sqlc.arg(told_by), sqlc.arg(inputs), sqlc.arg(check_command), sqlc.arg(base_commit), sqlc.arg(created_by), sqlc.arg(created_at)
WHERE (SELECT COUNT(*) FROM play_cases c WHERE c.play_id = sqlc.arg(play_id) AND c.archived_at IS NULL) < CAST(sqlc.arg(most) AS INTEGER);

-- name: GetPlayCase :one
SELECT * FROM play_cases WHERE id = ?;

-- name: ListPlayCases :many
-- A page of the play's cases in the projects given, newest first, without the ticket's text.
SELECT id, play_id, project_id, ticket_id, ticket_key, title, stranger, check_command, base_commit, created_by, created_at, archived_at
FROM play_cases
WHERE play_id = sqlc.arg(play_id) AND (archived_at IS NOT NULL) = CAST(sqlc.arg(archived) AS INTEGER)
  AND (CAST(sqlc.arg(all_projects) AS INTEGER) = 1 OR project_id IN (SELECT value FROM json_each(sqlc.arg(project_ids))))
ORDER BY created_at DESC, id DESC LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountPlayCases :one
SELECT COUNT(*) FROM play_cases
WHERE play_id = sqlc.arg(play_id) AND (archived_at IS NOT NULL) = CAST(sqlc.arg(archived) AS INTEGER)
  AND (CAST(sqlc.arg(all_projects) AS INTEGER) = 1 OR project_id IN (SELECT value FROM json_each(sqlc.arg(project_ids))));

-- name: ListLatestCaseRuns :many
-- The newest run of each case's two versions run last, so an old text stands beside the new one.
SELECT id, case_id, version, person_id, computer, started_from, model, state, exit_code, error, output, created_at, started_at, ended_at FROM (
    SELECT n.*, ROW_NUMBER() OVER (PARTITION BY n.case_id ORDER BY n.created_at DESC, n.id DESC) AS place FROM (
        SELECT r.*, ROW_NUMBER() OVER (PARTITION BY r.case_id, r.version ORDER BY r.created_at DESC, r.id DESC) AS nth
        FROM play_case_runs r WHERE r.case_id IN (SELECT value FROM json_each(sqlc.arg(case_ids)))
    ) n WHERE n.nth = 1
) WHERE place <= 2 ORDER BY case_id, version;

-- name: SetPlayCaseArchived :execrows
-- Restoring counts against the most live cases a play may keep, as saving does.
UPDATE play_cases SET archived_at = sqlc.narg(archived_at)
WHERE play_cases.id = sqlc.arg(id) AND (sqlc.narg(archived_at) IS NOT NULL
  OR (SELECT COUNT(*) FROM play_cases c WHERE c.play_id = play_cases.play_id AND c.archived_at IS NULL) < CAST(sqlc.arg(most) AS INTEGER));

-- name: CountOpenCaseRuns :one
-- The runs of a case that are going, and the agents that may be.
SELECT (SELECT COUNT(*) FROM play_case_runs r WHERE r.case_id = sqlc.arg(case_id) AND r.state IN ('queued', 'running', 'checking', 'stopping'))
    + (SELECT COUNT(*) FROM play_case_turns t WHERE t.case_id = sqlc.arg(case_id));

-- name: InsertCaseRun :exec
INSERT INTO play_case_runs (id, case_id, version, person_id, computer, started_from, model, state, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: PruneCaseRuns :exec
DELETE FROM play_case_runs WHERE play_case_runs.case_id = sqlc.arg(case_id) AND play_case_runs.id NOT IN (
    SELECT k.id FROM play_case_runs k WHERE k.case_id = sqlc.arg(case_id) ORDER BY k.created_at DESC, k.id DESC LIMIT sqlc.arg(keep));

-- name: GetCaseRun :one
SELECT * FROM play_case_runs WHERE id = ?;

-- name: UpdateCaseRun :execrows
UPDATE play_case_runs SET state = ?, exit_code = ?, error = ?, output = ?, started_at = ?, ended_at = ? WHERE id = ?;

-- name: MarkCaseRunStopping :execrows
-- Only a run whose agent is still at work, so a stop that lands as it ends changes nothing.
UPDATE play_case_runs SET state = 'stopping', error = sqlc.arg(reason) WHERE id = sqlc.arg(id) AND state IN ('running', 'stopping');

-- name: HoldCaseRunsAfterRestart :exec
-- The runs whose agent may still be going, which nobody follows any more.
UPDATE play_case_runs SET state = 'stopping', error = sqlc.arg(reason)
WHERE state IN ('running', 'checking', 'stopping') AND id IN (SELECT run_id FROM play_case_turns);

-- name: EndCaseRunsAfterRestart :exec
UPDATE play_case_runs SET state = 'error', error = sqlc.arg(reason), ended_at = sqlc.arg(at)
WHERE state IN ('queued', 'running', 'checking', 'stopping') AND id NOT IN (SELECT run_id FROM play_case_turns);

-- name: OpenCaseTurn :execrows
-- Only for a run that is still there, so a deleted case's agent is not started.
INSERT INTO play_case_turns (run_id, case_id, person_id, computer_id, session_id, turn_id, opened_at)
SELECT r.id, r.case_id, sqlc.arg(person_id), sqlc.arg(computer_id), sqlc.arg(session_id), sqlc.arg(turn_id), sqlc.arg(opened_at)
FROM play_case_runs r WHERE r.id = sqlc.arg(run_id)
ON CONFLICT (run_id) DO UPDATE SET session_id = excluded.session_id, turn_id = excluded.turn_id;

-- name: ListCaseTurns :many
SELECT * FROM play_case_turns WHERE sqlc.arg(computer_id) = '' OR computer_id = sqlc.arg(computer_id) ORDER BY opened_at;

-- name: DeleteCaseTurn :exec
DELETE FROM play_case_turns WHERE run_id = ?;

-- name: DeletePlayCase :execrows
DELETE FROM play_cases WHERE id = ?;

-- name: PruneArchivedCases :exec
-- A case put away over a year ago goes, with its copy of the ticket and its runs.
DELETE FROM play_cases WHERE archived_at IS NOT NULL AND archived_at < sqlc.arg(before);
