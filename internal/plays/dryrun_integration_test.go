package plays_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/plays"
)

// footprint is everything a run leaves behind that a dry run must not: rows, events, posts and turns.
type footprint struct {
	queue, trails, breakers, outbox, started, sent int
	turn                                           bool
}

func (r *rig) footprint(t *testing.T, ticketIDs ...string) footprint {
	t.Helper()
	f := footprint{started: r.runsStarted(t), sent: r.Sent(), turn: r.TurnStarted()}
	for _, id := range ticketIDs {
		f.queue += len(r.queued(t, id))
		trails, err := r.store.PlayTrails.ListTrailsByTarget(t.Context(), plays.TargetTicket, id)
		require.NoError(t, err)
		f.trails += len(trails)
		breakers, err := r.store.PlayQueue.ListTrippedBreakers(t.Context(), plays.TargetTicket, id)
		require.NoError(t, err)
		f.breakers += len(breakers)
	}
	rows, err := r.store.Outbox.Unpublished(t.Context(), 1000)
	require.NoError(t, err)
	f.outbox = len(rows)
	return f
}

func TestDryRun_SaysWhatARealRunWouldAndLeavesNothingBehind(t *testing.T) {
	r := newRig(t, openStore(t))
	p := r.play(t, "Ship it")
	ready := plays.Conditions{Match: plays.MatchAll, Groups: []plays.Group{{Match: plays.MatchAll, Rules: []plays.Rule{
		{Field: plays.FieldLabel, Op: plays.OpIs, Values: []string{"ready"}},
	}}}}
	a := r.autoPlay(t, p.ID, plays.MomentTicketUnblocked, func(a *plays.AutoPlay) { a.Enabled, a.Conditions = false, ready })
	r.SetTicket("t-1", plays.Facts{ProjectID: project, Developer: dev, Labels: []string{"ready"}})
	r.SetTicket("t-2", plays.Facts{ProjectID: project, Developer: dev, Labels: []string{"ready"}})
	r.SetTicket("t-3", plays.Facts{ProjectID: project, Developer: dev})
	// With one run left in the month, the second match is where a real queue would refuse.
	r.setCaps(t, 1, 2)
	r.Grant(admin)
	before := r.footprint(t, "t-1", "t-2", "t-3")

	t.Run("refuses someone who may not edit the auto play", func(t *testing.T) {
		_, err := r.Runner.DryRunAutoPlay(as(t.Context(), tester), ws, p.ID, a.ID, nil)
		require.ErrorIs(t, err, apperrs.ErrForbidden)
	})

	r.GrantWrite(admin)
	run, err := r.Runner.DryRunAutoPlay(as(t.Context(), admin), ws, p.ID, a.ID, nil)
	require.NoError(t, err)
	lines := map[string]plays.DryRunLine{}
	for _, l := range run.Lines {
		lines[l.TicketID] = l
	}
	assert.Equal(t, 2, run.Matched)
	assert.Equal(t, plays.DryStart, lines["t-1"].Outcome)
	assert.Equal(t, dev, lines["t-1"].PersonID)
	assert.Empty(t, lines["t-1"].ComputerID+lines["t-1"].Computer, "which computer is its owner's to know")
	assert.Equal(t, plays.DryNotRun, lines["t-2"].Outcome)
	assert.Contains(t, lines["t-2"].Why, "cap of 1 automatic runs")
	assert.False(t, lines["t-3"].In)
	assert.Contains(t, lines["t-3"].Why, "label is ready")

	assert.Equal(t, before, r.footprint(t, "t-1", "t-2", "t-3"))
}

// fixedAsks is a person whose tokens ask before the same tools on every computer.
type fixedAsks []string

func (f fixedAsks) RunAsks(context.Context, string, string, mcptool.Toolset) ([]string, error) {
	return f, nil
}

func TestDryRun_ShowsThePromptAndAsksOnlyToTheRunsPerson(t *testing.T) {
	r := newRig(t, openStore(t))
	p := r.play(t, "Ship it")
	r.storeMemories(t, "m-signing-key")
	a := r.autoPlay(t, p.ID, plays.MomentTicketUnblocked, func(a *plays.AutoPlay) { a.Enabled, a.MemoryIDs = false, []string{"m-signing-key"} })
	r.SetMemories(project, "m-signing-key")
	r.SetTicket("t-1", plays.Facts{ProjectID: project, Developer: dev})
	r.Runner.SetAskReader(fixedAsks{"ticket_delete"})
	r.Grant(admin)
	r.GrantWrite(admin)
	r.GrantWrite(dev)

	someoneElse, err := r.Runner.DryRunAutoPlay(as(t.Context(), admin), ws, p.ID, a.ID, nil)
	require.NoError(t, err)
	line := someoneElse.Lines[0]
	assert.Equal(t, plays.DryStart, line.Outcome)
	assert.Empty(t, line.Prompt)
	assert.Empty(t, line.AsksBefore)
	assert.Contains(t, line.Why, "only to")
	body, err := json.Marshal(someoneElse)
	require.NoError(t, err)
	assert.NotContains(t, string(body), "m-signing-key")

	own, err := r.Runner.DryRunAutoPlay(as(t.Context(), dev), ws, p.ID, a.ID, nil)
	require.NoError(t, err)
	assert.Contains(t, own.Lines[0].Prompt, "Do it.")
	assert.Contains(t, own.Lines[0].Prompt, "m-signing-key")
	assert.Equal(t, []string{"ticket_delete"}, own.Lines[0].AsksBefore)
}

// The real queue lets a second match wait while the first holds what both need; a dry run's own first start counts too.
func TestDryRun_ASecondMatchWaitsAsTheRealQueueWould(t *testing.T) {
	for _, tc := range []struct {
		name       string
		oneAtATime bool
		runsAtOnce int
		reason     string
	}{
		{"one at a time", true, 5, plays.ReasonOneAtATime},
		{"one run per computer", false, 1, "no_computer_ready"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t, openStore(t))
			r.runsAtOnce(tc.runsAtOnce)
			p := r.play(t, "Ship it")
			a := r.autoPlay(t, p.ID, plays.MomentTicketUnblocked, func(a *plays.AutoPlay) { a.Enabled, a.OneAtATime = false, tc.oneAtATime })
			r.SetTicket("t-1", plays.Facts{ProjectID: project, Developer: dev})
			r.SetTicket("t-2", plays.Facts{ProjectID: project, Developer: dev})
			r.Grant(admin)
			r.GrantWrite(admin)

			run, err := r.Runner.DryRunAutoPlay(as(t.Context(), admin), ws, p.ID, a.ID, nil)
			require.NoError(t, err)
			require.Len(t, run.Lines, 2)
			assert.Equal(t, plays.DryStart, run.Lines[0].Outcome)
			assert.Equal(t, plays.DryWait, run.Lines[1].Outcome)
			assert.Empty(t, run.Lines[1].WaitingOn, "why each computer can't take it is their owner's to know, as in the queue")
			assert.Equal(t, tc.reason, run.Lines[1].Why)
		})
	}
}
