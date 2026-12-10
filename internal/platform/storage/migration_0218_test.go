package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0218_EveryDocStaysLive upgrades a database holding a doc: it is not in the trash, so every read still
// finds it.
func TestMigration0218_EveryDocStaysLive(t *testing.T) {
	db := migrateBefore(t, "0218")
	_, err := db.Exec(`INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES ('p-web', 'Web', 'WEB', 0, 'workspace-default', 1, 1)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO docs (id, project_id, title, body, version, created_at, updated_at) VALUES ('doc-plan', 'p-web', 'Plan', '{}', 1, 1, 1)`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db))

	d, err := New(db, []byte("0123456789abcdef0123456789abcdef")).Docs.GetByID(t.Context(), "doc-plan")
	require.NoError(t, err)
	assert.Nil(t, d.DeletedAt)
	assert.Empty(t, d.DeletedBy)
}
