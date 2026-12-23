package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0574_ForgetsTheRemovalsOfGoneMachinesAlone: one that waits for an offline machine still has its containers to
// remove, whatever a gone machine of nearly that name left.
func TestMigration0574_ForgetsTheRemovalsOfGoneMachinesAlone(t *testing.T) {
	t.Parallel()
	db := migrateBefore(t, "0574")
	_, err := db.Exec(`
INSERT INTO machines (id, name, first_seen, last_seen) VALUES ('m1', 'edge-1', 1, 1), ('m2', 'edge-2', 1, 1);
INSERT INTO pending_stack_teardowns (machine, slug, strategy, created_at) VALUES
    ('edge-1', 'shop', 'compose', 1), ('edge-1', 'api', 'run', 2), ('edge-2', 'shop', 'compose', 3),
    ('edge', 'shop', 'compose', 1), ('Edge-1', 'web', 'run', 2), ('m1', 'shop', 'compose', 3);`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db))

	kept := upgradeColumn(t, db, `SELECT machine || ' ' || slug || ' ' || strategy || ' ' || created_at FROM pending_stack_teardowns ORDER BY 1`)
	assert.Equal(t, []string{"edge-1 api run 2", "edge-1 shop compose 1", "edge-2 shop compose 3"}, kept)
	assert.Equal(t, []string{"edge-1", "edge-2"}, upgradeColumn(t, db, `SELECT name FROM machines ORDER BY 1`))
}
