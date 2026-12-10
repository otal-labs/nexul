package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0209_AGroupResolvedBeforeTheUpgradeCountsAsResolvedAtIt upgrades a database holding a resolved and an
// open group: the resolved one is stamped at the upgrade, so a deploy made before it can't regress it, and neither
// names a deploy it never recorded.
func TestMigration0209_AGroupResolvedBeforeTheUpgradeCountsAsResolvedAtIt(t *testing.T) {
	db := migrateBefore(t, "0209")
	_, err := db.Exec(`INSERT INTO stacks (id, name, slug, machine, strategy, created_at, updated_at) VALUES ('s-1', 'web', 'web', 'm1', 'run', 1, 1)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO error_groups (id, stack_id, fingerprint, title, status, first_seen, last_seen, noted_at)
		VALUES ('g-fixed', 's-1', 'a', 'A', 'resolved', 1, 1, 1), ('g-open', 's-1', 'b', 'B', 'open', 1, 1, 1)`)
	require.NoError(t, err)
	before := time.Now().Add(-time.Second)

	require.NoError(t, Migrate(db), "0209 and every later migration apply on top, as an upgrade would")

	repo := New(db, []byte("0123456789abcdef0123456789abcdef")).ErrorGroups
	fixed, err := repo.Group(t.Context(), "g-fixed")
	require.NoError(t, err)
	assert.False(t, fixed.ResolvedAt.Before(before), "resolved at the upgrade, not at the epoch every deploy is after")
	assert.Nil(t, fixed.FirstDeploy)
	assert.Nil(t, fixed.RegressedIn)
	open, err := repo.Group(t.Context(), "g-open")
	require.NoError(t, err)
	assert.Equal(t, int64(0), open.ResolvedAt.Unix())
}

// TestMigration0209_TheLiveDeployLookupReadsOneStacksHealthyDeploysInOrder guards the lookup the public ingest path runs:
// without its index it walked every healthy deploy on the instance and sorted them in a temporary b-tree.
func TestMigration0209_TheLiveDeployLookupReadsOneStacksHealthyDeploysInOrder(t *testing.T) {
	db := migrateBefore(t, "0209")
	require.NoError(t, Migrate(db))

	live := queryPlan(t, db, `SELECT * FROM deploys WHERE stack_id = 's-1' AND status = 'healthy' AND updated_at <= 5 ORDER BY updated_at DESC, id DESC LIMIT 1`)
	assert.Contains(t, live, "idx_deploys_stack_healthy")
	assert.NotContains(t, live, "TEMP B-TREE")
	last := queryPlan(t, db, `SELECT * FROM deploys WHERE stack_id = 's-1' AND +status = 'healthy' ORDER BY created_at DESC LIMIT 1`)
	assert.Contains(t, last, "idx_deploys_stack_created", "the rollback's lookup keeps its own index")
	assert.NotContains(t, last, "TEMP B-TREE")
}
