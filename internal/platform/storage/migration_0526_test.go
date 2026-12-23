package storage

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/plays"
)

// TestMigration0526_SeedsTheCallSummaryPlaySwitchedOffAndNarrowed upgrades a workspace whose own play already holds the label:
// it gets the built-in under the next free label with the code's text, switched off and narrowed, and starts nothing.
func TestMigration0526_SeedsTheCallSummaryPlaySwitchedOffAndNarrowed(t *testing.T) {
	db := migrateBefore(t, "0526")
	_, err := db.Exec(`
INSERT INTO plays (id, workspace_id, label, type, description, instructions, enabled, show_when_stage, excluded_project_ids, builtin_key, created_by, created_at, updated_at) VALUES
    ('play-own', 'workspace-default', 'summarise a call', 'doc', '', 'Mine.', 1, NULL, '[]', '', '', 1, 1);`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db), "0526 and every later migration apply on top, as an upgrade would")
	s := New(db, testEncKey)

	list, err := s.Plays.List(t.Context(), "workspace-default")
	require.NoError(t, err)
	i := slices.IndexFunc(list, func(p *plays.Play) bool { return p.BuiltinKey == plays.SummariseCallKey })
	require.GreaterOrEqual(t, i, 0)
	notes := list[i]
	// When the Go text changes and this goes red, freeze the expected text here; never edit the migration, existing copies keep it.
	b := plays.Builtins()[slices.IndexFunc(plays.Builtins(), func(b plays.Builtin) bool { return b.Key == plays.SummariseCallKey })]
	assert.Equal(t, []any{"Summarise a call (2)", b.Instructions, b.Description, plays.TypeDoc, mcptool.ToolsetReadOnly, false},
		[]any{notes.Label, notes.Instructions, notes.Description, notes.Type, notes.Toolset, notes.Enabled})

	autoPlays, err := s.Plays.ListAutoPlays(t.Context(), []string{notes.ID})
	require.NoError(t, err)
	assert.Empty(t, autoPlays, "it runs only when someone presses it")
}
