package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

// TestMigration0241_AnExistingStackHasNoOwnershipAndGitHubLoginsReadTheirIndex upgrades a database with a stack on it:
// the stack has no ownership, so it files tickets as before, and mapping CODEOWNERS walks the identity index.
func TestMigration0241_AnExistingStackHasNoOwnershipAndGitHubLoginsReadTheirIndex(t *testing.T) {
	db := migrateBefore(t, "0241")
	_, err := db.Exec(`INSERT INTO stacks (id, name, slug, machine, strategy, created_at, updated_at) VALUES ('s-1', 'web', 'web', 'm1', 'run', 1, 1)`)
	require.NoError(t, err)
	require.NoError(t, Migrate(db), "0241 and every later migration apply on top, as an upgrade would")

	repo := &StackOwnershipRepo{db: db, q: sqlcgen.New(db)}
	got, err := repo.Ownership(t.Context(), "s-1")
	require.NoError(t, err)
	assert.Zero(t, got)

	plan := queryPlan(t, db, `SELECT user_id FROM user_identities WHERE provider = 'github' AND lower(login) IN (SELECT lower(value) FROM json_each(?))`, `["a"]`)
	assert.Contains(t, plan, "idx_user_identities_provider_login_nocase", plan)
}
