package storage

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/plays"
)

// TestMigration0516_SeedsFixVulnerabilitiesWithNoAutoPlay upgrades a workspace whose own play already holds the label: it gets
// the built-in under the next free label with the code's text, and nothing that starts it; and no instance scans until asked.
func TestMigration0516_SeedsFixVulnerabilitiesWithNoAutoPlay(t *testing.T) {
	db := migrateBefore(t, "0515")
	_, err := db.Exec(`
INSERT INTO plays (id, workspace_id, label, type, description, instructions, enabled, show_when_stage, excluded_project_ids, builtin_key, created_by, created_at, updated_at) VALUES
    ('play-own', 'workspace-default', 'fix VULNERABILITIES', 'stack', '', 'Mine.', 1, NULL, '[]', '', '', 1, 1);`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db), "0515, 0516 and every later migration apply on top, as an upgrade would")
	s := New(db, testEncKey)
	ctx := t.Context()

	list, err := s.Plays.List(ctx, "workspace-default")
	require.NoError(t, err)
	i := slices.IndexFunc(list, func(p *plays.Play) bool { return p.BuiltinKey == plays.FixVulnerabilitiesKey })
	require.GreaterOrEqual(t, i, 0)
	got := list[i]
	// When the Go text changes and this goes red, freeze the expected text here; never edit the migration, existing copies keep it.
	b := plays.Builtins()[slices.IndexFunc(plays.Builtins(), func(b plays.Builtin) bool { return b.Key == plays.FixVulnerabilitiesKey })]
	assert.Equal(t, []any{"Fix vulnerabilities (2)", b.Instructions, b.Description, plays.TypeStack, mcptool.ToolsetFull},
		[]any{got.Label, got.Instructions, got.Description, got.Type, got.Toolset})
	autoPlays, err := s.Plays.ListAutoPlays(ctx, []string{got.ID})
	require.NoError(t, err)
	assert.Empty(t, autoPlays, "it runs only when someone presses it")

	on, err := s.StackScans.ScansEnabled(ctx)
	require.NoError(t, err)
	assert.False(t, on)
}
