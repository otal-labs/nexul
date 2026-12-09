package storage

import (
	"database/sql"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/plays"
)

// TestMigration0192_TestWithAIAsksForEvidenceOnlyWhereUnedited upgrades the default workspace's unedited Test with AI
// beside an edited copy, with an instance template still on the previous default.
func TestMigration0192_TestWithAIAsksForEvidenceOnlyWhereUnedited(t *testing.T) {
	db := migrateBefore(t, "0192")
	var previous string
	require.NoError(t, db.QueryRow(`SELECT instructions FROM plays WHERE workspace_id = 'workspace-default' AND builtin_key = 'test-with-ai'`).Scan(&previous))
	_, err := db.Exec(`
INSERT INTO workspaces (id, name, slug, created_at, updated_at) VALUES ('ws-own', 'Own', 'own', 1, 1);
INSERT INTO plays (id, workspace_id, label, type, description, instructions, enabled, show_when_stage, excluded_project_ids, created_by, created_at, updated_at, builtin_key)
    VALUES ('p-test', 'ws-own', 'Test with AI', 'ticket', '', 'Test it our way.', 1, 'testing', '[]', '', 1, 1, 'test-with-ai');
INSERT INTO instance_templates (kind, key, body, updated_at) VALUES ('play_instructions', 'test-with-ai', ?1, 1);`, previous)
	require.NoError(t, err)

	require.NoError(t, Migrate(db), "0192 applies on top, as an upgrade would")

	var current string
	for _, b := range plays.Builtins() {
		if b.Key == "test-with-ai" {
			current = b.Instructions
		}
	}
	require.NotEqual(t, previous, current, "the default workspace starts on the previous text")
	const gone = "gone"
	for _, tt := range []struct{ name, query, want string }{
		{"an unedited copy gets the new text", `SELECT instructions FROM plays WHERE workspace_id = 'workspace-default' AND builtin_key = 'test-with-ai'`, current},
		{"its history ends at that text, as the seeded default", `SELECT body || '|' || builtin_default FROM play_instruction_versions
            WHERE play_id = (SELECT id FROM plays WHERE workspace_id = 'workspace-default' AND builtin_key = 'test-with-ai') ORDER BY version DESC LIMIT 1`, current + "|1"},
		{"an edited copy keeps its own", `SELECT instructions FROM plays WHERE id = 'p-test'`, "Test it our way."},
		{"an instance template on the previous text follows the code default", `SELECT body FROM instance_templates WHERE kind = 'play_instructions' AND key = 'test-with-ai'`, gone},
	} {
		var got string
		err := db.QueryRow(tt.query).Scan(&got)
		if tt.want == gone {
			assert.ErrorIs(t, err, sql.ErrNoRows, tt.name)
			continue
		}
		require.NoError(t, err, tt.name)
		assert.Equal(t, tt.want, got, tt.name)
	}
}
