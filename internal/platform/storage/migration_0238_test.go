package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0238_ARunGoingThroughTheUpgradeTakesNoTeammatesSteer upgrades a database holding a running run: only its
// starter may steer it afterwards, as before.
func TestMigration0238_ARunGoingThroughTheUpgradeTakesNoTeammatesSteer(t *testing.T) {
	db := migrateBefore(t, "0238")
	_, err := db.Exec(`
INSERT INTO users (id, login, created_at, updated_at) VALUES ('u-alice', 'alice', 1, 1);
INSERT INTO play_trails (id, workspace_id, play_id, play_label, target_type, target_id, project_id, conversation_id, starter_id, via, harness_session_id, state, started_at, activity, computer_id)
    VALUES ('tr-1', 'workspace-default', 'p1', 'Fix with AI', 'ticket', 'tk1', '', 'conv-1', 'u-alice', 'web', 'th1', 'running', 1, '[]', 'c-1');`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db), "0238 applies on top, as an upgrade would")

	trail, err := New(db, []byte("0123456789abcdef0123456789abcdef")).PlayTrails.GetTrail(t.Context(), "tr-1")
	require.NoError(t, err)
	assert.False(t, trail.TeammatesSteer)
}
