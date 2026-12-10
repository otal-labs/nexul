package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0235_PublishesNothingAndFollowsTheStack upgrades a database holding a stack with an outage: no page
// exists after the upgrade, the outage stays, and deleting the stack takes its listing and kept episodes with it and
// moves the page's version.
func TestMigration0235_PublishesNothingAndFollowsTheStack(t *testing.T) {
	db := migrateBefore(t, "0235")
	_, err := db.Exec(`INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES ('p-web', 'Web', 'WEB', 0, 'workspace-default', 1, 1)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO stacks (id, project_id, name, slug, machine, strategy, created_at, updated_at)
VALUES ('s-api', 'p-web', 'api', 'api', 'm-1', 'compose', 1, 1)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO service_outages (id, stack_id, service, container, started_at) VALUES ('o-1', 's-api', 'web', 'c-1', 1)`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db))

	var pages, outages int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM status_pages`).Scan(&pages))
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM service_outages`).Scan(&outages))
	assert.Zero(t, pages, "an upgrade publishes nothing")
	assert.Equal(t, 1, outages)
	_, err = db.Exec(`INSERT INTO status_pages (project_id, site, title, updated_by, updated_at) VALUES ('p-web', 'site-a', 'Acme', 'u-1', 1)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO status_page_stacks (project_id, stack_id, name, position) VALUES ('p-web', 's-api', 'Acme API', 0)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO stack_check_episodes (id, check_id, stack_id, started_at, ended_at) VALUES ('ep-1', 'k-1', 's-api', 1, 2)`)
	require.NoError(t, err)

	_, err = db.Exec(`DELETE FROM stacks WHERE id = 's-api'`)
	require.NoError(t, err)
	var left int
	require.NoError(t, db.QueryRow(`SELECT (SELECT COUNT(*) FROM status_page_stacks) + (SELECT COUNT(*) FROM stack_check_episodes)`).Scan(&left))
	assert.Zero(t, left)
	var version int
	require.NoError(t, db.QueryRow(`SELECT version FROM status_pages`).Scan(&version))
	assert.Equal(t, 2, version, "a stack leaving the page moves its version, so a cached read drops it")
}
