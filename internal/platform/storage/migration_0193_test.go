package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/tickets"
)

// TestMigration0193_EveryWorkspaceGetsTheReviewPlayWithItsAutoPlayOff upgrades the default workspace beside one whose
// own play already holds the label in another case, and checks the ledger keeps one review per head.
func TestMigration0193_EveryWorkspaceGetsTheReviewPlayWithItsAutoPlayOff(t *testing.T) {
	db := migrateBefore(t, "0193")
	_, err := db.Exec(`
INSERT INTO workspaces (id, name, slug, created_at, updated_at) VALUES ('ws-acme', 'Acme', 'acme', 1, 1);
INSERT INTO plays (id, workspace_id, label, type, description, instructions, enabled, show_when_stage, excluded_project_ids, builtin_key, created_by, created_at, updated_at) VALUES
    ('play-mine', 'ws-acme', 'review WITH ai', 'ticket', '', 'Mine.', 1, 'review', '[]', '', 'u-1', 1, 1);
`)
	require.NoError(t, err)

	script, err := migrationFS.ReadFile("migrations/0193_review_play.sql")
	require.NoError(t, err)
	require.NoError(t, applyMigration(db, "0193_review_play", string(script)))
	require.NoError(t, Migrate(db), "every later migration applies on top, as an upgrade would")
	s := New(db, []byte("0123456789abcdef0123456789abcdef"))
	ctx := t.Context()

	var code plays.Builtin
	for _, b := range plays.Builtins() {
		if b.Key == plays.ReviewKey {
			code = b
		}
	}
	review := plays.StageReview
	for ws, label := range map[string]string{"workspace-default": "Review with AI", "ws-acme": "Review with AI (2)"} {
		list, err := s.Plays.List(ctx, ws)
		require.NoError(t, err)
		var p *plays.Play
		for _, candidate := range list {
			if candidate.BuiltinKey == plays.ReviewKey {
				p = candidate
			}
		}
		require.NotNil(t, p, ws)
		assert.Equal(t, []any{label, plays.TypeTicket, &review, true, code.Description, code.Instructions, plays.RepositoryApp},
			[]any{p.Label, p.Type, p.ShowWhenStage, p.Enabled, p.Description, p.Instructions, p.Repository}, ws)
		assert.Equal(t, 1, count(t, db, `SELECT COUNT(*) FROM play_instruction_versions WHERE play_id = ? AND version = 1 AND builtin_default = 1 AND body = ?`, p.ID, code.Instructions), ws)

		autoPlays, err := s.Plays.ListAutoPlays(ctx, []string{p.ID})
		require.NoError(t, err)
		require.Len(t, autoPlays, 1, ws)
		a := autoPlays[0]
		assert.Equal(t, []any{false, plays.MomentTicketEnteredStage, &review, plays.RunOnCauser, plays.LevelNormal},
			[]any{a.Enabled, a.Moment, a.MomentStage, a.RunOn, a.Priority.Otherwise}, ws)
		assert.Equal(t, []plays.Group{{Match: plays.MatchAll, Rules: []plays.Rule{{Field: plays.FieldLinkedPR, Op: plays.OpSet}}}}, a.Conditions.Groups)
		require.NoError(t, a.Validate(plays.TypeTicket))
	}

	_, err = db.Exec(`INSERT INTO tickets (id, title, body, status, created_at, updated_at) VALUES ('t-1', 'Checkout', '', 'open', 1, 1)`)
	require.NoError(t, err)
	rv := tickets.PRReview{TicketID: "t-1", Owner: "acme", Repo: "shop", Number: 12, HeadSHA: "abc1234", CommentURL: "https://example.com/c/1", ReviewerID: "u-1"}
	require.NoError(t, s.Tickets.Reserve(ctx, rv))
	require.ErrorIs(t, s.Tickets.Reserve(ctx, rv), apperrs.ErrConflict, "one review per head")
	require.NoError(t, s.Tickets.Release(ctx, rv))
	require.NoError(t, s.Tickets.Reserve(ctx, rv), "a released head can be reserved again")
	require.NoError(t, s.Tickets.Complete(ctx, rv))
	require.NoError(t, s.Tickets.Release(ctx, rv))
	require.ErrorIs(t, s.Tickets.Reserve(ctx, rv), apperrs.ErrConflict, "a posted review is never released")
	_, err = db.Exec(`DELETE FROM tickets WHERE id = 't-1'`)
	require.NoError(t, err)
	assert.Zero(t, count(t, db, `SELECT COUNT(*) FROM ticket_pr_reviews`), "a deleted ticket takes its reviews with it")
}
