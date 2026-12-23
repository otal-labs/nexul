-- A repository renamed or transferred on the git host keeps every row that names it (ADR 0330). Each statement takes its
-- arguments in the same order, so RenameRepo hands every one the same values; names match case-insensitively, as the
-- host does, and OR IGNORE leaves a row the new name already has in place of its stale twin.

-- name: RenameProjectRepo :exec
UPDATE project_repos SET owner = sqlc.arg(new_owner), name = sqlc.arg(new_name), full_name = sqlc.arg(new_owner) || '/' || sqlc.arg(new_name)
WHERE lower(owner) = lower(sqlc.arg(old_owner)) AND lower(name) = lower(sqlc.arg(old_name));

-- name: RenameIssueSyncRepo :exec
UPDATE github_issue_sync SET owner = sqlc.arg(new_owner), repo = sqlc.arg(new_name)
WHERE lower(owner) = lower(sqlc.arg(old_owner)) AND lower(repo) = lower(sqlc.arg(old_name));

-- name: RenameIssueLinksRepo :exec
UPDATE OR IGNORE github_issue_links SET owner = sqlc.arg(new_owner), repo = sqlc.arg(new_name)
WHERE lower(owner) = lower(sqlc.arg(old_owner)) AND lower(repo) = lower(sqlc.arg(old_name));

-- name: RenameIssuePushesRepo :exec
UPDATE github_issue_pushes SET owner = sqlc.arg(new_owner), repo = sqlc.arg(new_name)
WHERE lower(owner) = lower(sqlc.arg(old_owner)) AND lower(repo) = lower(sqlc.arg(old_name));

-- name: RenameSecretScansRepo :exec
UPDATE secret_scans SET owner = sqlc.arg(new_owner), repo = sqlc.arg(new_name)
WHERE lower(owner) = lower(sqlc.arg(old_owner)) AND lower(repo) = lower(sqlc.arg(old_name));

-- name: RenameSecretFindingsRepo :exec
UPDATE OR IGNORE secret_findings SET owner = sqlc.arg(new_owner), repo = sqlc.arg(new_name)
WHERE lower(owner) = lower(sqlc.arg(old_owner)) AND lower(repo) = lower(sqlc.arg(old_name));

-- name: RenameStackSyncsRepo :exec
UPDATE stack_syncs SET owner = sqlc.arg(new_owner), repo = sqlc.arg(new_name)
WHERE lower(owner) = lower(sqlc.arg(old_owner)) AND lower(repo) = lower(sqlc.arg(old_name));

-- name: RenameStacksBuildRepo :exec
UPDATE stacks SET build_repo_owner = sqlc.arg(new_owner), build_repo_name = sqlc.arg(new_name)
WHERE lower(build_repo_owner) = lower(sqlc.arg(old_owner)) AND lower(build_repo_name) = lower(sqlc.arg(old_name));

-- name: RenameTicketPRLinksRepo :exec
UPDATE OR IGNORE ticket_pr_links SET pr_owner = sqlc.arg(new_owner), pr_repo = sqlc.arg(new_name)
WHERE lower(pr_owner) = lower(sqlc.arg(old_owner)) AND lower(pr_repo) = lower(sqlc.arg(old_name));

-- name: RenameTicketBranchLinksRepo :exec
UPDATE OR IGNORE ticket_branch_links SET branch_owner = sqlc.arg(new_owner), branch_repo = sqlc.arg(new_name)
WHERE lower(branch_owner) = lower(sqlc.arg(old_owner)) AND lower(branch_repo) = lower(sqlc.arg(old_name));

-- name: RenameTicketPRReviewsRepo :exec
UPDATE OR IGNORE ticket_pr_reviews SET pr_owner = sqlc.arg(new_owner), pr_repo = sqlc.arg(new_name)
WHERE lower(pr_owner) = lower(sqlc.arg(old_owner)) AND lower(pr_repo) = lower(sqlc.arg(old_name));

-- name: RenameCodeReviewsRepo :exec
UPDATE OR IGNORE code_reviews SET repo = CAST(sqlc.arg(new_owner) AS TEXT) || '/' || CAST(sqlc.arg(new_name) AS TEXT)
WHERE lower(repo) = lower(CAST(sqlc.arg(old_owner) AS TEXT) || '/' || CAST(sqlc.arg(old_name) AS TEXT));

-- name: RenameDocsGitMirrorRepo :exec
UPDATE docs_git_mirrors SET repository = CAST(sqlc.arg(new_owner) AS TEXT) || '/' || CAST(sqlc.arg(new_name) AS TEXT)
WHERE lower(repository) = lower(CAST(sqlc.arg(old_owner) AS TEXT) || '/' || CAST(sqlc.arg(old_name) AS TEXT));

-- name: RenamePlayQueueRepo :exec
-- A pull request run's lock names the repository too, so a run queued after the rename waits on one started before it.
UPDATE play_queue SET repository = CAST(sqlc.arg(new_owner) AS TEXT) || '/' || CAST(sqlc.arg(new_name) AS TEXT),
  lock_key = replace(lock_key, ':' || lower(CAST(sqlc.arg(old_owner) AS TEXT) || '/' || CAST(sqlc.arg(old_name) AS TEXT)) || '#',
    ':' || lower(CAST(sqlc.arg(new_owner) AS TEXT) || '/' || CAST(sqlc.arg(new_name) AS TEXT)) || '#')
WHERE lower(repository) = lower(CAST(sqlc.arg(old_owner) AS TEXT) || '/' || CAST(sqlc.arg(old_name) AS TEXT));

-- name: RenameCIReportsRepo :exec
UPDATE OR IGNORE ci_reports SET repository = lower(CAST(sqlc.arg(new_owner) AS TEXT) || '/' || CAST(sqlc.arg(new_name) AS TEXT))
WHERE repository = lower(CAST(sqlc.arg(old_owner) AS TEXT) || '/' || CAST(sqlc.arg(old_name) AS TEXT));

-- name: RenameCITestRunsRepo :exec
UPDATE OR IGNORE ci_test_runs SET repository = lower(CAST(sqlc.arg(new_owner) AS TEXT) || '/' || CAST(sqlc.arg(new_name) AS TEXT))
WHERE repository = lower(CAST(sqlc.arg(old_owner) AS TEXT) || '/' || CAST(sqlc.arg(old_name) AS TEXT));

-- name: RenameComputerCheckoutsRepo :exec
UPDATE OR IGNORE pairing_project_checkouts SET repository = lower(CAST(sqlc.arg(new_owner) AS TEXT) || '/' || CAST(sqlc.arg(new_name) AS TEXT))
WHERE repository = lower(CAST(sqlc.arg(old_owner) AS TEXT) || '/' || CAST(sqlc.arg(old_name) AS TEXT));

-- name: RenameDeploysRepo :exec
UPDATE deploys SET repository = CAST(sqlc.arg(new_owner) AS TEXT) || '/' || CAST(sqlc.arg(new_name) AS TEXT)
WHERE lower(repository) = lower(CAST(sqlc.arg(old_owner) AS TEXT) || '/' || CAST(sqlc.arg(old_name) AS TEXT));

-- name: RenameWaitingPushesRepo :exec
-- A push that waits is matched with its rule by the repository in its name, push:owner/repo@branch.
UPDATE waiting_pushes SET rule_name = 'push:' || CAST(sqlc.arg(new_owner) AS TEXT) || '/' || CAST(sqlc.arg(new_name) AS TEXT) || '@' ||
  substr(rule_name, length('push:' || CAST(sqlc.arg(old_owner) AS TEXT) || '/' || CAST(sqlc.arg(old_name) AS TEXT) || '@') + 1)
WHERE lower(substr(rule_name, 1, length('push:' || CAST(sqlc.arg(old_owner) AS TEXT) || '/' || CAST(sqlc.arg(old_name) AS TEXT) || '@')))
  = lower('push:' || CAST(sqlc.arg(old_owner) AS TEXT) || '/' || CAST(sqlc.arg(old_name) AS TEXT) || '@');
