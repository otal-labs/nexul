package plays_test

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/plays"
)

// These replay the counterexamples of docs/verification/run-queue/RunQueue.tla against real SQLite, one step per action.

func (r *rig) activeOn(t *testing.T, ticketID string) []*plays.Trail {
	t.Helper()
	trails, err := r.store.PlayTrails.ListTrailsByTarget(t.Context(), plays.TargetTicket, ticketID)
	require.NoError(t, err)
	var out []*plays.Trail
	for _, tr := range trails {
		if tr.State.Active() {
			out = append(out, tr)
		}
	}
	return out
}

func inProgress(f *plays.Facts) { f.Stage = plays.StageProgress }

// OneRunPerTicket: another person presses Run on the ticket while the queue's start is between its busy check and its trail.
func TestLaunch_AnotherPersonPressesDuringAQueuedStart_OneRunOnTheTicket(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRigOn(&rig{clock: time.Now().UTC()}, openStore(t), time.Now)
		fix := r.play(t, "Fix it")
		r.autoPlay(t, fix.ID, plays.MomentTicketUnblocked)
		review := r.play(t, "Review it")
		r.ticket("t-1", inProgress)
		r.unblock(t, "t-1")

		pressed := make(chan error, 1)
		r.OnNextThread(func() {
			go func() {
				_, err := r.Runner.Run(as(t.Context(), tester), plays.RunInput{PlayID: review.ID, TargetType: plays.TargetTicket, TargetID: "t-1", Via: plays.ViaWeb})
				pressed <- err
			}()
			synctest.Wait()
		})
		r.dispatch(t)
		synctest.Wait()

		assert.Len(t, r.activeOn(t, "t-1"), 1, "a ticket has one run going")
		assert.ErrorIs(t, <-pressed, apperrs.ErrConflict, "the press finds the queued run going")
		assert.Equal(t, plays.QueueStarted, r.only(t, "t-1").Status)
	})
}

// QueuedRunWaitsForRoom: a person a computer is shared with starts a run on it while the queue's start already counted its room.
func TestLaunch_SharedComputerFillsDuringAQueuedStart_TheQueuedRunWaits(t *testing.T) {
	r := newRig(t, openStore(t))
	fix := r.play(t, "Fix it")
	r.autoPlay(t, fix.ID, plays.MomentTicketUnblocked)
	review := r.play(t, "Review it")
	r.ticket("t-1")
	r.ticket("t-2", inProgress)
	r.unblock(t, "t-1")

	r.OnNextThread(func() {
		_, err := r.Runner.Run(as(t.Context(), tester), plays.RunInput{
			PlayID: review.ID, TargetType: plays.TargetTicket, TargetID: "t-2", ComputerID: "c-" + dev, Via: plays.ViaWeb,
		})
		require.NoError(t, err)
	})
	r.dispatch(t)

	running, err := r.store.Pairing.CountRunning(t.Context(), []string{"c-" + dev})
	require.NoError(t, err)
	assert.Equal(t, 1, running["c-"+dev], "a computer that runs one at once runs one")
	it := r.only(t, "t-1")
	assert.Equal(t, []any{plays.QueueQueued, "no_computer_ready"}, []any{it.Status, it.Reason}, "the queued run waits for room")
}

func personMoveRig(t *testing.T) (*rig, *plays.AutoPlay) {
	t.Helper()
	r := newRig(t, openStore(t))
	r.Grant(alice)
	r.Grant("u-bob")
	a := r.autoPlay(t, r.play(t, "Fix it").ID, plays.MomentTicketUnblocked, asPerson)
	r.ticket("t-1")
	r.unblock(t, "t-1")
	require.Equal(t, alice, r.only(t, "t-1").PersonID)
	return r, a
}

func (r *rig) startedAs(t *testing.T, ticketID, personID string) {
	t.Helper()
	it := r.only(t, ticketID)
	require.Equal(t, []any{plays.QueueStarted, personID}, []any{it.Status, it.PersonID})
	trail, err := r.store.PlayTrails.GetTrail(t.Context(), it.TrailID)
	require.NoError(t, err)
	assert.Equal(t, personID, trail.StarterID, "the run goes as the person on its queue row")
}

// RunsAsItsPerson: the auto play's person changes, and its handler moves the run, after the dispatcher read the run.
func TestDispatch_RunMovedToAnotherPersonMidCheck_StartsAsTheNewPerson(t *testing.T) {
	r, a := personMoveRig(t)
	r.OnNextFacts(func() {
		a.RunAs = "u-bob"
		r.editAutoPlay(t, a)
	})

	r.dispatch(t)
	r.dispatch(t)

	r.startedAs(t, "t-1", "u-bob")
}

// PersonChangeDropsNoRun: the dispatcher reaches the run after the auto play's person changed but before the handler moved it.
func TestDispatch_AutoPlayPersonChangedBeforeTheMove_MovesTheRunInsteadOfSkippingIt(t *testing.T) {
	r, a := personMoveRig(t)
	a.RunAs = "u-bob"
	require.NoError(t, r.store.Plays.UpdateAutoPlay(t.Context(), a))

	r.dispatch(t)
	r.dispatch(t)

	r.startedAs(t, "t-1", "u-bob")
}

// DecidedNeverRuns, which holds: a cancel that lands while the dispatcher checks the run wins over its start.
func TestDispatch_CancelledWhileChecked_NeverStarts(t *testing.T) {
	r := newRig(t, openStore(t))
	r.autoPlay(t, r.play(t, "Fix it").ID, plays.MomentTicketUnblocked)
	r.ticket("t-1")
	r.unblock(t, "t-1")
	id := r.only(t, "t-1").ID
	r.OnNextFacts(func() {
		_, err := r.Runner.CancelQueued(as(t.Context(), dev), id)
		require.NoError(t, err)
	})

	r.dispatch(t)

	assert.Equal(t, plays.QueueCancelled, r.only(t, "t-1").Status)
	assert.Empty(t, r.activeOn(t, "t-1"), "no run starts for a cancelled item")
}

// OneRunPerTicket, the model's shortest path: someone continues the ticket's ended run while a queued start is between
// its busy check and its trail.
func TestLaunch_ContinueDuringAQueuedStart_OneRunOnTheTicket(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRigOn(&rig{clock: time.Now().UTC()}, openStore(t), time.Now)
		fix := r.play(t, "Fix it")
		r.autoPlay(t, fix.ID, plays.MomentTicketUnblocked)
		r.ticket("t-1")
		earlier := r.press(t, r.play(t, "Review it").ID, "t-1", tester)
		r.endRuns(t, "t-1")
		r.unblock(t, "t-1")

		continued := make(chan error, 1)
		r.OnNextThread(func() {
			go func() {
				_, err := r.Runner.Continue(as(t.Context(), tester), earlier, "once more", plays.ViaWeb)
				continued <- err
			}()
			synctest.Wait()
		})
		r.dispatch(t)
		synctest.Wait()

		assert.Len(t, r.activeOn(t, "t-1"), 1, "a ticket has one run going")
		assert.ErrorIs(t, <-continued, apperrs.ErrConflict, "the continue finds the queued run going")
	})
}

// A stranger's ticket is merged into one whose run is already queued, before the queue reaches it.
func TestDispatch_ATicketThatBecameAStrangersSinceItsRunWasQueued_StartsOnlyAPersonsOwnAssignment(t *testing.T) {
	strangers := func(f *plays.Facts) { f.Stranger = true }
	tests := []struct {
		name   string
		queue  func(t *testing.T, r *rig, fix *plays.Play)
		status plays.QueueStatus
	}{
		{"an auto play's run", func(t *testing.T, r *rig, fix *plays.Play) {
			r.autoPlay(t, fix.ID, plays.MomentTicketUnblocked)
			r.unblock(t, "t-1")
		}, plays.QueueSkipped},
		{"a run a token assigned", func(t *testing.T, r *rig, fix *plays.Play) {
			_, err := r.Runner.AssignPlay(as(t.Context(), tester), fix.ID, "t-1", plays.ViaMCP)
			require.NoError(t, err)
		}, plays.QueueSkipped},
		{"a run a person assigned in their own browser", func(t *testing.T, r *rig, fix *plays.Play) {
			ctx := identity.WithActor(t.Context(), identity.Actor{ID: tester, Session: true})
			_, err := r.Runner.AssignPlay(ctx, fix.ID, "t-1", plays.ViaWeb)
			require.NoError(t, err)
		}, plays.QueueStarted},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newRig(t, openStore(t))
			fix := r.play(t, "Fix it")
			r.ticket("t-1", inProgress)
			tt.queue(t, r, fix)
			require.Equal(t, plays.QueueQueued, r.only(t, "t-1").Status)

			r.ticket("t-1", inProgress, strangers)
			r.dispatch(t)
			it := r.only(t, "t-1")
			assert.Equal(t, tt.status, it.Status)
			if tt.status == plays.QueueSkipped {
				assert.Contains(t, it.Reason, "a stranger wrote its text")
				assert.Empty(t, r.activeOn(t, "t-1"), "nothing starts unattended on a stranger's text")
			}
		})
	}
}

// A mailed ticket is merged into the run's ticket after the front of the queue asked, while the start picks a computer.
func TestDispatch_AStrangersTicketMergedInWhileTheRunStarts_StartsOnlyAPersonsOwnAssignment(t *testing.T) {
	tests := []struct {
		name   string
		ctx    func(context.Context) context.Context
		status plays.QueueStatus
	}{
		{"a run a token assigned", func(ctx context.Context) context.Context { return as(ctx, tester) }, plays.QueueSkipped},
		{"a run a person assigned in their own browser", func(ctx context.Context) context.Context {
			return identity.WithActor(ctx, identity.Actor{ID: tester, Session: true})
		}, plays.QueueStarted},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := migrated.DB(t)
			r := newRig(t, storage.New(db, []byte("0123456789abcdef0123456789abcdef")))
			fix := r.play(t, "Fix it")
			r.ticket("t-1", inProgress)
			_, err := db.Exec(`INSERT INTO tickets (id, title, body, status, project_id, position, created_at, updated_at, reporter_kind)
				VALUES ('t-1', 'A member wrote this', '', 'open', 'project-general', 20, 1, 1, 'user'), ('t-2', 'Mailed in', '', 'open', 'project-general', 21, 1, 1, 'email')`)
			require.NoError(t, err)
			_, err = r.Runner.AssignPlay(tt.ctx(t.Context()), fix.ID, "t-1", plays.ViaMCP)
			require.NoError(t, err)

			r.OnNextThread(func() {
				_, err := db.Exec(`INSERT INTO ticket_merges (ticket_id, into_id, state, created_at, merged_by, merged_at) VALUES ('t-2', 't-1', 'merged', 1, 'alice', 1)`)
				require.NoError(t, err)
			})
			r.dispatch(t)
			it := r.only(t, "t-1")
			assert.Equal(t, tt.status, it.Status)
			if tt.status == plays.QueueSkipped {
				assert.Contains(t, it.Reason, "a stranger wrote its text")
				assert.Empty(t, r.activeOn(t, "t-1"), "the trail's own write refuses it")
			}
		})
	}
}
