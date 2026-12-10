package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0215_AStackKeepsOneRowAServiceAMinuteAndTakesThemWhenDeleted upgrades a database that holds a stack: it
// starts with no stats, holds one row per service, grain and minute, and loses them with the stack.
func TestMigration0215_AStackKeepsOneRowAServiceAMinuteAndTakesThemWhenDeleted(t *testing.T) {
	db := migrateBefore(t, "0215")
	_, err := db.Exec(`INSERT INTO stacks (id, name, slug, machine, strategy, created_at, updated_at) VALUES ('stack-acme', 'acme', 'acme', 'box', 'compose', 1, 1)`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db))

	insert := `INSERT INTO service_stats (stack_id, grain, minute, service, cpu_millicores, memory_used, memory_limit) VALUES ('stack-acme', ?, 60, 'web', 1, 1, 2)`
	_, err = db.Exec(insert, 60)
	require.NoError(t, err)
	_, err = db.Exec(insert, 900)
	require.NoError(t, err, "the minute and its slot are separate rows")
	_, err = db.Exec(insert, 60)
	assert.Error(t, err, "a service has one row a grain a minute")
	_, err = db.Exec(`DELETE FROM stacks WHERE id = 'stack-acme'`)
	require.NoError(t, err)
	var rows int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM service_stats`).Scan(&rows))
	assert.Zero(t, rows, "a deleted stack takes its stats")
}
