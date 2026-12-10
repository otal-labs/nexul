package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

// TestMigration0232_NobodyHasAFeedUntilTheyMakeOne upgrades a database with people in it: none of them has a feed,
// and a feed goes with its person.
func TestMigration0232_NobodyHasAFeedUntilTheyMakeOne(t *testing.T) {
	db := migrateBefore(t, "0232")
	_, err := db.Exec(`INSERT INTO users (id, login, name, avatar_url, created_at, updated_at) VALUES ('alice', 'alice', 'Alice', '', 1, 1)`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db), "0232 applies on top, as an upgrade would")

	q := sqlcgen.New(db)
	_, err = q.CalendarFeedGet(t.Context(), "alice")
	require.Error(t, err, "nobody has a feed after the upgrade")
	require.NoError(t, q.CalendarFeedUpsert(t.Context(), sqlcgen.CalendarFeedUpsertParams{UserID: "alice", SecretHash: "h1", CreatedAt: 2}))
	_, err = db.Exec(`DELETE FROM users WHERE id = 'alice'`)
	require.NoError(t, err)
	var left int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM calendar_feeds`).Scan(&left))
	assert.Zero(t, left)
}
