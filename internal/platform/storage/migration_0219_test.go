package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0219_ExistingTokensAreHeldToNoProject upgrades a database holding a token: it keeps reaching every
// project its person can, so no agent loses access in the upgrade.
func TestMigration0219_ExistingTokensAreHeldToNoProject(t *testing.T) {
	db := migrateBefore(t, "0219")
	_, err := db.Exec(`
INSERT INTO users (id, login, created_at, updated_at) VALUES ('u-alice', 'alice', 1, 1);
INSERT INTO personal_access_tokens (id, user_id, name, token_hash, prefix, created_at) VALUES ('pat-1', 'u-alice', 'CI agent', 'hash-1', 'abc123', 1);`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db), "0219 applies on top, as an upgrade would")

	pat, err := New(db, []byte("0123456789abcdef0123456789abcdef")).PATs.GetByHash(t.Context(), "hash-1")
	require.NoError(t, err)
	assert.Empty(t, pat.ProjectIDs)
	assert.NotNil(t, pat.ProjectIDs, "an empty list, so the API answers [] and the token is held to nothing")
}
