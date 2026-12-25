package deploy_test

import (
	"context"
	"database/sql"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

func TestCatalog_RefusesARuleItDoesNotKnow(t *testing.T) {
	svc := newService(t, openStore(t))
	_, err := svc.Catalog(t.Context(), deploy.StackFilter{Failing: "owner"})
	require.ErrorIs(t, err, apperrs.ErrFatal, "unwired, the catalog says so instead of scoring every stack zero")

	store := openStore(t)
	svc = newService(t, store)
	svc.SetCatalog(store.Stacks)
	_, err = svc.Catalog(t.Context(), deploy.StackFilter{Failing: "has_tests"})
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.Contains(t, err.Error(), "failing is one of")
}

// denyDocs is doc access that refuses the listed docs, as a folder rule would.
type denyDocs []string

func (d denyDocs) Readable(_ context.Context, _ string, docIDs []string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, id := range docIDs {
		out[id] = !slices.Contains(d, id)
	}
	return out, nil
}

func (denyDocs) OpenToTicketReaders(context.Context, string, []string) (map[string]bool, error) {
	return map[string]bool{}, nil
}

// noInstanceRead is a caller who reads stacks but not the instance's settings.
type noInstanceRead struct{ allowGate }

func (noInstanceRead) RequireAnywhere(_ context.Context, action permissions.Action) error {
	if action == permissions.InstanceRead {
		return apperrs.ErrForbidden
	}
	return nil
}

func newCatalogRig(t *testing.T) *deploy.Service {
	t.Helper()
	return newCatalogRigOn(t, migrated.DB(t))
}

func newCatalogRigOn(t *testing.T, db *sql.DB) *deploy.Service {
	t.Helper()
	store := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	svc := newService(t, store)
	svc.SetCatalog(store.Stacks)
	svc.SetRunbooks(store.StackRunbooks, denyDocs{"doc-denied"})
	for _, q := range []string{
		`INSERT INTO users (id, login, created_at, updated_at) VALUES ('u-alice', 'alice', 1, 1)`,
		`INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES ('project-other', 'Other', 'OTH', 1, 'workspace-default', 1, 1)`,
		`INSERT INTO stacks (id, project_id, name, slug, machine, strategy, crash_tickets, error_rate_enabled, build_repo_owner, build_repo_name, created_at, updated_at)
			VALUES ('s-full', 'project-general', 'api', 'api', 'm1', 'compose', 1, 1, 'acme', 'api', 1, 1),
			       ('s-bare', 'project-general', 'worker', 'worker', 'm1', 'compose', 0, 0, '', '', 1, 1),
			       ('s-other', 'project-other', 'zeta', 'zeta', 'm1', 'compose', 0, 0, '', '', 1, 1)`,
		`INSERT INTO roles (id, workspace_id, name, permissions, created_at, updated_at) VALUES ('r-web', 'workspace-default', 'Web team', '[]', 1, 1)`,
		`INSERT INTO stack_ownership (stack_id, owner_id, owner_role_id, updated_at) VALUES ('s-full', 'u-alice', '', 1), ('s-bare', '', 'r-deleted', 1), ('s-other', '', 'r-web', 1)`,
		`INSERT INTO docs (id, project_id, folder_id, title, body, created_at, updated_at, deleted_at, deleted_by)
			VALUES ('doc-1', 'project-general', 'folder-general-main', 'Restart api', '', 1, 1, NULL, ''),
			       ('doc-trashed', 'project-general', 'folder-general-main', 'Old steps', '', 1, 1, 5, 'u-alice'),
			       ('doc-denied', 'project-general', 'folder-general-main', 'Secret steps', '', 1, 1, NULL, '')`,
		`INSERT INTO stack_runbooks (stack_id, doc_id, created_at) VALUES ('s-full', 'doc-1', 1), ('s-bare', 'doc-trashed', 1), ('s-bare', 'doc-denied', 1)`,
		`INSERT INTO stack_checks (id, stack_id, kind, name, interval_seconds, enabled, created_at, updated_at)
			VALUES ('c-on', 's-full', 'heartbeat', 'cron', 60, 1, 1, 1), ('c-off', 's-bare', 'heartbeat', 'cron', 60, 0, 1, 1)`,
		`INSERT INTO backup_settings (id, instance_id, enabled, updated_at) VALUES (1, 'i-1', 1, 1)`,
		`INSERT INTO status_pages (project_id, site, title, updated_by, updated_at)
			VALUES ('project-general', 'acme', 'Acme', 'u-alice', 1), ('project-other', '', 'Draft', 'u-alice', 1)`,
		`INSERT INTO status_page_stacks (project_id, stack_id, name, position)
			VALUES ('project-general', 's-full', 'API', 0), ('project-general', 's-other', 'Zeta', 1), ('project-other', 's-other', 'Zeta', 0)`,
		`INSERT INTO tickets (id, project_id, title, status, number, created_at, updated_at)
			VALUES ('t-open', 'project-general', 'api crashed', 'open', 1, 1, 1), ('t-done', 'project-general', 'api crashed', 'done', 2, 1, 1)`,
		`INSERT INTO stack_crash_tickets (stack_id, subject, ticket_id) VALUES ('s-full', 'web', 't-open'), ('s-full', 'db', 't-done')`,
		`INSERT INTO error_rate_episodes (id, stack_id, started_at, peak_percent, requests, errors, limit_percent, window_minutes, min_requests)
			VALUES ('e-1', 's-full', 1, 9, 100, 9, 5, 5, 20)`,
		`INSERT INTO service_outages (id, stack_id, service, container, started_at) VALUES ('o-1', 's-bare', 'worker', 'worker-1', 1)`,
		`INSERT INTO deploys (id, stack_id, service, target, image, status, strategy, created_at, updated_at)
			VALUES ('d-old', 's-full', 'api', '', '', 'failed', 'compose', 100, 100), ('d-new', 's-full', 'api', '', '', 'healthy', 'compose', 200, 200)`,
	} {
		_, err := db.Exec(q)
		require.NoError(t, err, q)
	}
	return svc
}

// TestCatalog_ScoresEachStackFromTheRecordsThatHoldIt seeds one stack with every rule's record and others with none or
// only ones that must not count, and reads the catalog: each rule, the health, open tickets and last deploy come from
// those records alone.
func TestCatalog_ScoresEachStackFromTheRecordsThatHoldIt(t *testing.T) {
	svc := newCatalogRig(t)

	entries, err := svc.Catalog(t.Context(), deploy.StackFilter{})
	require.NoError(t, err)
	require.Len(t, entries, 3)
	full, bare, other := entries[0], entries[1], entries[2]

	assert.Equal(t, "api", full.Name)
	assert.Equal(t, deploy.Scorecard{Score: 7, Total: 7, Failing: []deploy.ScorecardRule{}}, full.Scorecard)
	assert.Equal(t, "alice", full.Owner)
	assert.Equal(t, 1, full.Runbooks)
	assert.Equal(t, 1, full.OpenTickets, "the done crash ticket is not open")
	assert.Equal(t, "degraded", full.Health, "an open error-rate episode")
	require.NotNil(t, full.LastDeploy)
	assert.Equal(t, "healthy", full.LastDeploy.Status, "the newest deploy, not the first")
	assert.Equal(t, "acme/api", full.BuildSource.RepoOwner+"/"+full.BuildSource.RepoName)

	assert.Equal(t, 1, bare.Scorecard.Score, "only the instance's backups pass")
	assert.Equal(t, []deploy.ScorecardRule{deploy.RuleOwner, deploy.RuleRunbook, deploy.RuleHealthCheck, deploy.RuleCrashTickets, deploy.RuleErrorRate, deploy.RuleStatusPage}, bare.Scorecard.Failing,
		"an owner role that was deleted, a switched-off check, a trashed runbook and one the caller can't open pass nothing")
	assert.Equal(t, 0, bare.Runbooks, "a trashed runbook and one the caller can't open leave no trace")
	assert.Equal(t, "down", bare.Health, "a service is down")
	assert.Nil(t, bare.LastDeploy)

	assert.Equal(t, "Web team", other.Owner, "a role owns it")
	assert.NotContains(t, other.Scorecard.Failing, deploy.RuleOwner)
	assert.Contains(t, other.Scorecard.Failing, deploy.RuleStatusPage, "another project's page and a page with no address do not count")

	failing, err := svc.Catalog(t.Context(), deploy.StackFilter{ProjectID: "project-general", Failing: deploy.RuleRunbook})
	require.NoError(t, err)
	require.Len(t, failing, 1)
	assert.Equal(t, "s-bare", failing[0].ID)
}

// TestCatalog_AStackMovedToAnotherWorkspaceLeavesItsOwnerRoleBehind: nobody there holds the role, so it owns nothing, and
// its name is the other workspace's to know, in a filter and a search too.
func TestCatalog_AStackMovedToAnotherWorkspaceLeavesItsOwnerRoleBehind(t *testing.T) {
	db := migrated.DB(t)
	svc := newCatalogRigOn(t, db)
	_, err := db.Exec(`INSERT INTO workspaces (id, name, slug, created_at, updated_at) VALUES ('ws-acme', 'Acme', 'acme', 1, 1);
		INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES ('project-acme', 'Shop', 'SHOP', 0, 'ws-acme', 1, 1);
		UPDATE stacks SET project_id = 'project-acme' WHERE id = 's-other'`)
	require.NoError(t, err)

	entries, err := svc.Catalog(t.Context(), deploy.StackFilter{ProjectID: "project-acme"})
	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.Empty(t, entries[0].Owner)
	assert.Contains(t, entries[0].Scorecard.Failing, deploy.RuleOwner)
	for name, want := range map[string]struct {
		f     deploy.StackFilter
		total int
	}{
		"fails the owner rule":     {deploy.StackFilter{ProjectID: "project-acme", Failing: deploy.RuleOwner}, 1},
		"found by the role's name": {deploy.StackFilter{ProjectID: "project-acme", Query: "web team"}, 0},
	} {
		p, err := svc.PageCatalog(t.Context(), want.f, paging.Window{Limit: 50})
		require.NoError(t, err)
		assert.Equal(t, want.total, p.Total, name)
	}
}

// TestCatalog_ShowsTheBackupsRuleOnlyToWhoeverReadsTheInstance: whether backups are on is instance:read's to know.
func TestCatalog_ShowsTheBackupsRuleOnlyToWhoeverReadsTheInstance(t *testing.T) {
	svc := newCatalogRig(t)
	caller := identity.WithActor(t.Context(), identity.Actor{ID: "u-alice", Session: true})

	svc.SetGate(noInstanceRead{})
	entries, err := svc.Catalog(caller, deploy.StackFilter{ProjectID: "project-general"})
	require.NoError(t, err)
	assert.Equal(t, deploy.Scorecard{Score: 6, Total: 6, Failing: []deploy.ScorecardRule{}}, entries[0].Scorecard)
	assert.NotContains(t, entries[1].Scorecard.Failing, deploy.RuleBackups)
	hidden, err := svc.Catalog(caller, deploy.StackFilter{ProjectID: "project-general", Failing: deploy.RuleBackups})
	require.NoError(t, err)
	assert.Empty(t, hidden, "filtering by the hidden rule tells nothing either")

	svc.SetGate(allowGate{})
	entries, err = svc.Catalog(caller, deploy.StackFilter{ProjectID: "project-general"})
	require.NoError(t, err)
	assert.Equal(t, 7, entries[0].Scorecard.Total)
}

// TestCatalog_FiltersInSQLAsTheScorecardsRead: each filter's page holds exactly the stacks whose own row says so, since
// the filter's SQL and the scorecard read the same records by two statements.
func TestCatalog_FiltersInSQLAsTheScorecardsRead(t *testing.T) {
	svc := newCatalogRig(t)
	all, err := svc.Catalog(t.Context(), deploy.StackFilter{})
	require.NoError(t, err)
	page := func(f deploy.StackFilter) []string {
		p, err := svc.PageCatalog(t.Context(), f, paging.Window{Limit: 50})
		require.NoError(t, err)
		require.Len(t, p.Items, p.Total)
		return namesWhere(p.Items, func(deploy.CatalogEntry) bool { return true })
	}

	for _, rule := range deploy.ScorecardRules {
		want := namesWhere(all, func(e deploy.CatalogEntry) bool { return slices.Contains(e.Scorecard.Failing, rule) })
		assert.Equal(t, want, page(deploy.StackFilter{Failing: rule}), rule)
	}
	for _, health := range []string{"ok", "degraded", "down"} {
		want := namesWhere(all, func(e deploy.CatalogEntry) bool { return e.Health == health })
		assert.Equal(t, want, page(deploy.StackFilter{Health: health}), health)
	}
	assert.Equal(t, []string{"api"}, page(deploy.StackFilter{Query: "ALICE"}), "the owner")
	assert.Equal(t, []string{"zeta"}, page(deploy.StackFilter{Query: "web team"}), "an owner role")
	assert.Equal(t, []string{"api"}, page(deploy.StackFilter{Query: "acme/a"}), "the repository")
	assert.Empty(t, page(deploy.StackFilter{Query: "%"}), "a wildcard is only text")

	second, err := svc.PageCatalog(t.Context(), deploy.StackFilter{}, paging.Window{Offset: 1, Limit: 1})
	require.NoError(t, err)
	assert.Equal(t, []string{"worker"}, namesWhere(second.Items, func(deploy.CatalogEntry) bool { return true }))
	assert.Equal(t, 3, second.Total)
	assert.Equal(t, 1, second.Passing, "of every stack the filter keeps, not the page's")

	_, err = svc.PageCatalog(t.Context(), deploy.StackFilter{Health: "sick"}, paging.Window{Limit: 1})
	require.ErrorIs(t, err, apperrs.ErrInvalid)
}

func namesWhere(entries []deploy.CatalogEntry, keep func(deploy.CatalogEntry) bool) []string {
	out := []string{}
	for _, e := range entries {
		if keep(e) {
			out = append(out, e.Name)
		}
	}
	return out
}
