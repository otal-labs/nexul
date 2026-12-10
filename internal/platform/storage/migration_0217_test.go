package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

// TestMigration0217_NobodyGetsTheDigestUntilTheyTurnItOn upgrades a database with people in it: none of them is
// subscribed, and a subscription goes with its person.
func TestMigration0217_NobodyGetsTheDigestUntilTheyTurnItOn(t *testing.T) {
	db := migrateBefore(t, "0217")
	_, err := db.Exec(`INSERT INTO users (id, login, name, avatar_url, created_at, updated_at) VALUES ('alice', 'alice', 'Alice', '', 1, 1)`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db), "0217 applies on top, as an upgrade would")

	q := sqlcgen.New(db)
	readers, err := q.ListShippedDigestReaders(t.Context())
	require.NoError(t, err)
	assert.Empty(t, readers)
	require.NoError(t, q.AddShippedDigest(t.Context(), "alice"))
	_, err = db.Exec(`DELETE FROM users WHERE id = 'alice'`)
	require.NoError(t, err)
	var left int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM shipped_digests`).Scan(&left))
	assert.Zero(t, left)
}
