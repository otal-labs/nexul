-- name: CIReportTokenOfProject :one
SELECT created_at FROM ci_report_tokens WHERE project_id = ?;

-- name: UpsertCIReportToken :exec
INSERT INTO ci_report_tokens (project_id, token_hash, created_by, created_at) VALUES (?, ?, ?, ?)
ON CONFLICT(project_id) DO UPDATE SET token_hash = excluded.token_hash, created_by = excluded.created_by, created_at = excluded.created_at;

-- name: DeleteCIReportToken :exec
DELETE FROM ci_report_tokens WHERE project_id = ?;

-- name: ProjectOfCIReportToken :one
-- The token answers only while the account that made it is active.
SELECT project_id FROM ci_report_tokens WHERE token_hash = ?
  AND NOT EXISTS (SELECT 1 FROM users u WHERE u.id = created_by AND u.account_status <> 'active');

-- name: UpsertCIReport :exec
INSERT INTO ci_reports (id, project_id, repository, commit_sha, branch, suite, tests, passed, failed, skipped, pending, other, duration_ms, run_url, failed_tests, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(project_id, repository, commit_sha, suite) DO UPDATE SET
    id = excluded.id, branch = excluded.branch, tests = excluded.tests, passed = excluded.passed, failed = excluded.failed,
    skipped = excluded.skipped, pending = excluded.pending, other = excluded.other, duration_ms = excluded.duration_ms,
    run_url = excluded.run_url, failed_tests = excluded.failed_tests, created_at = excluded.created_at;

-- name: PruneCIReports :exec
-- Keeps a project's newest reports; served by idx_ci_reports_created.
DELETE FROM ci_reports WHERE ci_reports.project_id = sqlc.arg(project_id) AND ci_reports.id NOT IN (
    SELECT k.id FROM ci_reports k WHERE k.project_id = sqlc.arg(project_id) ORDER BY k.created_at DESC, k.id DESC LIMIT sqlc.arg(keep)
);

-- name: CIReportsOn :many
-- A ticket's candidates, at most a hundred: its heads by the unique key, its branches by idx_ci_reports_branch.
SELECT * FROM ci_reports
WHERE project_id = sqlc.arg(project_id) AND repository IN (SELECT value FROM json_each(sqlc.arg(repositories)))
  AND (commit_sha IN (SELECT value FROM json_each(sqlc.arg(commits))) OR branch IN (SELECT value FROM json_each(sqlc.arg(branches))))
ORDER BY created_at DESC, id DESC LIMIT 100;

-- name: TicketsWithPRHeadAt :many
-- A project's tickets with a pull request not closed unmerged whose head is commit: its mirrored check runs' commit,
-- else the one it was linked at, as the evidence block reads it (ADR 0225). Exact, so no cap can drop the one it ran on.
SELECT DISTINCT t.id FROM tickets t
JOIN ticket_pr_links l ON l.ticket_id = t.id
LEFT JOIN code_reviews r ON r.repo = l.pr_owner || '/' || l.pr_repo AND r.pr_number = l.pr_number
WHERE t.project_id = sqlc.arg(project_id) AND lower(l.pr_owner || '/' || l.pr_repo) = sqlc.arg(repository) AND l.pr_state != 'closed'
  AND COALESCE((SELECT c.head_sha FROM code_review_checks c WHERE c.review_id = r.id ORDER BY c.run_id DESC LIMIT 1), l.pr_sha) = sqlc.arg(commit_sha);

-- name: TicketsWithBranchOnRepository :many
SELECT DISTINCT t.id FROM tickets t JOIN ticket_branch_links b ON b.ticket_id = t.id
WHERE t.project_id = sqlc.arg(project_id) AND lower(b.branch_owner || '/' || b.branch_repo) = sqlc.arg(repository) AND b.branch_name = sqlc.arg(branch);

-- name: CITestRunsOfSuite :many
SELECT * FROM ci_test_runs WHERE project_id = ? AND repository = ? AND branch = ? AND suite = ?;

-- name: CITestNamesOnBranch :many
-- The tests a report watches for passes, by the primary key's prefix.
SELECT name FROM ci_test_runs WHERE project_id = ? AND repository = ? AND branch = ?;

-- name: UpsertCITestRuns :exec
-- One statement for a report's every changed test: runs is a JSON array of rows.
INSERT INTO ci_test_runs (project_id, repository, branch, suite, name, results, last_commit, flaky_at, updated_at)
SELECT sqlc.arg(project_id), sqlc.arg(repository), sqlc.arg(branch), sqlc.arg(suite), json_extract(value, '$.name'), json_extract(value, '$.results'),
    sqlc.arg(last_commit), json_extract(value, '$.flaky_at'), sqlc.arg(updated_at)
FROM json_each(sqlc.arg(runs)) WHERE true
ON CONFLICT(project_id, repository, branch, suite, name) DO UPDATE SET
    results = excluded.results, last_commit = excluded.last_commit, flaky_at = excluded.flaky_at, updated_at = excluded.updated_at;

-- name: PruneCITestRuns :exec
DELETE FROM ci_test_runs WHERE ci_test_runs.project_id = sqlc.arg(project_id) AND (ci_test_runs.repository, ci_test_runs.branch, ci_test_runs.suite, ci_test_runs.name) NOT IN (
    SELECT k.repository, k.branch, k.suite, k.name FROM ci_test_runs k WHERE k.project_id = sqlc.arg(project_id)
    ORDER BY k.updated_at DESC, k.repository, k.branch, k.suite, k.name LIMIT sqlc.arg(keep)
);

-- name: CITestRunsOf :many
-- The tests a ticket's reports name: keys is a JSON array of [repository, branch, suite, name], each looked up by the
-- primary key, json_each held outer by the CROSS JOIN (TestCITestRunsOf_LooksUpEachKey).
SELECT r.* FROM json_each(sqlc.arg(keys)) k CROSS JOIN ci_test_runs r
WHERE r.project_id = sqlc.arg(project_id) AND r.repository = json_extract(k.value, '$[0]') AND r.branch = json_extract(k.value, '$[1]')
    AND r.suite = json_extract(k.value, '$[2]') AND r.name = json_extract(k.value, '$[3]');
