package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0229_DeletingADocKillsItsLinks upgrades a database that holds a doc: the upgrade shares nothing, a
// secret's hash opens one link only, and deleting the doc for good takes its links with it.
func TestMigration0229_DeletingADocKillsItsLinks(t *testing.T) {
	db := migrateBefore(t, "0229")
	_, err := db.Exec(`INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES ('p-web', 'Web', 'WEB', 0, 'workspace-default', 1, 1)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO docs (id, project_id, title, body, version, created_at, updated_at) VALUES ('d-spec', 'p-web', 'Spec', '{}', 1, 1, 1)`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db))

	var links int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM doc_share_links`).Scan(&links))
	assert.Zero(t, links, "an upgrade shares nothing")
	_, err = db.Exec(`INSERT INTO doc_share_links (id, doc_id, token_hash, created_by, created_at, expires_at) VALUES ('l-1', 'd-spec', x'01', 'u-alice', 1, 2)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO doc_share_links (id, doc_id, token_hash, created_by, created_at, expires_at) VALUES ('l-2', 'd-spec', x'01', 'u-alice', 1, 2)`)
	require.Error(t, err, "two links never share a secret's hash")

	_, err = db.Exec(`DELETE FROM docs WHERE id = 'd-spec'`)
	require.NoError(t, err)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM doc_share_links`).Scan(&links))
	assert.Zero(t, links, "a deleted doc's links go with it")
}
