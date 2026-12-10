package storage

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/plays"
)

// TestMigration0211_RewritesOnlyUntouchedCopiesOfInvestigateACrash upgrades a workspace holding the shipped play and
// one whose copy a person edited: the shipped copy gets the new text, the edited one keeps its text, both keep their
// toolset, an instance template of the old text is dropped, each gains the failed-deploy auto play switched
// off, and a queued run names no deploy.
func TestMigration0211_RewritesOnlyUntouchedCopiesOfInvestigateACrash(t *testing.T) {
	// The default before migration 0210 added its lesson step, which a copy can still hold.
	var before0210 string
	require.NoError(t, migrateBefore(t, "0210").QueryRow(`SELECT instructions FROM plays WHERE workspace_id = 'workspace-default' AND builtin_key = 'investigate-crash'`).Scan(&before0210))
	db := migrateBefore(t, "0211")
	var shipped string
	require.NoError(t, db.QueryRow(`SELECT instructions FROM plays WHERE workspace_id = 'workspace-default' AND builtin_key = 'investigate-crash'`).Scan(&shipped))
	require.NotEqual(t, before0210, shipped)
	_, err := db.Exec(`
INSERT INTO workspaces (id, name, slug, created_at, updated_at) VALUES ('ws-edited', 'Edited', 'edited', 1, 1), ('ws-older', 'Older', 'older', 1, 1);
INSERT INTO plays (id, workspace_id, label, type, description, instructions, enabled, show_when_stage, excluded_project_ids, builtin_key, created_by, created_at, updated_at) VALUES
    ('play-older', 'ws-older', 'Investigate a crash', 'stack', '', ?, 1, NULL, '[]', 'investigate-crash', 'u-1', 1, 1);
INSERT INTO plays (id, workspace_id, label, type, description, instructions, enabled, show_when_stage, excluded_project_ids, builtin_key, created_by, created_at, updated_at) VALUES
    ('play-edited', 'ws-edited', 'Investigate a crash', 'stack', 'Ours.', 'Read stack_get and its logs.', 1, NULL, '[]', 'investigate-crash', 'u-1', 1, 1);
INSERT INTO instance_templates (kind, key, body, updated_at) VALUES ('play_instructions', 'investigate-crash', ?, 1);
INSERT INTO play_queue (id, workspace_id, project_id, target_type, target_id, play_id, play_label, auto_play_id, person_id, run_on, moment, via, priority, status, queued_at, not_before) VALUES
    ('q-1', 'ws-edited', 'p-1', 'stack', 'st-1', 'play-edited', 'Mine', '', 'u-1', 'person', 'stack.service_crashed', 'web', 1, 'queued', 1, 1);`, before0210, shipped)
	require.NoError(t, err)

	require.NoError(t, Migrate(db), "0211 and every later migration apply on top, as an upgrade would")
	s := New(db, testEncKey)
	ctx := t.Context()

	b := plays.Builtins()[slices.IndexFunc(plays.Builtins(), func(b plays.Builtin) bool { return b.Key == plays.InvestigateCrashKey })]
	list, err := s.Plays.List(ctx, "workspace-default")
	require.NoError(t, err)
	i := slices.IndexFunc(list, func(p *plays.Play) bool { return p.BuiltinKey == plays.InvestigateCrashKey })
	require.GreaterOrEqual(t, i, 0)
	untouched := list[i]
	assert.Equal(t, []any{b.Instructions, b.Description, mcptool.ToolsetFull}, []any{untouched.Instructions, untouched.Description, untouched.Toolset},
		"the shipped copy gets the new text, and an upgrade never changes a copy's toolset")
	older, err := s.Plays.Get(ctx, "play-older")
	require.NoError(t, err)
	assert.Equal(t, b.Instructions, older.Instructions, "a copy still on the default from before the lesson step is rewritten too")
	assert.Contains(t, older.Instructions, "proposed_from_ticket", "and keeps the lesson step")
	edited, err := s.Plays.Get(ctx, "play-edited")
	require.NoError(t, err)
	assert.Equal(t, []any{"Read stack_get and its logs.", "Ours.", mcptool.ToolsetFull}, []any{edited.Instructions, edited.Description, edited.Toolset},
		"a copy a person edited is never touched")

	for _, id := range []string{untouched.ID, edited.ID} {
		autoPlays, err := s.Plays.ListAutoPlays(ctx, []string{id})
		require.NoError(t, err)
		i := slices.IndexFunc(autoPlays, func(a *plays.AutoPlay) bool { return a.Moment == plays.MomentStackDeployFailed })
		require.GreaterOrEqual(t, i, 0, id)
		a := autoPlays[i]
		assert.Equal(t, []any{false, plays.RunOnPerson, "", 60}, []any{a.Enabled, a.RunOn, a.RunAs, a.OnceWithinMinutes}, id)
		require.NoError(t, a.Validate(plays.TypeStack))
	}

	var templates int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM instance_templates WHERE key = 'investigate-crash'`).Scan(&templates))
	assert.Zero(t, templates, "a template saved with the old text follows the code again")
	it, err := s.PlayQueue.GetQueueItem(ctx, "q-1")
	require.NoError(t, err)
	assert.Empty(t, it.DeployID)
}
