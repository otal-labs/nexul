-- The Gitea and Forgejo instances a workspace connected (ADR 0525). key is what a repository's owner names the host by, as
-- in acme@git.example.com, and stays with the address. token and clone_token are sealed with the instance key.
CREATE TABLE IF NOT EXISTS git_hosts (
    id           TEXT    PRIMARY KEY,
    workspace_id TEXT    NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    key          TEXT    NOT NULL,
    kind         TEXT    NOT NULL,
    address      TEXT    NOT NULL,
    version      TEXT    NOT NULL DEFAULT '',
    account      TEXT    NOT NULL DEFAULT '',
    token        TEXT    NOT NULL,
    clone_token  TEXT    NOT NULL DEFAULT '',
    ca_cert      TEXT    NOT NULL DEFAULT '',
    connected_by TEXT    NOT NULL,
    created_at   INTEGER NOT NULL,
    updated_at   INTEGER NOT NULL,
    UNIQUE (workspace_id, key)
);
-- The id the repository's connected host gives it, '' and 0 for GitHub's, whose id is github_id: two hosts number alike.
ALTER TABLE project_repos ADD COLUMN git_host TEXT NOT NULL DEFAULT '';
ALTER TABLE project_repos ADD COLUMN host_repo_id INTEGER NOT NULL DEFAULT 0;
-- Made anew by each attach and part of the webhook's address and secret, so a webhook from before stops counting.
ALTER TABLE project_repos ADD COLUMN hook_version TEXT NOT NULL DEFAULT '';
-- Serves GetProjectRepoOnHost; a repository is attached once, so its id names one row.
CREATE UNIQUE INDEX IF NOT EXISTS idx_project_repos_git_host ON project_repos(git_host, host_repo_id) WHERE host_repo_id != 0;
