package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0213_CapsNothing upgrades an instance: no workspace gets a cap or a tripped breaker, and running the
// script again changes nothing.
func TestMigration0213_CapsNothing(t *testing.T) {
	db := migrateBefore(t, "0213")
	migrateUpTo(t, db, "0213")
	script, err := migrationFS.ReadFile("migrations/0213_auto_run_caps.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(script))
	require.NoError(t, err, "a second run is a no-op")

	var caps, breakers int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM auto_run_caps`).Scan(&caps))
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM play_breakers`).Scan(&breakers))
	assert.Equal(t, []int{0, 0}, []int{caps, breakers})
}
