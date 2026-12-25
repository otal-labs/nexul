package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0604_AnOldCodeEndsWithAnySignOut: nothing says which device made a code from before, so each sign-out of its
// person still ends it, and nobody else's does.
func TestMigration0604_AnOldCodeEndsWithAnySignOut(t *testing.T) {
	t.Parallel()
	db := migrateBefore(t, "0604")
	_, err := db.Exec(`
INSERT INTO users (id, login, created_at, updated_at) VALUES ('alice', 'alice', 1, 1), ('bob', 'bob', 1, 1);
INSERT INTO sessions (id, user_id, token_hash, client, platform, label, ip, created_at, last_active_at, expires_at) VALUES
    ('laptop', 'alice', 't1', 'browser', '', '', '', 1, 1, 9999999999), ('desk', 'bob', 't2', 'browser', '', '', '', 1, 1, 9999999999);
INSERT INTO connect_codes (code_hash, user_id, created_at, expires_at, sso) VALUES ('of alice', 'alice', 1, 9999999999, 0), ('of bob', 'bob', 1, 9999999999, 1);`)
	require.NoError(t, err)
	require.NoError(t, Migrate(db))

	require.NoError(t, New(db, nil).Sessions.DeleteSession(t.Context(), "laptop", "alice"))
	assert.Equal(t, []string{"of bob 1"}, upgradeColumn(t, db, `SELECT code_hash || ' ' || sso FROM connect_codes`))
}
