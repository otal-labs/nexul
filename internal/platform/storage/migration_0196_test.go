package storage

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/plays"
)

// TestMigration0196_SeedsFixPRSwitchedOff upgrades a workspace whose own play already holds the label and which has a
// queued run: it gets the built-in under the next free label with the code's instructions and both auto plays off,
// the queued run reads as naming no pull request, and a pull request's ticket links are read through an index.
func TestMigration0196_SeedsFixPRSwitchedOff(t *testing.T) {
	db := migrateBefore(t, "0196")
	_, err := db.Exec(`
INSERT INTO plays (id, workspace_id, label, type, description, instructions, enabled, show_when_stage, excluded_project_ids, builtin_key, created_by, created_at, updated_at) VALUES
    ('play-own', 'workspace-default', 'fix pr with ai', 'ticket', '', 'Mine.', 1, NULL, '[]', '', '', 1, 1);
INSERT INTO play_queue (id, workspace_id, project_id, target_type, target_id, play_id, play_label, auto_play_id, person_id, run_on, moment, via, priority, status, queued_at, not_before) VALUES
    ('q-1', 'workspace-default', 'project-general', 'ticket', 't-1', 'play-own', 'Mine', '', 'u-alice', 'developer', 'ticket.unblocked', 'web', 1, 'queued', 1, 1);`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db), "0196 and every later migration apply on top, as an upgrade would")
	s := New(db, testEncKey)
	ctx := t.Context()

	list, err := s.Plays.List(ctx, "workspace-default")
	require.NoError(t, err)
	i := slices.IndexFunc(list, func(p *plays.Play) bool { return p.BuiltinKey == plays.FixPRKey })
	require.GreaterOrEqual(t, i, 0)
	fix := list[i]
	b := plays.Builtins()[slices.IndexFunc(plays.Builtins(), func(b plays.Builtin) bool { return b.Key == plays.FixPRKey })]
	assert.Equal(t, []any{"Fix PR with AI (2)", b.Instructions, b.Description, b.ShowWhenStage}, []any{fix.Label, fix.Instructions, fix.Description, fix.ShowWhenStage})

	autoPlays, err := s.Plays.ListAutoPlays(ctx, []string{fix.ID})
	require.NoError(t, err)
	require.Len(t, autoPlays, 2)
	for _, a := range autoPlays {
		assert.Equal(t, []any{false, plays.RunOnDeveloper, 60, true}, []any{a.Enabled, a.RunOn, a.OnceWithinMinutes, a.OneAtATime}, a.Moment)
	}
	assert.ElementsMatch(t, []plays.Moment{plays.MomentTicketCIFailed, plays.MomentTicketChangesRequested}, []plays.Moment{autoPlays[0].Moment, autoPlays[1].Moment})

	it, err := s.PlayQueue.GetQueueItem(ctx, "q-1")
	require.NoError(t, err)
	assert.Equal(t, []any{0, "", ""}, []any{it.PullRequest, it.HeadSHA, it.Wake})

	var id, parent, unused int
	var plan string
	require.NoError(t, db.QueryRow(`EXPLAIN QUERY PLAN SELECT ticket_id FROM ticket_pr_links WHERE pr_owner = 'acme' AND pr_repo = 'app' AND pr_number = 7`).
		Scan(&id, &parent, &unused, &plan))
	assert.Contains(t, plan, "USING INDEX idx_ticket_pr_links_pr", "a pull request's tickets are found without scanning every link")
}
