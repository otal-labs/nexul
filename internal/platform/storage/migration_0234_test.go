package storage

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/plays"
)

// TestMigration0234_SeedsTestPlanNarrowedWithNoAutoPlay upgrades a workspace whose own play already holds the label: it
// gets the built-in under the next free label with the code's text, narrowed to Tickets and docs, and starts nothing.
func TestMigration0234_SeedsTestPlanNarrowedWithNoAutoPlay(t *testing.T) {
	db := migrateBefore(t, "0234")
	_, err := db.Exec(`
INSERT INTO plays (id, workspace_id, label, type, description, instructions, enabled, show_when_stage, excluded_project_ids, builtin_key, created_by, created_at, updated_at) VALUES
    ('play-own', 'workspace-default', 'plan tests with ai', 'ticket', '', 'Mine.', 1, 'testing', '[]', '', '', 1, 1);`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db), "0234 and every later migration apply on top, as an upgrade would")
	s := New(db, testEncKey)
	ctx := t.Context()

	list, err := s.Plays.List(ctx, "workspace-default")
	require.NoError(t, err)
	i := slices.IndexFunc(list, func(p *plays.Play) bool { return p.BuiltinKey == plays.TestPlanKey })
	require.GreaterOrEqual(t, i, 0)
	plan := list[i]
	// When the Go text changes and this goes red, freeze the expected text here; never edit the migration, existing copies keep it.
	b := plays.Builtins()[slices.IndexFunc(plays.Builtins(), func(b plays.Builtin) bool { return b.Key == plays.TestPlanKey })]
	assert.Equal(t, []any{"Plan tests with AI (2)", b.Instructions, b.Description, b.ShowWhenStage, mcptool.ToolsetTicketsDocs},
		[]any{plan.Label, plan.Instructions, plan.Description, plan.ShowWhenStage, plan.Toolset})

	autoPlays, err := s.Plays.ListAutoPlays(ctx, []string{plan.ID})
	require.NoError(t, err)
	assert.Empty(t, autoPlays, "it runs only when someone presses it")
}
