package storage

import (
	"os"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/workspace"
)

// notRepositoryNames are columns named like a repository's owner/name that hold something else.
var notRepositoryNames = map[string]string{
	"plays.repository": "which of the project's repositories by role, app or tests",
}

// TestRenameRepo_EveryColumnNamingARepositoryIsRewritten: a new table that stores a repository's owner/name must be
// rewritten by repo_renames.sql when the git host renames it, or a renamed repository silently drops out of it.
func TestRenameRepo_EveryColumnNamingARepositoryIsRewritten(t *testing.T) {
	t.Parallel()
	sqlText, err := os.ReadFile("queries/repo_renames.sql")
	require.NoError(t, err)
	covered := map[string]bool{}
	for _, m := range regexp.MustCompile(`UPDATE (?:OR IGNORE )?(\w+) SET ([^\n]+)`).FindAllStringSubmatch(string(sqlText), -1) {
		for _, col := range regexp.MustCompile(`(\w+) = `).FindAllStringSubmatch(m[2], -1) {
			covered[m[1]+"."+col[1]] = true
		}
	}
	rows, err := newTestDB(t).QueryContext(t.Context(),
		`SELECT m.name || '.' || p.name FROM sqlite_master m, pragma_table_info(m.name) p WHERE m.type = 'table'`)
	require.NoError(t, err)
	defer func() { require.NoError(t, rows.Close()) }()
	repoColumn := regexp.MustCompile(`\.((\w+_)?(owner|repo|repository)|build_repo_(owner|name))$`)
	for rows.Next() {
		var col string
		require.NoError(t, rows.Scan(&col))
		if !repoColumn.MatchString(col) || notRepositoryNames[col] != "" {
			continue
		}
		assert.True(t, covered[col], "%s names a repository: rewrite it in queries/repo_renames.sql, or list it in notRepositoryNames", col)
	}
	require.NoError(t, rows.Err())
}

// TestRenameRepo_MovesTheAttachmentAndWhatHangsOffIt: the issue sync and secret scan rows key on the attachment's name,
// so they move in the same transaction; a stack, the docs mirror and a queued run's pull request lock follow, and the id stays with the attachment.
func TestRenameRepo_MovesTheAttachmentAndWhatHangsOffIt(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := newTestStore(t)
	require.NoError(t, s.Projects.AddRepo(ctx, "project-general", workspace.RepoRef{Owner: "acme", Name: "app", FullName: "acme/app", ConnectorID: "github", Role: workspace.RepoRoleApp, GitHubID: 42}))
	stack := newTestStack("svc-1")
	stack.BuildSource = &deploy.BuildSource{RepoOwner: "acme", RepoName: "app", Branch: "main"}
	require.NoError(t, s.Stacks.Create(ctx, stack))
	for _, stmt := range []string{
		`INSERT INTO github_issue_sync (project_id, owner, repo) VALUES ('project-general', 'acme', 'app')`,
		`INSERT INTO secret_scans (project_id, owner, repo, changed_at) VALUES ('project-general', 'acme', 'app', 0)`,
		`INSERT INTO stack_syncs (project_id, owner, repo, path, updated_at) VALUES ('project-general', 'acme', 'app', 'nexul.yml', 0)`,
		`INSERT INTO deploys (id, service, target, image, status, strategy, created_at, updated_at, repository) VALUES ('d-1', 'app', 'm', '', 'healthy', 'compose', 0, 0, 'Acme/App')`,
		`INSERT INTO waiting_pushes (stack_id, ref, rule_name, deploy_id, created_at) VALUES ('svc-1', 'fa31c2e', 'push:Acme/App@release/acme/app@2', 'd-1', 0)`,
		`INSERT INTO docs_git_mirrors (project_id, repository, path, updated_at) VALUES ('project-general', 'Acme/App', 'docs', 0)`,
		`INSERT INTO play_queue (id, workspace_id, project_id, target_type, target_id, play_id, play_label, auto_play_id, run_on, moment,
			via, priority, status, queued_at, not_before, repository, lock_key)
			VALUES ('q-1', 'workspace-default', 'project-general', 'ticket', 't-1', 'p-1', 'Review', 'a-1', '', 'pull_request',
			'auto', 0, 'started', 0, 0, 'acme/app', 'pull_request:workspace-default:acme/app#7')`,
	} {
		_, err := s.db.ExecContext(ctx, stmt)
		require.NoError(t, err)
	}

	require.NoError(t, s.Projects.RenameRepo(ctx, "acme", "app", "globex", "web"))

	ref, err := s.Projects.GetRepoByGitHubID(ctx, 42)
	require.NoError(t, err)
	assert.Equal(t, "globex/web", ref.FullName)
	for query, want := range map[string]string{
		`SELECT owner || '/' || repo FROM github_issue_sync`:                               "globex/web",
		`SELECT owner || '/' || repo FROM secret_scans`:                                    "globex/web",
		`SELECT owner || '/' || repo FROM stack_syncs`:                                     "globex/web",
		`SELECT repository FROM docs_git_mirrors`:                                          "globex/web",
		`SELECT build_repo_owner || '/' || build_repo_name FROM stacks WHERE id = 'svc-1'`: "globex/web",
		`SELECT repository FROM deploys`:                                                   "globex/web",
		`SELECT rule_name FROM waiting_pushes`:                                             "push:globex/web@release/acme/app@2",
		`SELECT repository || ' ' || lock_key FROM play_queue`:                             "globex/web pull_request:workspace-default:globex/web#7",
	} {
		var got string
		require.NoError(t, s.db.QueryRowContext(ctx, query).Scan(&got))
		assert.Equal(t, want, got, query)
	}
}

func TestRenameRepo_OntoAnotherAttachmentIsAConflictAndChangesNothing(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := newTestStore(t)
	for _, name := range []string{"app", "web"} {
		require.NoError(t, s.Projects.AddRepo(ctx, "project-general", workspace.RepoRef{Owner: "acme", Name: name, FullName: "acme/" + name, ConnectorID: "github", Role: workspace.RepoRoleApp}))
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO github_issue_sync (project_id, owner, repo) VALUES ('project-general', 'acme', 'app')`)
	require.NoError(t, err)

	require.ErrorIs(t, s.Projects.RenameRepo(ctx, "acme", "app", "acme", "web"), apperrs.ErrConflict)

	var repo string
	require.NoError(t, s.db.QueryRowContext(ctx, `SELECT repo FROM github_issue_sync`).Scan(&repo))
	assert.Equal(t, "app", repo)
}

// TestAddRepo_TheSameRepositoryInAnotherCaseIsAConflict: GitHub names are case-insensitive, so Acme/App is acme/app and
// can't be attached to a second project.
func TestAddRepo_TheSameRepositoryInAnotherCaseIsAConflict(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := newTestStore(t)
	require.NoError(t, s.Projects.AddRepo(ctx, "project-general", workspace.RepoRef{Owner: "acme", Name: "app", FullName: "acme/app", ConnectorID: "github", Role: workspace.RepoRoleApp}))

	err := s.Projects.AddRepo(ctx, "project-general", workspace.RepoRef{Owner: "Acme", Name: "App", FullName: "Acme/App", ConnectorID: "github", Role: workspace.RepoRoleApp})

	require.ErrorIs(t, err, apperrs.ErrConflict)
	ref, err := s.Projects.GetRepoByFullName(ctx, "ACME", "APP")
	require.NoError(t, err, "a lookup in any case finds the one attachment")
	assert.Equal(t, "acme/app", ref.FullName)
}
