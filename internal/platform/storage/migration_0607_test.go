package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0607_MarksOnlyTheDraftsThatWait: a version above the published copy was never published, and one below it stays
// readable, since nothing says whether it was.
func TestMigration0607_MarksOnlyTheDraftsThatWait(t *testing.T) {
	t.Parallel()
	db := migrateBefore(t, "0607")
	_, err := db.Exec(`
INSERT INTO memories (id, workspace_id, title, body, version, published_version, created_by, created_at, updated_by, updated_at)
VALUES ('m-1', 'workspace-default', 'Deploys', 'Restart.', 3, 2, 'alice', 1, 'bob', 1), ('m-2', 'workspace-default', 'Tests', 'Run them.', 1, 0, 'bob', 1, 'bob', 1);
INSERT INTO memory_versions (id, memory_id, version, title, body, created_at) VALUES
('v-1', 'm-1', 1, 'Deploys', 'a', 1), ('v-2', 'm-1', 2, 'Deploys', 'b', 1), ('v-3', 'm-1', 3, 'Deploys', 'c', 1), ('w-1', 'm-2', 1, 'Tests', 'd', 1);`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db))

	assert.Equal(t, []string{"v-1 0", "v-2 0", "v-3 1", "w-1 1"}, upgradeColumn(t, db, `SELECT id || ' ' || draft FROM memory_versions WHERE memory_id IN ('m-1', 'm-2') ORDER BY 1`))
}
