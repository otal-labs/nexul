-- The git host's id of an attached repository, which survives a rename or a transfer, so a delivery naming the repository
-- by its new owner/name still finds it (ADR 0330). 0 until the attach or the next delivery for it fills it.
ALTER TABLE project_repos ADD COLUMN github_id INTEGER NOT NULL DEFAULT 0;
-- Serves GetProjectRepoByGitHubID; a repository is attached once, so its id names one row.
CREATE UNIQUE INDEX IF NOT EXISTS idx_project_repos_github_id ON project_repos(github_id) WHERE github_id != 0;
