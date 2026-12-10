package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0203_ARunbookLinkGoesWithItsDocOrStack upgrades a database that holds a stack and two docs: the stack
// keeps its row, and a link to a doc is dropped when that doc, or the stack, is deleted.
func TestMigration0203_ARunbookLinkGoesWithItsDocOrStack(t *testing.T) {
	db := migrateBefore(t, "0203")
	_, err := db.Exec(`INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES ('p-web', 'Web', 'WEB', 0, 'workspace-default', 1, 1)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO stacks (id, project_id, name, slug, machine, strategy, created_at, updated_at)
VALUES ('st-acme', 'p-web', 'acme-web', 'acme-web', 'box', 'compose', 1, 1)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO docs (id, project_id, title, body, version, created_at, updated_at)
VALUES ('doc-restart', 'p-web', 'Restart order', '{}', 1, 1, 1), ('doc-oncall', 'p-web', 'On call', '{}', 1, 1, 1)`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db))

	_, err = db.Exec(`INSERT INTO stack_runbooks (stack_id, doc_id, created_at) VALUES ('st-acme', 'doc-restart', 1), ('st-acme', 'doc-oncall', 2)`)
	require.NoError(t, err)
	_, err = db.Exec(`DELETE FROM docs WHERE id = 'doc-restart'`)
	require.NoError(t, err)
	var linked []string
	rows, err := db.Query(`SELECT doc_id FROM stack_runbooks WHERE stack_id = 'st-acme'`)
	require.NoError(t, err)
	for rows.Next() {
		var id string
		require.NoError(t, rows.Scan(&id))
		linked = append(linked, id)
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []string{"doc-oncall"}, linked, "a deleted doc is no runbook")

	_, err = db.Exec(`DELETE FROM stacks WHERE id = 'st-acme'`)
	require.NoError(t, err)
	var left int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM stack_runbooks`).Scan(&left))
	assert.Zero(t, left, "a deleted stack takes its links with it")
}
