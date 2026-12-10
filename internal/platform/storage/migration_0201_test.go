package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0201_EveryExistingPlayRunAndTokenKeepsTheFullToolset upgrades a database with a play, a run and a
// token from before toolsets: none of them loses a tool.
func TestMigration0201_EveryExistingPlayRunAndTokenKeepsTheFullToolset(t *testing.T) {
	db := migrateBefore(t, "0201")
	_, err := db.Exec(`
INSERT INTO users (id, login, created_at, updated_at) VALUES ('u-alice', 'alice', 1, 1);
INSERT INTO personal_access_tokens (id, user_id, name, token_hash, prefix, created_at) VALUES ('pat-1', 'u-alice', 'Laptop', 'h1', 'abc123', 1);
INSERT INTO play_trails (id, workspace_id, play_id, play_label, target_type, target_id, project_id, conversation_id, starter_id, via, harness_session_id, state, started_at, activity, computer_id)
    VALUES ('tr-1', 'workspace-default', 'p1', 'Implement with AI', 'ticket', 'tk1', '', 'conv-1', 'u-alice', 'button', 'th1', 'done', 1, '[]', '');`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db), "0201 applies on top, as an upgrade would")

	for _, query := range []string{
		`SELECT DISTINCT toolset FROM plays`,
		`SELECT toolset FROM play_trails WHERE id = 'tr-1'`,
		`SELECT toolset FROM personal_access_tokens WHERE id = 'pat-1'`,
	} {
		var got string
		require.NoError(t, db.QueryRow(query).Scan(&got), query)
		assert.Equal(t, "full", got, query)
	}
}
