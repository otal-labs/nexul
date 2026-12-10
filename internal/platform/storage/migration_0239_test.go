package storage

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/plays"
)

// TestMigration0239_SeedsSplitNarrowedWithNoAutoPlay upgrades a workspace whose own play already holds the label: it
// gets the built-in under the next free label with the code's text, narrowed to Tickets and docs, and starts nothing.
func TestMigration0239_SeedsSplitNarrowedWithNoAutoPlay(t *testing.T) {
	db := migrateBefore(t, "0239")
	_, err := db.Exec(`
INSERT INTO plays (id, workspace_id, label, type, description, instructions, enabled, show_when_stage, excluded_project_ids, builtin_key, created_by, created_at, updated_at) VALUES
    ('play-own', 'workspace-default', 'split with ai', 'ticket', '', 'Mine.', 1, 'backlog', '[]', '', '', 1, 1);`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db), "0239 and every later migration apply on top, as an upgrade would")
	s := New(db, testEncKey)
	ctx := t.Context()

	list, err := s.Plays.List(ctx, "workspace-default")
	require.NoError(t, err)
	i := slices.IndexFunc(list, func(p *plays.Play) bool { return p.BuiltinKey == plays.SplitKey })
	require.GreaterOrEqual(t, i, 0)
	split := list[i]
	// When the Go text changes and this goes red, freeze the expected text here; never edit the migration, existing copies keep it.
	b := plays.Builtins()[slices.IndexFunc(plays.Builtins(), func(b plays.Builtin) bool { return b.Key == plays.SplitKey })]
	assert.Equal(t, []any{"Split with AI (2)", b.Instructions, b.Description, b.ShowWhenStage, mcptool.ToolsetTicketsDocs},
		[]any{split.Label, split.Instructions, split.Description, split.ShowWhenStage, split.Toolset})

	autoPlays, err := s.Plays.ListAutoPlays(ctx, []string{split.ID})
	require.NoError(t, err)
	assert.Empty(t, autoPlays, "it runs only when someone presses it")
}
