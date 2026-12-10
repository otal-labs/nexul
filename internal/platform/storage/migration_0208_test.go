package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0208_ExistingTokensAskBeforeNothing upgrades a database holding a token: it keeps working and asks before
// no tool, so nothing an agent did before starts waiting on an approval.
func TestMigration0208_ExistingTokensAskBeforeNothing(t *testing.T) {
	db := migrateBefore(t, "0208")
	_, err := db.Exec(`
INSERT INTO users (id, login, created_at, updated_at) VALUES ('u-alice', 'alice', 1, 1);
INSERT INTO personal_access_tokens (id, user_id, name, token_hash, prefix, created_at) VALUES ('pat-1', 'u-alice', 'CI agent', 'hash-1', 'abc123', 1);`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db), "0208 applies on top, as an upgrade would")

	pat, err := New(db, []byte("0123456789abcdef0123456789abcdef")).PATs.GetByHash(t.Context(), "hash-1")
	require.NoError(t, err)
	assert.Empty(t, pat.AskTools)
	assert.NotNil(t, pat.AskTools, "an empty list, so the API answers [] and the gate reads no tools")
}
