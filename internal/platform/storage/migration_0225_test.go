package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0225_AnOldRowReadsAsNotRecorded upgrades a database holding a person's audit row: it is left as it was,
// so it reads with no via rather than as any one way in.
func TestMigration0225_AnOldRowReadsAsNotRecorded(t *testing.T) {
	db := migrateBefore(t, "0225")
	_, err := db.Exec(`INSERT INTO audit_log (id, actor_type, actor_id, action, created_at) VALUES ('a-old', 'user', 'u-alice', 'mcp ticket_update', 1)`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db))

	rows, err := New(db, []byte("0123456789abcdef0123456789abcdef")).Audit.List(t.Context(), 10)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "u-alice", rows[0].ActorID)
	assert.Empty(t, rows[0].Via)
	var via any
	require.NoError(t, db.QueryRow(`SELECT via FROM audit_log WHERE id = 'a-old'`).Scan(&via))
	assert.Nil(t, via, "the row is not rewritten")
}
