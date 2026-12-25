package plays_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/plays"
)

const admin = "u-admin"

// setCaps sets the workspace's caps as someone holding workspaces:write.
func (r *rig) setCaps(t *testing.T, monthly, breaker int) {
	t.Helper()
	r.GrantWorkspaceWrite(admin)
	_, err := r.Runner.SetRunCaps(as(t.Context(), admin), ws, plays.RunCapsPatch{MonthlyRuns: &monthly, BreakerRuns: &breaker})
	require.NoError(t, err)
}

// runsStarted counts the automatic runs the workspace has started, ever.
func (r *rig) runsStarted(t *testing.T) int {
	t.Helper()
	n, err := r.store.PlayQueue.CountStarted(t.Context(), ws, time.Time{})
	require.NoError(t, err)
	return n
}

// crossed lists the percent of each cap notice written so far.
func (r *rig) crossed(t *testing.T) []int {
	t.Helper()
	out := []int{}
	for _, e := range r.capNotices(t) {
		out = append(out, e.Percent)
	}
	return out
}

// noticed lists whom each cap notice names.
func (r *rig) noticed(t *testing.T) [][]string {
	t.Helper()
	out := [][]string{}
	for _, e := range r.capNotices(t) {
		out = append(out, e.People)
	}
	return out
}

func (r *rig) capNotices(t *testing.T) []plays.CapCrossedEvent {
	t.Helper()
	rows, err := r.store.Outbox.Unpublished(t.Context(), 1000)
	require.NoError(t, err)
	out := []plays.CapCrossedEvent{}
	for _, row := range rows {
		if row.Topic != plays.TopicCapCrossed {
			continue
		}
		var e plays.CapCrossedEvent
		require.NoError(t, json.Unmarshal(row.Payload, &e))
		out = append(out, e)
	}
	return out
}

// runOnce unblocks the ticket, dispatches its run, and ends it with outcome and lastError.
func (r *rig) runOnce(t *testing.T, ticketID string, outcome plays.TrailState, lastError string) {
	t.Helper()
	r.unblock(t, ticketID)
	r.dispatch(t)
	trails, err := r.store.PlayTrails.ListTrailsByTarget(t.Context(), plays.TargetTicket, ticketID)
	require.NoError(t, err)
	for _, tr := range trails {
		if tr.State.Active() {
			tr.State, tr.LastError = outcome, lastError
			require.NoError(t, r.store.PlayTrails.UpdateTrail(t.Context(), tr))
		}
	}
	r.clock = r.clock.Add(time.Minute)
}

func TestCaps_MonthlyCap_StartsNoAutoRunPastItAndSaysWhichCap(t *testing.T) {
	for _, tt := range []struct {
		name    string
		cap     int
		started int
		crossed []int
	}{
		{"no cap starts every run, as before caps", 0, 6, []int{}},
		{"a cap of 5 starts 5 and refuses the sixth", 5, 5, []int{80, 100}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := newRig(t, openStore(t))
			r.runsAtOnce(10)
			fix := r.play(t, "Fix it")
			r.autoPlay(t, fix.ID, plays.MomentTicketUnblocked)
			r.setCaps(t, tt.cap, 0)
			for i := 1; i <= 6; i++ {
				id := fmt.Sprintf("t-%d", i)
				r.ticket(id)
				r.unblock(t, id)
			}

			r.dispatch(t)

			assert.Equal(t, tt.started, r.runsStarted(t))
			assert.Equal(t, tt.crossed, r.crossed(t), "whoever set the cap hears at 80 percent and at the cap")
			if tt.cap == 0 {
				return
			}
			refused := 0
			for i := 1; i <= 6; i++ {
				it := r.only(t, fmt.Sprintf("t-%d", i))
				if it.Status != plays.QueueDidntRun {
					continue
				}
				refused++
				assert.Contains(t, it.Reason, "cap of 5 automatic runs a month is reached")
				assert.Contains(t, it.Reason, "raises it under Agent, Limits", "the refusal says how to lift it")
				trail, err := r.store.PlayTrails.GetTrail(t.Context(), it.TrailID)
				require.NoError(t, err)
				assert.Equal(t, []any{plays.TrailFailed, dev}, []any{trail.State, trail.StarterID}, "the person whose turns it would have spent is told")
			}
			assert.Equal(t, 1, refused)
		})
	}
}

func TestCaps_Notice_GoesOnceWhenTheCountReachesOrPassesTheCap_ToWhoeverMayStillChangeIt(t *testing.T) {
	r := newRig(t, openStore(t))
	fix := r.play(t, "Fix it")
	r.autoPlay(t, fix.ID, plays.MomentTicketUnblocked)
	r.setCaps(t, 10, 0)
	r.ticket("t-1")
	for range 3 {
		r.runOnce(t, "t-1", plays.TrailDone, "")
	}
	require.Empty(t, r.crossed(t))

	r.setCaps(t, 2, 0)
	r.UnreadOf(admin, errors.New("disk I/O error"))
	r.runOnce(t, "t-1", plays.TrailDone, "")
	assert.Empty(t, r.crossed(t), "sent once a month, it waits until it can be read who it is for")
	r.Unread(nil)
	r.runOnce(t, "t-1", plays.TrailDone, "")
	assert.Equal(t, []int{100}, r.crossed(t), "a cap lowered below the month's count still says so, once")
	assert.Equal(t, [][]string{{admin}}, r.noticed(t))

	r.RevokeAll(admin)
	r.clock = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	r.runOnce(t, "t-1", plays.TrailDone, "")
	r.runOnce(t, "t-1", plays.TrailDone, "")
	r.runOnce(t, "t-1", plays.TrailDone, "")
	assert.Equal(t, []int{100, 100}, r.crossed(t))
	assert.Equal(t, [][]string{{admin}, {}}, r.noticed(t), "someone who may no longer change the caps leaves it to the Owners")
}

func TestCaps_MonthlyCap_CountsAgainNextMonth(t *testing.T) {
	r := newRig(t, openStore(t))
	fix := r.play(t, "Fix it")
	r.autoPlay(t, fix.ID, plays.MomentTicketUnblocked)
	r.setCaps(t, 1, 0)
	r.ticket("t-1")
	r.runOnce(t, "t-1", plays.TrailDone, "")
	r.runOnce(t, "t-1", plays.TrailDone, "")
	require.Equal(t, 1, r.runsStarted(t))

	r.clock = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	r.runOnce(t, "t-1", plays.TrailDone, "")

	assert.Equal(t, 2, r.runsStarted(t))
}

func TestBreaker_SamePlayRunsNTimesOnATicket_StopsItsAutoRunsUntilAPersonResets(t *testing.T) {
	r := newRig(t, openStore(t))
	fix := r.play(t, "Fix it")
	r.autoPlay(t, fix.ID, plays.MomentTicketUnblocked)
	r.setCaps(t, 0, 2)
	r.ticket("t-1")
	r.ticket("t-2")

	for range 4 {
		r.runOnce(t, "t-1", plays.TrailDone, "")
	}
	r.runOnce(t, "t-2", plays.TrailDone, "")

	assert.Equal(t, 3, r.runsStarted(t), "two on t-1, then the breaker; t-2 is another target")
	q, err := r.Runner.GetQueue(as(t.Context(), dev), plays.TargetTicket, "t-1")
	require.NoError(t, err)
	require.Len(t, q.Breakers, 1)
	b := q.Breakers[0]
	assert.Equal(t, "2 automatic runs in 24 hours", b.Reason)
	assert.Contains(t, q.Items[0].Reason, "the loop breaker stopped Fix it on this ticket")

	r.clock = r.clock.Add(48 * time.Hour)
	r.runOnce(t, "t-1", plays.TrailDone, "")
	assert.Equal(t, 3, r.runsStarted(t), "a tripped breaker outlasts the day it counted")

	_, err = r.Runner.ResetBreaker(as(t.Context(), dev), b.ID)
	require.NoError(t, err)
	r.runOnce(t, "t-1", plays.TrailDone, "")
	assert.Equal(t, 4, r.runsStarted(t))
}

// TestBreaker_Reset_CountsFromTheReset: the runs that tripped it are still inside the day, yet after a person resets it
// the next automatic run starts.
func TestBreaker_Reset_CountsFromTheReset(t *testing.T) {
	r := newRig(t, openStore(t))
	r.autoPlay(t, r.play(t, "Fix it").ID, plays.MomentTicketUnblocked)
	r.setCaps(t, 0, 2)
	r.ticket("t-1")
	for range 3 {
		r.runOnce(t, "t-1", plays.TrailDone, "")
	}
	require.Equal(t, 2, r.runsStarted(t))
	q, err := r.Runner.GetQueue(as(t.Context(), dev), plays.TargetTicket, "t-1")
	require.NoError(t, err)
	require.Len(t, q.Breakers, 1)

	r.clock = r.clock.Add(time.Minute)
	_, err = r.Runner.ResetBreaker(as(t.Context(), dev), q.Breakers[0].ID)
	require.NoError(t, err)
	r.clock = r.clock.Add(time.Minute)
	r.runOnce(t, "t-1", plays.TrailDone, "")
	assert.Equal(t, 3, r.runsStarted(t))
}

func TestBreaker_SameFailureTwice_Trips(t *testing.T) {
	limit := "You've hit your usage limit (the limit resets at %s)"
	for _, tt := range []struct {
		name    string
		errs    [2]string
		tripped bool
	}{
		{"one usage limit at two reset times", [2]string{fmt.Sprintf(limit, "14:00"), fmt.Sprintf(limit, "19:30")}, true},
		{"the same failure naming another id", [2]string{"run 4812 failed: lint", "run 4813 failed: lint"}, true},
		{"two different failures", [2]string{"go test failed", "lint failed"}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := newRig(t, openStore(t))
			fix := r.play(t, "Fix it")
			r.autoPlay(t, fix.ID, plays.MomentTicketUnblocked)
			r.setCaps(t, 0, 10)
			r.ticket("t-1")

			r.runOnce(t, "t-1", plays.TrailFailed, tt.errs[0])
			r.runOnce(t, "t-1", plays.TrailFailed, tt.errs[1])
			r.runOnce(t, "t-1", plays.TrailDone, "")

			want := 3
			if tt.tripped {
				want = 2
			}
			assert.Equal(t, want, r.runsStarted(t))
			q, err := r.Runner.GetQueue(as(t.Context(), dev), plays.TargetTicket, "t-1")
			require.NoError(t, err)
			assert.Equal(t, tt.tripped, len(q.Breakers) == 1)
		})
	}
}

func TestBreaker_SwitchedOff_UntripsSoNeitherTheRailNorALaterBreakerKeepsTheOldTrip(t *testing.T) {
	r := newRig(t, openStore(t))
	fix := r.play(t, "Fix it")
	r.autoPlay(t, fix.ID, plays.MomentTicketUnblocked)
	r.setCaps(t, 0, 2)
	r.ticket("t-1")
	for range 3 {
		r.runOnce(t, "t-1", plays.TrailDone, "")
	}
	require.Equal(t, 2, r.runsStarted(t))

	r.setCaps(t, 0, 0)
	q, err := r.Runner.GetQueue(as(t.Context(), dev), plays.TargetTicket, "t-1")
	require.NoError(t, err)
	assert.Empty(t, q.Breakers, "an inert breaker no longer says automatic runs stay stopped")
	r.runOnce(t, "t-1", plays.TrailDone, "")
	assert.Equal(t, 3, r.runsStarted(t))

	r.setCaps(t, 0, 50)
	r.runOnce(t, "t-1", plays.TrailDone, "")
	assert.Equal(t, 4, r.runsStarted(t), "turning it on again starts from no trip")
}

func TestRun_AnAutomationStartsNoRunPastTheQueue(t *testing.T) {
	r := newRig(t, openStore(t))
	fix := r.play(t, "Fix it")
	r.ticket("t-1", func(f *plays.Facts) { f.Stage = plays.StageProgress })
	ctx := identity.WithActor(t.Context(), identity.Actor{ID: dev, Automation: &identity.AutomationRef{ID: "a-1", WorkspaceID: ws}})

	_, err := r.Runner.Run(ctx, plays.RunInput{PlayID: fix.ID, TargetType: plays.TargetTicket, TargetID: "t-1", Via: plays.ViaAutomation})

	require.ErrorIs(t, err, apperrs.ErrForbidden, "a run an automation starts is automatic, so only runPlay's queue may start it")
	trails, err := r.store.PlayTrails.ListTrailsByTarget(t.Context(), plays.TargetTicket, "t-1")
	require.NoError(t, err)
	assert.Empty(t, trails)
}

// failingCaps is the real queue whose caps can't be read.
type failingCaps struct{ plays.QueueRepo }

func (failingCaps) RunCaps(context.Context, string) (plays.RunCaps, error) {
	return plays.RunCaps{}, errors.New("disk I/O error")
}

func TestCaps_Unreadable_HoldTheRunQueuedAndStartNothing(t *testing.T) {
	store := openStore(t)
	r := &rig{clock: time.Date(2026, 10, 10, 9, 0, 0, 0, time.UTC), store: store}
	r.QueueRig = plays.NewQueueRig(store.Plays, store.PlayTrails, failingCaps{store.PlayQueue}, ws, project, func() time.Time { return r.clock })
	r.runsAtOnce(1)
	r.Grant(dev)
	fix := r.play(t, "Fix it")
	r.autoPlay(t, fix.ID, plays.MomentTicketUnblocked)
	r.ticket("t-1")

	r.unblock(t, "t-1")
	r.dispatch(t)

	assert.Equal(t, plays.QueueQueued, r.only(t, "t-1").Status, "a cap that can't be read never fails open")
	assert.Zero(t, r.runsStarted(t))
}

func TestBreaker_Tripped_APersonStartingARunIsToldAndItStillRuns(t *testing.T) {
	r := newRig(t, openStore(t))
	fix := r.play(t, "Fix it")
	r.autoPlay(t, fix.ID, plays.MomentTicketUnblocked)
	r.setCaps(t, 0, 2)
	r.ticket("t-1", func(f *plays.Facts) { f.Stage = plays.StageProgress })
	for range 3 {
		r.runOnce(t, "t-1", plays.TrailDone, "")
	}

	trail, err := r.Runner.Run(as(t.Context(), tester), plays.RunInput{PlayID: fix.ID, TargetType: plays.TargetTicket, TargetID: "t-1", Via: plays.ViaWeb})

	require.NoError(t, err)
	assert.Equal(t, plays.TrailStarting, trail.State)
	assert.Contains(t, trail.Notice, "loop breaker on Fix it here is tripped")
	assert.Contains(t, r.SystemNotes(), trail.Notice, "the thread says so too")
}

func TestBreaker_Reset_Refusals(t *testing.T) {
	r := newRig(t, openStore(t))
	fix := r.play(t, "Fix it")
	r.autoPlay(t, fix.ID, plays.MomentTicketUnblocked)
	r.setCaps(t, 0, 2)
	r.ticket("t-1")
	for range 3 {
		r.runOnce(t, "t-1", plays.TrailDone, "")
	}
	q, err := r.Runner.GetQueue(as(t.Context(), dev), plays.TargetTicket, "t-1")
	require.NoError(t, err)
	id := q.Breakers[0].ID

	_, err = r.Runner.ResetBreaker(as(t.Context(), tester), id)
	require.ErrorIs(t, err, apperrs.ErrForbidden, "neither the developer nor an autoplays:write holder")
	_, err = r.Runner.ResetBreaker(as(t.Context(), dev), "missing")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	_, err = r.Runner.ResetBreaker(as(t.Context(), dev), id)
	require.NoError(t, err)
	_, err = r.Runner.ResetBreaker(as(t.Context(), dev), id)
	require.ErrorIs(t, err, apperrs.ErrConflict, "a breaker that is not tripped has nothing to reset")
}

func TestCaps_Set_Refusals(t *testing.T) {
	r := newRig(t, openStore(t))
	r.GrantWorkspaceWrite(admin)
	two, many, one := 2, plays.MaxMonthlyRuns+1, 1

	_, err := r.Runner.SetRunCaps(as(t.Context(), dev), ws, plays.RunCapsPatch{MonthlyRuns: &two})
	require.ErrorIs(t, err, apperrs.ErrForbidden, "caps need workspaces:write")
	_, err = r.Runner.SetRunCaps(as(t.Context(), admin), ws, plays.RunCapsPatch{MonthlyRuns: &many})
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	_, err = r.Runner.SetRunCaps(as(t.Context(), admin), ws, plays.RunCapsPatch{BreakerRuns: &one})
	require.ErrorIs(t, err, apperrs.ErrInvalid, "a breaker at one run would stop every second run")
	_, err = r.Runner.SetRunCaps(as(t.Context(), admin), ws, plays.RunCapsPatch{})
	require.ErrorIs(t, err, apperrs.ErrInvalid)

	got, err := r.Runner.SetRunCaps(as(t.Context(), admin), ws, plays.RunCapsPatch{BreakerRuns: &two})
	require.NoError(t, err)
	assert.Equal(t, []any{0, 2, admin}, []any{got.MonthlyRuns, got.BreakerRuns, got.UpdatedBy}, "an omitted cap keeps its value")
}
