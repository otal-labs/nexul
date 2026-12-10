package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0223_DeletingAFolderUnpublishesIt upgrades a database that holds a folder: nothing is published by the
// upgrade, a site id belongs to one folder only, and deleting the folder takes its site down with it.
func TestMigration0223_DeletingAFolderUnpublishesIt(t *testing.T) {
	db := migrateBefore(t, "0223")
	_, err := db.Exec(`INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES ('p-web', 'Web', 'WEB', 0, 'workspace-default', 1, 1)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO doc_folders (id, project_id, parent_id, name, is_default, created_at, updated_at)
VALUES ('f-guides', 'p-web', '', 'Guides', 0, 1, 1), ('f-notes', 'p-web', '', 'Notes', 0, 1, 1)`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db))

	var published int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM doc_publications`).Scan(&published))
	assert.Zero(t, published, "an upgrade publishes nothing")
	_, err = db.Exec(`INSERT INTO doc_publications (folder_id, site, published_by, published_at) VALUES ('f-guides', 'site-a', 'u-alice', 1)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO doc_publications (folder_id, site, published_by, published_at) VALUES ('f-notes', 'site-a', 'u-alice', 1)`)
	require.Error(t, err, "two folders never share a site id")

	_, err = db.Exec(`DELETE FROM doc_folders WHERE id = 'f-guides'`)
	require.NoError(t, err)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM doc_publications`).Scan(&published))
	assert.Zero(t, published, "a deleted folder's site goes with it")
}
