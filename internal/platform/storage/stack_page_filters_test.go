package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

var everyStack = deploy.DeployScope{All: true}

// newStackPageStore has stacks api, blog, shop and web in the general project, copy of shop, beta in workspace ws-2, and
// loose in no project.
func newStackPageStore(t *testing.T) *Store {
	t.Helper()
	s := newTestStore(t)
	require.NoError(t, s.Workspaces.Create(t.Context(), newTestWorkspace("ws-2", "Beta")))
	seedProject(t, s, "p-beta", "ws-2", "BET")
	for id, projectID := range map[string]string{"web": "project-general", "shop": "project-general", "blog": "project-general", "api": "project-general", "beta": "p-beta", "loose": ""} {
		st := newTestStack(id)
		st.Name, st.Slug, st.ProjectID = id, id, projectID
		require.NoError(t, s.Stacks.Create(t.Context(), st))
	}
	seedCopy(t, s, "copy", "shop", "mini")
	return s
}

func execAll(t *testing.T, s *Store, stmts string) {
	t.Helper()
	_, err := s.db.ExecContext(t.Context(), stmts)
	require.NoError(t, err)
}

func pagedStacks(t *testing.T, s *Store, f deploy.StackFilter, scope deploy.DeployScope, w paging.Window) ([]string, int) {
	t.Helper()
	stacks, total, err := s.Stacks.Page(t.Context(), f, scope, w)
	require.NoError(t, err)
	out := []string{}
	for _, st := range stacks {
		out = append(out, st.ID)
	}
	return out, total
}

func TestStacksRepo_Page_IsTheReachedBaseStacksByName(t *testing.T) {
	t.Parallel()
	s := newStackPageStore(t)
	ten := paging.Window{Limit: 10}
	for _, tt := range []struct {
		name  string
		f     deploy.StackFilter
		scope deploy.DeployScope
		w     paging.Window
		want  []string
		total int
	}{
		{"all", deploy.StackFilter{}, everyStack, ten, []string{"api", "beta", "blog", "loose", "shop", "web"}, 6},
		{"a second page", deploy.StackFilter{}, everyStack, paging.Window{Limit: 2, Offset: 2}, []string{"blog", "loose"}, 6},
		{"past the end", deploy.StackFilter{}, everyStack, paging.Window{Limit: 2, Offset: 9}, []string{}, 6},
		{"one project's", deploy.StackFilter{ProjectID: "p-beta"}, everyStack, ten, []string{"beta"}, 1},
		{"one workspace's", deploy.StackFilter{WorkspaceID: "workspace-default"}, everyStack, ten, []string{"api", "blog", "shop", "web"}, 4},
		{"of the projects a person reads", deploy.StackFilter{}, deploy.DeployScope{ProjectIDs: []string{"p-beta"}}, ten, []string{"beta"}, 1},
		{"with a stack's own rules", deploy.StackFilter{}, deploy.DeployScope{ProjectIDs: []string{"project-general"}, Allowed: []string{"beta"}, Denied: []string{"shop"}}, ten, []string{"api", "beta", "blog", "web"}, 4},
		{"of nothing", deploy.StackFilter{}, deploy.DeployScope{}, ten, []string{}, 0},
		{"in no project, for who reads every machine", deploy.StackFilter{}, deploy.DeployScope{Anywhere: true, AllMachines: true}, ten, []string{"loose"}, 1},
	} {
		got, total := pagedStacks(t, s, tt.f, tt.scope, tt.w)
		assert.Equal(t, tt.want, got, tt.name)
		assert.Equal(t, tt.total, total, tt.name)
	}
}

func TestStacksRepo_Page_FindsAStackByNameRepositoryOrOwner(t *testing.T) {
	t.Parallel()
	s := newStackPageStore(t)
	mustCreateUser(t, s, "u-1", "Alice")
	seedDefaultRoles(t, s)
	foreign := newTestRole("role-beta", "ws-2")
	foreign.Name = "Member"
	require.NoError(t, s.Roles.Create(t.Context(), foreign))
	execAll(t, s, `UPDATE stacks SET build_repo_owner = 'Acme', build_repo_name = 'Storefront' WHERE id = 'web'`)
	for stackID, o := range map[string]deploy.Ownership{"api": {OwnerID: "u-1"}, "blog": {OwnerRole: "role-member"}, "shop": {OwnerRole: "role-beta"}} {
		require.NoError(t, s.StackOwnership.SetOwnership(t.Context(), stackID, o, lookedAt))
	}
	for query, want := range map[string][]string{
		"SHO": {"shop"}, "acme/store": {"web"}, "alice": {"api"}, "member": {"blog"}, "%": {}, "nothing": {},
	} {
		got, _ := pagedStacks(t, s, deploy.StackFilter{Query: query}, everyStack, paging.Window{Limit: 10})
		assert.Equal(t, want, got, query)
	}
}

func TestStacksRepo_Page_ByHealth(t *testing.T) {
	t.Parallel()
	s := newStackPageStore(t)
	execAll(t, s, `INSERT INTO service_outages (id, stack_id, service, container, started_at, ended_at) VALUES ('o-1', 'api', 'api', 'c', 1, NULL), ('o-2', 'web', 'api', 'c', 1, 2);
INSERT INTO stack_checks (id, stack_id, kind, name, interval_seconds, enabled, failing_since, created_at, updated_at) VALUES
('k-1', 'blog', 'http', 'Page', 60, 1, 5, 1, 1), ('k-2', 'shop', 'http', 'Page', 60, 0, 5, 1, 1);
INSERT INTO error_rate_episodes (id, stack_id, started_at, peak_percent, requests, errors, limit_percent, window_minutes, min_requests, ended_at) VALUES
('e-1', 'shop', 1, 9, 9, 9, 5, 5, 5, NULL), ('e-2', 'api', 1, 9, 9, 9, 5, 5, 5, NULL), ('e-3', 'web', 1, 9, 9, 9, 5, 5, 5, 2);
INSERT INTO stacks (id, project_id, name, slug, machine, strategy, created_at, updated_at) VALUES ('sick', 'project-general', 'sick', 'sick', 'm', 'run', 1, 1);
INSERT INTO degraded_episodes (id, stack_id, service, container, started_at, ended_at) VALUES ('h-1', 'sick', 'api', 'c', 1, NULL), ('h-2', 'web', 'api', 'c', 1, 2), ('h-3', 'api', 'api', 'c', 1, NULL)`)
	for health, want := range map[string][]string{"down": {"api", "blog"}, "degraded": {"shop", "sick"}, "ok": {"web"}} {
		got, total := pagedStacks(t, s, deploy.StackFilter{ProjectID: "project-general", Health: health}, everyStack, paging.Window{Limit: 10})
		assert.Equal(t, want, got, health)
		assert.Equal(t, len(want), total, health)
	}
}

// passRules makes shop pass every scorecard rule, with runbook doc d-1, and each other stack miss one narrowly.
func passRules(t *testing.T, s *Store) {
	t.Helper()
	mustCreateUser(t, s, "u-1", "alice")
	require.NoError(t, s.Roles.Create(t.Context(), newTestRole("role-beta", "ws-2")))
	require.NoError(t, s.StackOwnership.SetOwnership(t.Context(), "shop", deploy.Ownership{OwnerID: "u-1"}, lookedAt))
	require.NoError(t, s.StackOwnership.SetOwnership(t.Context(), "blog", deploy.Ownership{OwnerRole: "role-beta"}, lookedAt))
	for _, id := range []string{"d-1", "d-archived"} {
		require.NoError(t, s.Docs.Create(t.Context(), newTestDoc(id)))
	}
	require.NoError(t, s.StackRunbooks.Add(t.Context(), "shop", "d-1", lookedAt))
	require.NoError(t, s.StackRunbooks.Add(t.Context(), "blog", "d-archived", lookedAt))
	require.NoError(t, s.Docs.SetArchived(t.Context(), "d-archived", true))
	execAll(t, s, `UPDATE stacks SET crash_tickets = 1, error_rate_enabled = 1 WHERE id = 'shop';
INSERT INTO stack_checks (id, stack_id, kind, name, interval_seconds, enabled, created_at, updated_at) VALUES ('k-1', 'shop', 'http', 'Page', 60, 1, 1, 1), ('k-2', 'blog', 'http', 'Page', 60, 0, 1, 1);
INSERT INTO status_pages (project_id, site, title, updated_by, updated_at) VALUES ('project-general', 'acme', 'Acme', 'u-1', 1);
INSERT INTO status_page_stacks (project_id, stack_id, name, position) VALUES ('project-general', 'shop', 'Shop', 0);
INSERT INTO backup_settings (id, enabled, updated_at) VALUES (1, 1, 1) ON CONFLICT (id) DO UPDATE SET enabled = 1`)
}

func TestStacksRepo_Page_FailingARule(t *testing.T) {
	t.Parallel()
	s := newStackPageStore(t)
	passRules(t, s)
	failing := func(rule deploy.ScorecardRule, open ...string) []string {
		got, _ := pagedStacks(t, s, deploy.StackFilter{ProjectID: "project-general", Failing: rule, OpenDocs: open}, everyStack, paging.Window{Limit: 10})
		return got
	}
	for _, rule := range []deploy.ScorecardRule{deploy.RuleOwner, deploy.RuleHealthCheck, deploy.RuleCrashTickets, deploy.RuleErrorRate, deploy.RuleStatusPage} {
		assert.Equal(t, []string{"api", "blog", "web"}, failing(rule), rule)
	}
	assert.Equal(t, []string{"api", "blog", "web"}, failing(deploy.RuleRunbook, "d-1", "d-archived"), "an archived runbook is none")
	assert.Equal(t, []string{"api", "blog", "shop", "web"}, failing(deploy.RuleRunbook), "one the caller may not open is not counted")
	assert.Empty(t, failing(deploy.RuleBackups), "backups are the instance's")
	execAll(t, s, `UPDATE backup_settings SET enabled = 0; UPDATE status_pages SET site = ''`)
	assert.Len(t, failing(deploy.RuleBackups), 4)
	assert.Len(t, failing(deploy.RuleStatusPage), 4, "a page nobody can open")
}

func TestStacksRepo_CountPassing_IsThoseThatPassEveryRule(t *testing.T) {
	t.Parallel()
	s := newStackPageStore(t)
	passRules(t, s)
	all := []deploy.ScorecardRule{deploy.RuleOwner, deploy.RuleRunbook, deploy.RuleHealthCheck, deploy.RuleCrashTickets, deploy.RuleErrorRate, deploy.RuleBackups, deploy.RuleStatusPage}
	for _, tt := range []struct {
		name  string
		f     deploy.StackFilter
		scope deploy.DeployScope
		rules []deploy.ScorecardRule
		want  int
	}{
		{"every rule", deploy.StackFilter{OpenDocs: []string{"d-1"}}, everyStack, all, 1},
		{"every rule, with a runbook the caller may not open", deploy.StackFilter{}, everyStack, all, 0},
		{"the instance's rule", deploy.StackFilter{ProjectID: "project-general"}, everyStack, []deploy.ScorecardRule{deploy.RuleBackups}, 4},
		{"no rule", deploy.StackFilter{Query: "b"}, everyStack, nil, 3},
		{"out of reach", deploy.StackFilter{OpenDocs: []string{"d-1"}}, deploy.DeployScope{ProjectIDs: []string{"p-beta"}}, all, 0},
	} {
		n, err := s.Stacks.CountPassing(t.Context(), tt.f, tt.scope, tt.rules)
		require.NoError(t, err)
		assert.Equal(t, tt.want, n, tt.name)
	}
}

func TestStacksRepo_ReachedRunbooks_AreTheLiveOnesByProject(t *testing.T) {
	t.Parallel()
	s := newStackPageStore(t)
	passRules(t, s)
	beta := newTestDoc("d-beta")
	beta.ProjectID = "p-beta"
	require.NoError(t, s.Docs.Create(t.Context(), beta))
	require.NoError(t, s.Docs.Create(t.Context(), newTestDoc("d-trashed")))
	require.NoError(t, s.StackRunbooks.Add(t.Context(), "beta", "d-beta", lookedAt))
	require.NoError(t, s.StackRunbooks.Add(t.Context(), "web", "d-1", lookedAt))
	require.NoError(t, s.StackRunbooks.Add(t.Context(), "web", "d-trashed", lookedAt))
	require.NoError(t, s.Docs.Trash(t.Context(), "d-trashed", "alice", lookedAt.Add(time.Hour)))
	for _, tt := range []struct {
		name  string
		f     deploy.StackFilter
		scope deploy.DeployScope
		want  map[string][]string
	}{
		{"all", deploy.StackFilter{}, everyStack, map[string][]string{"project-general": {"d-1"}, "p-beta": {"d-beta"}}},
		{"one workspace's", deploy.StackFilter{WorkspaceID: "ws-2"}, everyStack, map[string][]string{"p-beta": {"d-beta"}}},
		{"of the stacks a person reads", deploy.StackFilter{}, deploy.DeployScope{ProjectIDs: []string{"p-beta"}}, map[string][]string{"p-beta": {"d-beta"}}},
		{"of nothing", deploy.StackFilter{}, deploy.DeployScope{}, map[string][]string{}},
	} {
		got, err := s.Stacks.ReachedRunbooks(t.Context(), tt.f, tt.scope)
		require.NoError(t, err)
		assert.Equal(t, tt.want, got, tt.name)
	}
}
