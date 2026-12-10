package storage

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/plays"
)

// TestMigration0220_SeedsTriageNarrowedAndSwitchedOff upgrades a workspace whose own play already holds the label: it
// gets the built-in under the next free label with the code's text, narrowed to Tickets and docs, and its auto play on
// a filed ticket off with nobody picked to run it as.
func TestMigration0220_SeedsTriageNarrowedAndSwitchedOff(t *testing.T) {
	db := migrateBefore(t, "0220")
	_, err := db.Exec(`
INSERT INTO plays (id, workspace_id, label, type, description, instructions, enabled, show_when_stage, excluded_project_ids, builtin_key, created_by, created_at, updated_at) VALUES
    ('play-own', 'workspace-default', 'triage with ai', 'ticket', '', 'Mine.', 1, 'backlog', '[]', '', '', 1, 1);`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db), "0220 and every later migration apply on top, as an upgrade would")
	s := New(db, testEncKey)
	ctx := t.Context()

	list, err := s.Plays.List(ctx, "workspace-default")
	require.NoError(t, err)
	i := slices.IndexFunc(list, func(p *plays.Play) bool { return p.BuiltinKey == plays.TriageKey })
	require.GreaterOrEqual(t, i, 0)
	triage := list[i]
	b := plays.Builtins()[slices.IndexFunc(plays.Builtins(), func(b plays.Builtin) bool { return b.Key == plays.TriageKey })]
	assert.Equal(t, []any{"Triage with AI (2)", b.Instructions, b.Description, b.ShowWhenStage, mcptool.ToolsetTicketsDocs},
		[]any{triage.Label, triage.Instructions, triage.Description, triage.ShowWhenStage, triage.Toolset})

	autoPlays, err := s.Plays.ListAutoPlays(ctx, []string{triage.ID})
	require.NoError(t, err)
	require.Len(t, autoPlays, 1)
	a := autoPlays[0]
	assert.Equal(t, []any{false, plays.MomentTicketCreated, plays.RunOnPerson, ""}, []any{a.Enabled, a.Moment, a.RunOn, a.RunAs})
}
