package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/plays"
)

// TestMigration0300_AnExistingPlayWritesMemoriesAsItsKindDoes upgrades a workspace with plays from before the switch: a
// person's own keeps what it could do, a built-in one gets what a new workspace is seeded with, and a save settles it.
func TestMigration0300_AnExistingPlayWritesMemoriesAsItsKindDoes(t *testing.T) {
	db := migrateBefore(t, "0300")
	_, err := db.Exec(`
INSERT INTO plays (id, workspace_id, label, type, description, instructions, enabled, show_when_stage, excluded_project_ids, builtin_key, toolset, created_by, created_at, updated_at) VALUES
    ('own', 'workspace-default', 'Our notes', 'doc', '', 'Save what you learn.', 1, NULL, '[]', '', 'tickets_docs', 'alice', 1, 1);`)
	require.NoError(t, err)
	require.NoError(t, Migrate(db))
	s := New(db, testEncKey)

	list, err := s.Plays.List(t.Context(), "workspace-default")
	require.NoError(t, err)
	writes := map[string]bool{}
	for _, p := range list {
		writes[p.BuiltinKey] = p.WritesMemories
	}
	assert.Equal(t, []bool{true, true, true, false, false},
		[]bool{writes[""], writes["interview"], writes["decisions-check"], writes["triage"], writes["fix-with-ai"]})

	own, err := s.Plays.Get(t.Context(), "own")
	require.NoError(t, err)
	own.WritesMemories = false
	require.NoError(t, s.Plays.Update(t.Context(), own, plays.Revision{}))
	own, err = s.Plays.Get(t.Context(), "own")
	require.NoError(t, err)
	assert.False(t, own.WritesMemories, "a person turned it off")
}
