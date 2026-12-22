package plays_test

import (
	"context"
	"database/sql"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/plays"
)

// goalRig is a goal with pieces on real SQLite; developer is a piece's, "" for none.
type goalRig struct {
	*rig
	db  *sql.DB
	fix *plays.Play
}

func newGoalRig(t *testing.T, pieces map[string]string) *goalRig {
	t.Helper()
	db := migrated.DB(t)
	g := &goalRig{rig: newRig(t, storage.New(db, []byte("0123456789abcdef0123456789abcdef"))), db: db}
	g.SetGoals(g.store.Goals)
	g.runsAtOnce(10)
	g.fix = g.play(t, "Fix it")
	for _, u := range []string{dev, tester} {
		g.exec(t, `INSERT INTO users (id, login, name, avatar_url, created_at, updated_at) VALUES (?, ?, ?, '', 1, 1)`, u, u, u)
	}
	g.piece(t, "goal", "", "")
	for id, developer := range pieces {
		g.piece(t, id, developer, "goal")
	}
	return g
}

func (g *goalRig) exec(t *testing.T, q string, args ...any) {
	t.Helper()
	_, err := g.db.ExecContext(t.Context(), q, args...)
	require.NoError(t, err)
}

func (g *goalRig) piece(t *testing.T, id, developer, parent string) {
	t.Helper()
	g.exec(t, `INSERT INTO tickets (id, title, body, status, developer, project_id, created_at, updated_at) VALUES (?, ?, '', 'open', ?, ?, 1, 1)`, id, id, developer, project)
	if parent != "" {
		g.exec(t, `INSERT INTO ticket_links (ticket_id, kind, target_id, created_at) VALUES (?, 'parent', ?, 1)`, id, parent)
	}
	g.ticket(id, func(f *plays.Facts) { f.Developer = developer })
}

func (g *goalRig) blockedBy(t *testing.T, id, blocker string) {
	t.Helper()
	g.exec(t, `INSERT INTO ticket_links (ticket_id, kind, target_id, created_at) VALUES (?, 'blocked_by', ?, 1)`, id, blocker)
}

func (g *goalRig) done(t *testing.T, id string) {
	t.Helper()
	g.endRuns(t, id)
	g.exec(t, `UPDATE tickets SET status = 'done' WHERE id = ?`, id)
}

func person(ctx context.Context, userID string) identity.OwnDevice {
	return identitytest.OwnDevice(identity.WithActor(ctx, identity.Actor{ID: userID, Session: true}))
}

func (g *goalRig) approve(t *testing.T, by string, limit int, mine bool) *plays.GoalRuns {
	t.Helper()
	out, err := g.Runner.ApproveGoal(person(t.Context(), by), "goal", plays.GoalApprovalInput{PlayID: g.fix.ID, MaxParallel: limit, Mine: mine})
	require.NoError(t, err)
	return out
}

// runsOf is who runs each piece now, by piece.
func (g *goalRig) runsOf(t *testing.T, ids ...string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, id := range ids {
		for _, tr := range g.activeOn(t, id) {
			out[id] = tr.StarterID
		}
	}
	return out
}

// TestGoalRuns_NothingStartsForSomeoneWhoHasNotAgreed: an approval, the approver's own yes included, starts no run on
// another developer's piece; that developer's yes starts one, as them.
func TestGoalRuns_NothingStartsForSomeoneWhoHasNotAgreed(t *testing.T) {
	g := newGoalRig(t, map[string]string{"mine": dev, "theirs": tester, "nobodys": ""})

	g.approve(t, dev, 5, false)
	g.dispatch(t)
	assert.Empty(t, g.runsOf(t, "mine", "theirs", "nobodys"), "approving is not agreeing, not even to one's own")

	g.approve(t, dev, 5, true)
	g.dispatch(t)
	assert.Equal(t, map[string]string{"mine": dev, "nobodys": dev}, g.runsOf(t, "mine", "theirs", "nobodys"))
	assert.True(t, g.LastChoice().OwnOnly, "never a computer someone shared with them")

	_, err := g.Runner.AgreeToPiece(person(t.Context(), dev), "goal", "theirs")
	require.ErrorIs(t, err, apperrs.ErrForbidden, "only its developer agrees")
	_, err = g.Runner.AgreeToPiece(person(t.Context(), tester), "goal", "theirs")
	require.NoError(t, err)
	g.dispatch(t)
	assert.Equal(t, tester, g.runsOf(t, "theirs")["theirs"])
}

// TestGoalRuns_UnblockingStartsOnlyTheNextAgreedPiece: a finished blocker frees the piece its person agreed to and no
// other, and a run that ends starts nothing twice.
func TestGoalRuns_UnblockingStartsOnlyTheNextAgreedPiece(t *testing.T) {
	g := newGoalRig(t, map[string]string{"first": dev, "next": dev, "last": dev, "theirs": tester})
	g.blockedBy(t, "next", "first")
	g.blockedBy(t, "theirs", "first")
	g.blockedBy(t, "last", "next")
	g.approve(t, dev, 5, true)
	g.dispatch(t)
	all := []string{"first", "next", "last", "theirs"}
	assert.Equal(t, map[string]string{"first": dev}, g.runsOf(t, all...))

	g.endRuns(t, "first")
	g.dispatch(t)
	assert.Empty(t, g.runsOf(t, all...), "its run ended but the piece is not done, so nothing it blocks starts and it does not start again")

	g.done(t, "first")
	g.dispatch(t)
	assert.Equal(t, map[string]string{"next": dev}, g.runsOf(t, all...))
}

// TestGoalRuns_TheLimitHoldsWhenManyComeFreeAtOnce: every piece freed together, over two people, still leaves no more
// than the limit going, and the next starts as one ends.
func TestGoalRuns_TheLimitHoldsWhenManyComeFreeAtOnce(t *testing.T) {
	pieces := map[string]string{"first": dev}
	var rest []string
	for i := range 6 {
		id := fmt.Sprintf("p-%d", i)
		pieces[id] = []string{dev, tester}[i%2]
		rest = append(rest, id)
	}
	g := newGoalRig(t, pieces)
	for _, id := range rest {
		g.blockedBy(t, id, "first")
	}
	g.approve(t, dev, 2, true)
	for i, id := range rest {
		if i%2 == 1 {
			_, err := g.Runner.AgreeToPiece(person(t.Context(), tester), "goal", id)
			require.NoError(t, err)
		}
	}
	g.done(t, "first")
	g.dispatch(t)
	going := g.runsOf(t, rest...)
	assert.Len(t, going, 2)
	for id := range going {
		g.done(t, id)
		break
	}
	g.dispatch(t)
	assert.Len(t, g.runsOf(t, rest...), 2, "one ended, one took its place")
}

// TestGoalRuns_AStandingYesIsOffUntilItsPersonTurnsItOn: it covers the pieces they are the developer of, with the play
// they said yes to, and only while nothing has run there; as no press stands behind it, it counts as an automatic run.
func TestGoalRuns_AStandingYesIsOffUntilItsPersonTurnsItOn(t *testing.T) {
	g := newGoalRig(t, map[string]string{"theirs": tester, "nobodys": ""})
	g.approve(t, dev, 5, false)
	g.dispatch(t)
	require.Empty(t, g.runsOf(t, "theirs"))

	require.NoError(t, g.Runner.SetGoalOptIn(person(t.Context(), tester), g.play(t, "Another").ID, true))
	g.dispatch(t)
	require.Empty(t, g.runsOf(t, "theirs"), "a yes to one play is no yes to whichever play an approver picks")

	require.NoError(t, g.Runner.SetGoalOptIn(person(t.Context(), tester), g.fix.ID, true))
	g.dispatch(t)
	assert.Equal(t, map[string]string{"theirs": tester}, g.runsOf(t, "theirs", "nobodys"))
	assert.True(t, g.LastChoice().Auto)

	g.endRuns(t, "theirs")
	g.dispatch(t)
	assert.Empty(t, g.runsOf(t, "theirs"), "one run, not one after another")
}

// TestGoalRuns_AFailedPiecePausesWhatItBlocks and says so on the pieces it holds up.
func TestGoalRuns_AFailedPiecePausesWhatItBlocks(t *testing.T) {
	g := newGoalRig(t, map[string]string{"first": dev, "next": dev})
	g.blockedBy(t, "next", "first")
	g.approve(t, dev, 5, true)
	g.dispatch(t)
	g.exec(t, `UPDATE play_trails SET state = 'failed' WHERE target_id = 'first'`)
	g.dispatch(t)

	out, err := g.Runner.GoalRuns(as(t.Context(), tester), "goal")
	require.NoError(t, err)
	byID := map[string]plays.GoalPiece{}
	for _, p := range out.Pieces {
		byID[p.TicketID] = p
	}
	assert.Equal(t, plays.GoalPieceFailed, byID["first"].State)
	assert.Empty(t, byID["first"].AgreedBy, "a yes is spent on one run; trying again takes another")
	assert.Equal(t, []any{plays.GoalPieceState(""), dev, []string{"first"}}, []any{byID["next"].State, byID["next"].AgreedBy, byID["next"].PausedBy})
}

// TestGoalRuns_EveryYesIsTakenBack: the approval, a piece's yes, a queued run and a standing yes each stop the run they
// would have started.
func TestGoalRuns_EveryYesIsTakenBack(t *testing.T) {
	for _, tt := range []struct {
		name string
		undo func(t *testing.T, g *goalRig)
	}{
		{"the approval", func(t *testing.T, g *goalRig) {
			_, err := g.Runner.WithdrawGoal(as(t.Context(), tester), "goal")
			require.NoError(t, err)
		}},
		{"the piece's yes", func(t *testing.T, g *goalRig) {
			_, err := g.Runner.WithdrawPiece(as(t.Context(), dev), "goal", "p")
			require.NoError(t, err)
		}},
		{"the queued run", func(t *testing.T, g *goalRig) {
			_, err := g.Runner.CancelQueued(as(t.Context(), dev), g.only(t, "p").ID)
			require.NoError(t, err)
		}},
		{"a new developer", func(t *testing.T, g *goalRig) { g.exec(t, `UPDATE tickets SET developer = ? WHERE id = 'p'`, tester) }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g := newGoalRig(t, map[string]string{"p": dev, "busy": dev})
			g.press(t, g.fix.ID, "busy", dev)
			g.approve(t, dev, 1, true)
			g.dispatch(t)
			require.Equal(t, plays.ReasonGoalLimit, g.only(t, "p").Reason, "queued, held by the limit")

			tt.undo(t, g)
			g.endRuns(t, "busy")
			g.dispatch(t)
			g.dispatch(t)
			assert.Empty(t, g.runsOf(t, "p"))
		})
	}
	t.Run("a standing yes, on one piece", func(t *testing.T) {
		g := newGoalRig(t, map[string]string{"p": dev, "first": tester})
		g.blockedBy(t, "p", "first")
		require.NoError(t, g.Runner.SetGoalOptIn(person(t.Context(), dev), g.fix.ID, true))
		g.approve(t, tester, 1, false)
		_, err := g.Runner.WithdrawPiece(as(t.Context(), dev), "goal", "p")
		require.NoError(t, err)
		g.done(t, "first")
		g.dispatch(t)
		assert.Empty(t, g.runsOf(t, "p"))
	})
}
