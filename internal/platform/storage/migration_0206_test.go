package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0206_AWorkspaceQueuesOneExportAtATime upgrades a database that holds a project: a second queued export
// in its workspace conflicts, a finished one does not, and an unknown state is refused.
func TestMigration0206_AWorkspaceQueuesOneExportAtATime(t *testing.T) {
	db := migrateBefore(t, "0206")
	_, err := db.Exec(`INSERT INTO workspaces (id, name, created_at, updated_at) VALUES ('ws-acme', 'Acme', 0, 0);
INSERT INTO projects (id, name, position, workspace_id, created_at, updated_at) VALUES ('p-acme', 'Acme', 0, 'ws-acme', 0, 0)`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db))

	insert := `INSERT INTO project_exports (id, workspace_id, project_id, state, created_by, created_at, updated_at) VALUES (?, 'ws-acme', 'p-acme', ?, 'u-alice', 0, 0)`
	_, err = db.Exec(insert, "e-1", "queued")
	require.NoError(t, err)
	_, err = db.Exec(insert, "e-2", "queued")
	assert.Error(t, err, "a second queued export in the workspace")
	_, err = db.Exec(insert, "e-3", "completed")
	assert.NoError(t, err)
	_, err = db.Exec(insert, "e-4", "running")
	assert.Error(t, err, "a state the loop never writes")
}
