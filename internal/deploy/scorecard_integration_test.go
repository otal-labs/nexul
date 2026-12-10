package deploy_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

func TestCatalog_RefusesARuleItDoesNotKnow(t *testing.T) {
	svc := newService(t, openStore(t))
	_, err := svc.Catalog(t.Context(), "", "", "owner")
	require.ErrorIs(t, err, apperrs.ErrFatal, "unwired, the catalog says so instead of scoring every stack zero")

	store := openStore(t)
	svc = newService(t, store)
	svc.SetCatalog(store.Stacks)
	_, err = svc.Catalog(t.Context(), "", "", "has_tests")
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.Contains(t, err.Error(), "failing is one of")
}

// TestCatalog_ScoresEachStackFromTheRecordsThatHoldIt seeds one stack with every rule's record and one with none, and
// reads the catalog: each rule, the health, open tickets and last deploy come from those records alone.
func TestCatalog_ScoresEachStackFromTheRecordsThatHoldIt(t *testing.T) {
	db := migrated.DB(t)
	store := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	svc := newService(t, store)
	svc.SetCatalog(store.Stacks)
	for _, q := range []string{
		`INSERT INTO users (id, login, created_at, updated_at) VALUES ('u-alice', 'alice', 1, 1)`,
		`INSERT INTO stacks (id, project_id, name, slug, machine, strategy, crash_tickets, error_rate_enabled, build_repo_owner, build_repo_name, created_at, updated_at)
			VALUES ('s-full', 'project-general', 'api', 'api', 'm1', 'compose', 1, 1, 'acme', 'api', 1, 1),
			       ('s-bare', 'project-general', 'worker', 'worker', 'm1', 'compose', 0, 0, '', '', 1, 1)`,
		`INSERT INTO stack_ownership (stack_id, owner_id, updated_at) VALUES ('s-full', 'u-alice', 1), ('s-bare', '', 1)`,
		`INSERT INTO docs (id, project_id, title, body, created_at, updated_at) VALUES ('doc-1', 'project-general', 'Restart api', '', 1, 1)`,
		`INSERT INTO stack_runbooks (stack_id, doc_id, created_at) VALUES ('s-full', 'doc-1', 1)`,
		`INSERT INTO stack_checks (id, stack_id, kind, name, interval_seconds, enabled, created_at, updated_at)
			VALUES ('c-on', 's-full', 'heartbeat', 'cron', 60, 1, 1, 1), ('c-off', 's-bare', 'heartbeat', 'cron', 60, 0, 1, 1)`,
		`INSERT INTO backup_settings (id, instance_id, enabled, updated_at) VALUES (1, 'i-1', 1, 1)`,
		`INSERT INTO status_pages (project_id, site, title, updated_by, updated_at) VALUES ('project-general', 'acme', 'Acme', 'u-alice', 1)`,
		`INSERT INTO status_page_stacks (project_id, stack_id, name, position) VALUES ('project-general', 's-full', 'API', 0)`,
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

	entries, err := svc.Catalog(t.Context(), "project-general", "", "")
	require.NoError(t, err)
	require.Len(t, entries, 2)
	full, bare := entries[0], entries[1]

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
		"an empty owner and a switched-off check pass nothing")
	assert.Equal(t, "down", bare.Health, "a service is down")
	assert.Nil(t, bare.LastDeploy)

	failing, err := svc.Catalog(t.Context(), "project-general", "", deploy.RuleRunbook)
	require.NoError(t, err)
	require.Len(t, failing, 1)
	assert.Equal(t, "s-bare", failing[0].ID)
}
