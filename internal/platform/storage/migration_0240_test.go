package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0240_ACategoryKeepsItsTicketsAndStartsUndated upgrades a database holding a category with a ticket: it
// comes back a plain category, not a cycle, with its name and ticket untouched.
func TestMigration0240_ACategoryKeepsItsTicketsAndStartsUndated(t *testing.T) {
	db := migrateBefore(t, "0240")
	for _, q := range []string{
		`INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES ('p-web', 'Web', 'WEB', 0, 'workspace-default', 1, 1)`,
		`INSERT INTO categories (id, project_id, name, position, created_at, updated_at) VALUES ('c-1', 'p-web', 'Sprint 1', 0, 1, 1)`,
		`INSERT INTO tickets (id, title, status, project_id, category_id, created_at, updated_at) VALUES ('t-1', 'Login loops', 'open', 'p-web', 'c-1', 1, 1)`,
	} {
		_, err := db.Exec(q)
		require.NoError(t, err, q)
	}

	require.NoError(t, Migrate(db))

	store := New(db, []byte("0123456789abcdef0123456789abcdef"))
	c, err := store.Categories.Get(t.Context(), "c-1")
	require.NoError(t, err)
	assert.Equal(t, "Sprint 1", c.Name)
	assert.Empty(t, c.StartsOn+c.EndsOn)
	var n int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM tickets WHERE category_id = 'c-1'`).Scan(&n))
	assert.Equal(t, 1, n)
}
