package plays_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/tickets"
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
	g.exec(t, `INSERT INTO tickets (id, title, body, status, developer, project_id, position, created_at, updated_at) VALUES (?, ?, '', 'open', ?, ?, (SELECT COUNT(*) FROM tickets), 1, 1)`, id, id, developer, project)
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
	g.exec(t, `UPDATE play_trails SET state = 'failed', ended_at = started_at WHERE target_id = 'first'`)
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

// Which play runs on a piece is told to who may see that play, and to who started it.
func TestGoalRuns_APlayHiddenFromTheReaderIsNotNamed(t *testing.T) {
	g := newGoalRig(t, map[string]string{"p": dev})
	g.approve(t, dev, 5, true)
	g.dispatch(t)
	g.Hide(tester, g.fix.ID)
	g.Hide(dev, g.fix.ID)
	for who, want := range map[string]bool{tester: false, dev: true} {
		out, err := g.Runner.GoalRuns(as(t.Context(), who), "goal")
		require.NoError(t, err)
		require.Len(t, out.Pieces, 1)
		assert.Equal(t, want, out.Pieces[0].TrailID != "", who)
	}
}

func TestSetGoalOptIn_TakesAPlayTheyMayRun(t *testing.T) {
	g := newGoalRig(t, map[string]string{"p": tester})
	g.Exclude(tester, g.fix.ID)
	require.ErrorIs(t, g.Runner.SetGoalOptIn(person(t.Context(), tester), g.fix.ID, true), apperrs.ErrNotFound)
	require.NoError(t, g.Runner.SetGoalOptIn(person(t.Context(), tester), g.fix.ID, false), "taking a yes back is always theirs")
}

// TestGoalRuns_EveryYesIsTakenBack: every way a yes ends stops a run that is still only queued, and it does not come back
// by itself once the way it ended is undone.
func TestGoalRuns_EveryYesIsTakenBack(t *testing.T) {
	developer := func(t *testing.T, g *goalRig, to string) {
		t.Helper()
		g.exec(t, `UPDATE tickets SET developer = ? WHERE id = 'p'`, to)
	}
	withdraw := func(t *testing.T, g *goalRig) {
		t.Helper()
		_, err := g.Runner.WithdrawPiece(as(t.Context(), dev), "goal", "p")
		require.NoError(t, err)
	}
	cancel := func(t *testing.T, g *goalRig) {
		t.Helper()
		_, err := g.Runner.CancelQueued(as(t.Context(), dev), g.only(t, "p").ID)
		require.NoError(t, err)
	}
	optIn := func(t *testing.T, g *goalRig, on bool) {
		t.Helper()
		require.NoError(t, g.Runner.SetGoalOptIn(person(t.Context(), dev), g.fix.ID, on))
	}
	for _, tt := range []struct {
		name     string
		standing bool
		undo     func(t *testing.T, g *goalRig)
	}{
		{"the approval withdrawn", false, func(t *testing.T, g *goalRig) {
			_, err := g.Runner.WithdrawGoal(as(t.Context(), tester), "goal")
			require.NoError(t, err)
		}},
		{"the approval moved to another play and back", false, func(t *testing.T, g *goalRig) {
			fix := g.fix
			g.fix = g.play(t, "Another")
			g.approve(t, tester, 1, false)
			g.fix = fix
			g.approve(t, tester, 1, false)
		}},
		{"the piece's yes withdrawn", false, withdraw},
		{"the queued run cancelled", false, cancel},
		{"the piece reassigned", false, func(t *testing.T, g *goalRig) { developer(t, g, tester) }},
		{"the piece reassigned and handed back", false, func(t *testing.T, g *goalRig) { developer(t, g, tester); developer(t, g, dev) }},
		{"the piece taken out of the goal and put back", false, func(t *testing.T, g *goalRig) {
			g.exec(t, `DELETE FROM ticket_links WHERE ticket_id = 'p' AND kind = 'parent'`)
			g.exec(t, `INSERT INTO ticket_links (ticket_id, kind, target_id, created_at) VALUES ('p', 'parent', 'goal', 1)`)
		}},
		{"the piece run by hand", false, func(t *testing.T, g *goalRig) {
			g.clock = g.clock.Add(time.Minute)
			g.press(t, g.play(t, "By hand").ID, "p", tester)
			g.endRuns(t, "p")
		}},
		{"its person's account disabled", false, func(t *testing.T, g *goalRig) {
			g.exec(t, `UPDATE users SET account_status = 'disabled' WHERE id = ?`, dev)
		}},
		{"the piece done", false, func(t *testing.T, g *goalRig) { g.exec(t, `UPDATE tickets SET status = 'done' WHERE id = 'p'`) }},
		{"a standing yes switched off", true, func(t *testing.T, g *goalRig) {
			optIn(t, g, false)
			assert.Equal(t, plays.QueueCancelled, g.only(t, "p").Status, "dropped at once, not when its turn comes")
		}},
		{"a standing yes, its queued run cancelled", true, cancel},
		{"a standing yes withdrawn on the piece", true, withdraw},
		{"a standing yes, its person's account disabled", true, func(t *testing.T, g *goalRig) {
			g.exec(t, `UPDATE users SET account_status = 'disabled' WHERE id = ?`, dev)
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g := newGoalRig(t, map[string]string{"p": dev, "busy": tester})
			g.press(t, g.fix.ID, "busy", tester)
			if tt.standing {
				optIn(t, g, true)
				g.approve(t, tester, 1, false)
			} else {
				g.approve(t, dev, 1, true)
			}
			g.dispatch(t)
			require.Equal(t, plays.ReasonGoalLimit, g.only(t, "p").Reason, "queued, held by the limit")

			tt.undo(t, g)
			g.endRuns(t, "busy")
			g.dispatch(t)
			g.dispatch(t)
			assert.Empty(t, g.runsOf(t, "p"))
		})
	}
}

// TestGoalRuns_ARunWaitingOnAComputerIsDroppedAsItsYesEnds, not when it is next tried: until then the goal would show a yes
// nobody holds.
func TestGoalRuns_ARunWaitingOnAComputerIsDroppedAsItsYesEnds(t *testing.T) {
	g := newGoalRig(t, map[string]string{"p": dev})
	g.approve(t, dev, 5, true)
	g.Offline(true)
	g.dispatch(t)
	require.Equal(t, plays.QueueQueued, g.only(t, "p").Status)

	g.exec(t, `UPDATE tickets SET developer = ? WHERE id = 'p'`, tester)
	g.dispatch(t)
	assert.Equal(t, plays.QueueSkipped, g.only(t, "p").Status)
}

// TestGoalRuns_AYesNotYetQueuedEndsTheSameWays, while the piece is still blocked.
func TestGoalRuns_AYesNotYetQueuedEndsTheSameWays(t *testing.T) {
	for _, tt := range []struct {
		name string
		end  func(t *testing.T, g *goalRig)
	}{
		{"run by hand", func(t *testing.T, g *goalRig) {
			g.clock = g.clock.Add(time.Minute)
			g.press(t, g.play(t, "By hand").ID, "p", tester)
			g.endRuns(t, "p")
		}},
		{"reassigned and handed back", func(t *testing.T, g *goalRig) {
			g.exec(t, `UPDATE tickets SET developer = ? WHERE id = 'p'`, tester)
			g.exec(t, `UPDATE tickets SET developer = ? WHERE id = 'p'`, dev)
		}},
		{"its person's account disabled", func(t *testing.T, g *goalRig) {
			g.exec(t, `UPDATE users SET account_status = 'disabled' WHERE id = ?`, dev)
		}},
		{"withdrawn", func(t *testing.T, g *goalRig) {
			_, err := g.Runner.WithdrawPiece(as(t.Context(), dev), "goal", "p")
			require.NoError(t, err)
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g := newGoalRig(t, map[string]string{"first": tester, "p": dev})
			g.blockedBy(t, "p", "first")
			g.approve(t, dev, 5, true)
			tt.end(t, g)
			g.exec(t, `UPDATE tickets SET status = 'done' WHERE id = 'first'`)
			g.dispatch(t)
			assert.Empty(t, g.runsOf(t, "p"))
		})
	}
	t.Run("a standing yes withdrawn on one piece stays off it when the piece comes back", func(t *testing.T) {
		g := newGoalRig(t, map[string]string{"first": tester, "p": dev})
		g.blockedBy(t, "p", "first")
		require.NoError(t, g.Runner.SetGoalOptIn(person(t.Context(), dev), g.fix.ID, true))
		g.approve(t, tester, 5, false)
		_, err := g.Runner.WithdrawPiece(as(t.Context(), dev), "goal", "p")
		require.NoError(t, err)
		g.exec(t, `UPDATE tickets SET developer = ? WHERE id = 'p'`, tester)
		g.exec(t, `UPDATE tickets SET developer = ? WHERE id = 'p'`, dev)
		g.exec(t, `UPDATE tickets SET status = 'done' WHERE id = 'first'`)
		g.dispatch(t)
		assert.Empty(t, g.runsOf(t, "p"))
	})
}

// lateGoals lets something land between a use-case's read of the pieces and its write, and fails chosen enqueues.
type lateGoals struct {
	plays.GoalRepo
	afterRead func()
	fails     string
}

func (l *lateGoals) Pieces(ctx context.Context, goalID string) ([]plays.GoalPieceRow, error) {
	rows, err := l.GoalRepo.Pieces(ctx, goalID)
	if fn := l.afterRead; fn != nil {
		l.afterRead = nil
		fn()
	}
	return rows, err
}

func (l *lateGoals) Enqueue(ctx context.Context, it *plays.QueueItem, d plays.DueGoalPiece, evts ...eventbus.OutboxEvent) (bool, error) {
	if it.TargetID == l.fails {
		return false, errors.New("disk I/O error")
	}
	return l.GoalRepo.Enqueue(ctx, it, d, evts...)
}

// TestGoalRuns_TwoPeopleNeverBothWinAnUnassignedPiece: a yes landing between another's read and write wins, on the piece
// and in an approval's bulk tick alike.
func TestGoalRuns_TwoPeopleNeverBothWinAnUnassignedPiece(t *testing.T) {
	for _, tt := range []struct {
		name string
		late func(g *goalRig, t *testing.T) error
	}{
		{"on the piece", func(g *goalRig, t *testing.T) error {
			_, err := g.Runner.AgreeToPiece(person(t.Context(), dev), "goal", "p")
			return err
		}},
		{"in the approval", func(g *goalRig, t *testing.T) error {
			_, err := g.Runner.ApproveGoal(person(t.Context(), dev), "goal", plays.GoalApprovalInput{PlayID: g.fix.ID, Mine: true})
			return err
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g := newGoalRig(t, map[string]string{"p": ""})
			g.approve(t, tester, 5, false)
			late := &lateGoals{GoalRepo: g.store.Goals}
			g.SetGoals(late)
			late.afterRead = func() {
				_, err := g.Runner.AgreeToPiece(person(t.Context(), tester), "goal", "p")
				require.NoError(t, err)
			}
			if err := tt.late(g, t); err != nil {
				require.ErrorIs(t, err, apperrs.ErrConflict)
			}
			g.dispatch(t)
			assert.Equal(t, map[string]string{"p": tester}, g.runsOf(t, "p"), "the first yes stands")
		})
	}
}

// TestGoalRuns_OnePieceThatCannotBeQueuedHoldsUpNoOther.
func TestGoalRuns_OnePieceThatCannotBeQueuedHoldsUpNoOther(t *testing.T) {
	g := newGoalRig(t, map[string]string{"a": dev, "b": dev, "c": dev})
	g.approve(t, dev, 5, true)
	g.SetGoals(&lateGoals{GoalRepo: g.store.Goals, fails: "a"})
	g.dispatch(t)
	assert.Equal(t, map[string]string{"b": dev, "c": dev}, g.runsOf(t, "a", "b", "c"))
}

// TestGoalRuns_AStrangersPieceTakesAYesOnThePieceItself: an approval's bulk tick covers none a stranger wrote, nor one a
// stranger's ticket was merged into since, whose text nobody has said yes to.
func TestGoalRuns_AStrangersPieceTakesAYesOnThePieceItself(t *testing.T) {
	g := newGoalRig(t, map[string]string{"theirs": dev, "merged": dev, "ours": dev, "first": tester})
	g.blockedBy(t, "merged", "first")
	stranger := func(f *plays.Facts) { f.Developer, f.Stranger = dev, true }
	g.ticket("theirs", stranger)
	for _, p := range g.approve(t, dev, 5, true).Pieces {
		if p.TicketID == "theirs" {
			assert.Empty(t, p.AgreedBy, "left out of the bulk yes, and shown so")
		}
	}
	g.ticket("merged", stranger)
	g.done(t, "first")
	g.dispatch(t)
	assert.Equal(t, map[string]string{"ours": dev}, g.runsOf(t, "theirs", "merged", "ours"))

	g.clock = g.clock.Add(time.Minute)
	for _, id := range []string{"theirs", "merged"} {
		_, err := g.Runner.AgreeToPiece(person(t.Context(), dev), "goal", id)
		require.NoError(t, err, id)
	}
	g.dispatch(t)
	assert.Equal(t, map[string]string{"theirs": dev, "merged": dev}, g.runsOf(t, "theirs", "merged"))
}

// TestGoalRuns_ADoneGoalStartsNoMore: whoever closes the goal means its rest not to run, a piece a yes was given for, one a
// standing yes covers and one already queued alike; opened again, a yes not yet spent counts again.
func TestGoalRuns_ADoneGoalStartsNoMore(t *testing.T) {
	g := newGoalRig(t, map[string]string{"first": tester, "agreed": dev, "queued": dev, "standing": tester})
	for _, id := range []string{"agreed", "standing"} {
		g.blockedBy(t, id, "first")
	}
	g.Offline(true)
	g.approve(t, dev, 5, true)
	require.NoError(t, g.Runner.SetGoalOptIn(person(t.Context(), tester), g.fix.ID, true))
	g.dispatch(t)
	g.exec(t, `UPDATE tickets SET status = 'done' WHERE id IN ('goal', 'first')`)
	g.ticket("goal", func(f *plays.Facts) { f.Stage = plays.StageDone })
	g.Offline(false)
	g.clock = g.clock.Add(2 * time.Minute)
	g.dispatch(t)
	assert.Empty(t, g.runsOf(t, "agreed", "queued", "standing"))
	assert.Equal(t, []any{plays.QueueSkipped, "the goal is done"}, []any{g.only(t, "queued").Status, g.only(t, "queued").Reason})
	_, err := g.Runner.ApproveGoal(person(t.Context(), dev), "goal", plays.GoalApprovalInput{PlayID: g.fix.ID})
	require.ErrorIs(t, err, apperrs.ErrConflict)
	_, err = g.Runner.AgreeToPiece(person(t.Context(), dev), "goal", "queued")
	require.ErrorIs(t, err, apperrs.ErrConflict)

	g.exec(t, `UPDATE tickets SET status = 'open' WHERE id = 'goal'`)
	g.dispatch(t)
	assert.Equal(t, map[string]string{"agreed": dev, "standing": tester}, g.runsOf(t, "agreed", "queued", "standing"))
}

// TestGoalRuns_AMergedGoalsYesesEnd: a merge hands the goal's pieces to the ticket it goes into, whose own approval and
// yeses then decide; undoing it brings the pieces back and no yes, so nothing starts that nobody pressed for since.
func TestGoalRuns_AMergedGoalsYesesEnd(t *testing.T) {
	setup := func(t *testing.T) *goalRig {
		g := newGoalRig(t, map[string]string{"a": tester, "b": dev})
		g.piece(t, "other", "", "")
		g.blockedBy(t, "b", "a")
		g.approve(t, dev, 2, true)
		require.NoError(t, g.store.Tickets.Merge(t.Context(), tickets.MergePlan{TicketID: "goal", IntoID: "other", ActorID: dev, At: g.clock}))
		g.done(t, "a")
		return g
	}
	t.Run("a standing yes counts on the goal they moved to", func(t *testing.T) {
		g := setup(t)
		require.NoError(t, g.Runner.SetGoalOptIn(person(t.Context(), dev), g.fix.ID, true))
		_, err := g.Runner.ApproveGoal(person(t.Context(), dev), "other", plays.GoalApprovalInput{PlayID: g.fix.ID, MaxParallel: 2})
		require.NoError(t, err)
		g.dispatch(t)
		assert.Equal(t, map[string]string{"b": dev}, g.runsOf(t, "b"))
	})
	t.Run("an un-merge starts nothing by itself", func(t *testing.T) {
		g := setup(t)
		require.NoError(t, g.store.Tickets.Unmerge(t.Context(), "goal", g.clock, nil))
		g.dispatch(t)
		assert.Empty(t, g.runsOf(t, "b"))
	})
}
