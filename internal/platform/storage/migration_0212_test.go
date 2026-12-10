package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0212_ExistingStacksGetNoChecks upgrades a database holding a stack: nothing starts probing it, a
// heartbeat token is unique, and a deleted stack takes its checks with it.
func TestMigration0212_ExistingStacksGetNoChecks(t *testing.T) {
	db := migrateBefore(t, "0212")
	_, err := db.Exec(`INSERT INTO stacks (id, name, slug, machine, strategy, created_at, updated_at) VALUES ('s-acme', 'acme', 'acme', 'm', 'compose', 1, 1)`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db))

	var checks int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM stack_checks`).Scan(&checks))
	assert.Zero(t, checks, "the migration creates no check")
	insert := `INSERT INTO stack_checks (id, stack_id, kind, name, token_hash, interval_seconds, created_at, updated_at) VALUES (?, 's-acme', 'heartbeat', 'Nightly', 'h1', 3600, 1, 1)`
	_, err = db.Exec(insert, "c-1")
	require.NoError(t, err)
	var enabled int
	require.NoError(t, db.QueryRow(`SELECT enabled FROM stack_checks WHERE id = 'c-1'`).Scan(&enabled))
	assert.Zero(t, enabled, "a check starts switched off")
	_, err = db.Exec(insert, "c-2")
	assert.Error(t, err, "two checks never share a token")
	_, err = db.Exec(`DELETE FROM stacks WHERE id = 's-acme'`)
	require.NoError(t, err)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM stack_checks`).Scan(&checks))
	assert.Zero(t, checks, "a deleted stack takes its checks")
}
