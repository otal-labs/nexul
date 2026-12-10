package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0226_EveryTypeStartsWithoutAChecklist upgrades a database holding a ticket type: it has no definition
// of done, so its new tickets are born exactly as before the upgrade.
func TestMigration0226_EveryTypeStartsWithoutAChecklist(t *testing.T) {
	db := migrateBefore(t, "0226")
	_, err := db.Exec(`INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES ('p-web', 'Web', 'WEB', 0, 'workspace-default', 1, 1)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO ticket_types (id, project_id, name, position, color, body_template, created_at, updated_at) VALUES ('tt-task', 'p-web', 'task', 0, '', '## Why', 1, 1)`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db))

	tt, err := New(db, []byte("0123456789abcdef0123456789abcdef")).TicketTypes.Get(t.Context(), "tt-task")
	require.NoError(t, err)
	assert.Empty(t, tt.DoneChecklist)
	assert.Equal(t, "## Why", tt.BodyTemplate)
}
