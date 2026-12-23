package plays

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/agent"
	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/harness/harnesstest"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// endedRun runs the fixture's ticket play to a failed end and returns its trail.
func endedRun(t *testing.T, f *runnerFixture) *Trail {
	t.Helper()
	trail, obs := driveTurn(t, f, ticketRun())
	obs.OnStarted("th-1")
	obs.OnFinished(harness.TurnResult{State: harness.TurnError, LastError: "Lost the connection to T3 Code"}, "")
	return trail
}

type continued struct {
	trail *Trail
	err   error
}

// continueAsync sends message to the trail's thread and returns the turn it opened, while Continue waits on how it opens.
func continueAsync(t *testing.T, f *runnerFixture, trailID, message string) (<-chan continued, agent.TurnRequest) {
	t.Helper()
	out := make(chan continued, 1)
	go func() {
		got, err := f.runner.Continue(ctxAs(starter), trailID, message, ViaWeb)
		out <- continued{got, err}
	}()
	<-f.turns.done
	return out, f.turns.last()
}

func TestContinue_EndedRun_SendsOnlyTheMessageToItsOwnThreadAsTheSameTrail(t *testing.T) {
	f := newRunnerFixture()
	trail := endedRun(t, f)

	done, req := continueAsync(t, f, trail.ID, "  Keep two threads.  ")
	assert.Equal(t, "Keep two threads.", req.RequestBody)
	assert.Nil(t, req.Play, "the play's instructions are not sent again")
	assert.True(t, req.KeepThread, "only the run's own thread will do")
	assert.Equal(t, trail.ConversationID, req.ConversationID)
	assert.Equal(t, starter, req.ViaUserID)
	req.Observer.OnStarted("th-1")
	got := <-done
	require.NoError(t, got.err)

	assert.Equal(t, trail.ID, got.trail.ID)
	assert.Equal(t, TrailRunning, got.trail.State)
	assert.Empty(t, got.trail.LastError)
	last := got.trail.Activity[len(got.trail.Activity)-1]
	assert.Equal(t, harness.ActivityUserMessage, last.Kind, "the transcript shows the message as the starter's")
	assert.Equal(t, "Keep two threads.", last.Detail)
	assert.Contains(t, f.threads.posts, fakePost{trail.ConversationID, starter, "Keep two threads."})
	assert.Len(t, f.trails.all(), 1, "same trail")
	assert.Empty(t, f.trails.eventsFor(TopicRunStarted)[1:], "a continued run announces no second start")
}

func TestContinue_ThreadGone_PutsTheTrailBackAndStartsThePlayAgainWithTheMessage(t *testing.T) {
	f := newRunnerFixture()
	trail := endedRun(t, f)
	f.trails.byID[trail.ID].CustomInstructions = "Be brief."

	done, req := continueAsync(t, f, trail.ID, "Keep two threads.")
	req.Observer.OnFinished(harness.TurnResult{State: harness.TurnError, LastError: "the harness session is gone", SessionGone: true}, "")
	got := <-done
	require.NoError(t, got.err)

	assert.NotEqual(t, trail.ID, got.trail.ID, "a new run")
	assert.Equal(t, "Be brief.\n\nKeep two threads.", got.trail.CustomInstructions)
	<-f.turns.done
	assert.NotNil(t, f.turns.last().Play, "the new run hears the play")
	old, err := f.trails.GetTrail(t.Context(), trail.ID)
	require.NoError(t, err)
	assert.Equal(t, TrailFailed, old.State, "the old trail ends as it had")
	assert.Equal(t, "Lost the connection to T3 Code", old.LastError)
	assert.Contains(t, f.threads.noteBodies(), threadGoneNote)
}

func TestContinue_Refusals(t *testing.T) {
	f := newRunnerFixture()
	f.turns.hold = true
	t.Cleanup(f.turns.releaseAll)
	trail, obs := driveTurn(t, f, ticketRun())
	obs.OnStarted("th-1")

	_, err := f.runner.Continue(ctxAs(starter), trail.ID, "more", ViaWeb)
	assert.ErrorIs(t, err, apperrs.ErrConflict, "a run still going is answered or stopped, not continued")
	_, err = f.runner.Continue(ctxAs("stranger"), trail.ID, "more", ViaWeb)
	assert.ErrorIs(t, err, apperrs.ErrNotFound, "a run of a play the caller can't see")
	f.perm.grants["reader"] = []permissions.Action{permissions.PlaysRead, permissions.TicketsRead}
	_, err = f.runner.Continue(ctxAs("reader"), trail.ID, "more", ViaWeb)
	assert.ErrorIs(t, err, apperrs.ErrForbidden, "seeing the play does not continue a run")
	f.perm.grants["manager"] = []permissions.Action{permissions.PlaysRead, permissions.PlaysWrite, permissions.TicketsRead}
	_, err = f.runner.Continue(ctxAs("manager"), trail.ID, "more", ViaWeb)
	assert.ErrorIs(t, err, apperrs.ErrForbidden, "managing plays does not put words in the starter's mouth on the starter's computer")
	_, err = f.runner.Continue(ctxAs(starter), trail.ID, "  ", ViaWeb)
	assert.ErrorIs(t, err, apperrs.ErrInvalid)
	_, err = f.runner.Continue(ctxAs(starter), " ", "more", ViaWeb)
	assert.ErrorIs(t, err, apperrs.ErrInvalid)
	_, err = f.runner.Continue(ctxAs(starter), "missing", "more", ViaWeb)
	assert.ErrorIs(t, err, apperrs.ErrNotFound)

	seedTrail(f, "tr-old", TrailDone, "th-0")
	_, err = f.runner.Continue(ctxAs(starter), "tr-old", "more", ViaWeb)
	assert.ErrorIs(t, err, apperrs.ErrConflict, "another run on the target is going")
	assert.Len(t, f.turns.reqs, 1, "nothing was sent")
}

// TestContinue_TicketAStrangersTextReachedSinceTheRunEnded_OnlyAPersonOnTheirOwnDeviceContinues: a merge can hand an
// ended run's ticket a stranger's text, and a continue or a mention is a run's next turn there as much as a press is (ADR 0281).
func TestContinue_TicketAStrangersTextReachedSinceTheRunEnded_OnlyAPersonOnTheirOwnDeviceContinues(t *testing.T) {
	f := newRunnerFixture()
	trail := endedRun(t, f)
	f.runner.facts = &fakeFacts{byID: map[string]Facts{ticketID: {Stranger: true}}}

	_, err := f.runner.Continue(ctxAs(starter), trail.ID, "more", ViaMCP)
	require.ErrorIs(t, err, apperrs.ErrForbidden, "a token continuing is an agent pressing")
	assert.Contains(t, err.Error(), "open the ticket and run the play yourself")
	m := agent.Mention{ConversationID: trail.ConversationID, ThreadID: "th-1", UserID: starter, Message: "@Agent carry on"}
	assert.False(t, f.runner.ContinueThread(t.Context(), m), "a mention carries no signed-in device")
	assert.Len(t, f.turns.reqs, 1, "nothing was sent")

	person := identity.WithActor(t.Context(), identity.Actor{ID: starter, Session: true})
	done := make(chan error, 1)
	go func() {
		_, err := f.runner.Continue(person, trail.ID, "more", ViaWeb)
		done <- err
	}()
	<-f.turns.done
	f.turns.last().Observer.OnStarted("th-1")
	require.NoError(t, <-done, "a person in the app reads it and continues")
}

func TestContinue_ThreadGone_StartingAgainNeedsALocation_SaysItDidNotStart(t *testing.T) {
	f := newRunnerFixture()
	trail := endedRun(t, f)
	f.harness.unlinked = true

	done, req := continueAsync(t, f, trail.ID, "Keep two threads.")
	req.Observer.OnFinished(harness.TurnResult{State: harness.TurnError, LastError: "the harness session is gone", SessionGone: true}, "")
	got := <-done

	var refusal *HarnessRefusal
	require.ErrorAs(t, got.err, &refusal, "the caller hears it needs a location, to ask where")
	assert.Equal(t, RefusalNeedsLocation, refusal.Reason)
	assert.Len(t, f.trails.all(), 1, "no new run started")
	assert.NotContains(t, f.threads.noteBodies(), threadGoneNote, "nothing claims the play started again")
	old, err := f.trails.GetTrail(t.Context(), trail.ID)
	require.NoError(t, err)
	assert.Equal(t, threadGoneNotStartedNote, old.Activity[len(old.Activity)-1].Summary)
}

func TestContinue_ThreadGone_StartsAgainWhereTheRunWas_WithoutAskingOrTheLink(t *testing.T) {
	f := newRunnerFixture()
	in := ticketRun()
	in.ComputerID, in.HarnessProjectID = "c-1", "t3-nexul"
	trail, obs := driveTurn(t, f, in)
	obs.OnStarted("th-1")
	obs.OnFinished(harness.TurnResult{State: harness.TurnError, LastError: "Lost the connection to T3 Code"}, "")
	f.harness.unlinked = true

	done, req := continueAsync(t, f, trail.ID, "Keep two threads.")
	req.Observer.OnFinished(harness.TurnResult{State: harness.TurnError, LastError: "the harness session is gone", SessionGone: true}, "")
	got := <-done

	require.NoError(t, got.err, "the run knows where it ran, so nobody is asked")
	assert.NotEqual(t, trail.ID, got.trail.ID)
	assert.True(t, f.harness.recorded, "the old run's location is rechecked, not the starter's link")
	assert.Equal(t, "t3-nexul", f.harness.lastChoice.HarnessProjectID)
	assert.Contains(t, f.threads.noteBodies(), threadGoneNote)
}

func TestContinue_ThreadGone_ItsFolderDeleted_PlacesTheRunAgain(t *testing.T) {
	f := newRunnerFixture()
	in := ticketRun()
	in.ComputerID, in.HarnessProjectID = "c-1", "t3-nexul"
	trail, obs := driveTurn(t, f, in)
	obs.OnStarted("th-1")
	obs.OnFinished(harness.TurnResult{State: harness.TurnError, LastError: "Lost the connection to T3 Code"}, "")
	f.runner.checkouts = &fakeCheckouts{projects: []harness.Project{{ID: "t3-other"}}}
	f.harness.unlinked = true

	done, req := continueAsync(t, f, trail.ID, "Keep two threads.")
	req.Observer.OnFinished(harness.TurnResult{State: harness.TurnError, LastError: "the harness session is gone", SessionGone: true}, "")
	got := <-done

	var refusal *HarnessRefusal
	require.ErrorAs(t, got.err, &refusal, "t3-nexul is no longer listed on c-1, so starting there again would fail in T3")
	assert.Equal(t, RefusalNeedsLocation, refusal.Reason)
	assert.False(t, f.harness.recorded)
	assert.Equal(t, []string{"c-1", ""}, []string{f.harness.lastChoice.ComputerID, f.harness.lastChoice.HarnessProjectID}, "placed again on the computer it ran on")
}

func TestContinue_ThreadGone_ComputerCannotSayWhatItLists_StartsAgainWhereTheRunWas(t *testing.T) {
	f := newRunnerFixture()
	in := ticketRun()
	in.ComputerID, in.HarnessProjectID = "c-1", "t3-nexul"
	trail, obs := driveTurn(t, f, in)
	obs.OnStarted("th-1")
	obs.OnFinished(harness.TurnResult{State: harness.TurnError, LastError: "Lost the connection to T3 Code"}, "")
	f.runner.checkouts = &fakeCheckouts{listErr: errors.New("T3 Code isn't answering")}

	done, req := continueAsync(t, f, trail.ID, "Keep two threads.")
	req.Observer.OnFinished(harness.TurnResult{State: harness.TurnError, LastError: "the harness session is gone", SessionGone: true}, "")
	got := <-done

	require.NoError(t, got.err)
	assert.True(t, f.harness.recorded, "an unanswered list is no proof the folder is gone; the recorded place's own check says why")
}

func TestContinueThread_MentionOnAnEndedRunsThread_ContinuesThatTrailWithoutPostingAgain(t *testing.T) {
	f := newRunnerFixture()
	trail := endedRun(t, f)
	posted := len(f.threads.posts)

	taken := make(chan bool, 1)
	go func() {
		taken <- f.runner.ContinueThread(t.Context(), agent.Mention{ConversationID: trail.ConversationID, ThreadID: "th-1", UserID: starter, Message: " @Agent carry on "})
	}()
	<-f.turns.done
	req := f.turns.last()
	assert.Equal(t, "@Agent carry on", req.RequestBody)
	assert.True(t, req.KeepThread)
	req.Observer.OnStarted("th-1")

	require.True(t, <-taken)
	got, err := f.trails.GetTrail(t.Context(), trail.ID)
	require.NoError(t, err)
	assert.Equal(t, TrailRunning, got.State, "the target shows the work as its run")
	assert.Len(t, f.threads.posts, posted, "the mention is already in the thread")
}

func TestContinueThread_NotARunToContinue_LeavesItToAPlainTurn(t *testing.T) {
	tests := []struct {
		name         string
		conversation func(f *runnerFixture) string
		user         string
		message      string
		thread       string
		computer     string
	}{
		{"a conversation no run used", func(*runnerFixture) string { return "conv-none" }, starter, "carry on", "th-1", ""},
		{"a run still going", func(f *runnerFixture) string {
			seedTrail(f, "tr-1", TrailRunning, "th-1")
			return "conv-tr-1"
		}, starter, "carry on", "th-1", ""},
		{"a mention by someone who can't steer the run", func(f *runnerFixture) string {
			f.perm.grants["reader"] = []permissions.Action{permissions.PlaysRead, permissions.TicketsRead}
			seedTrail(f, "tr-1", TrailDone, "th-1")
			return "conv-tr-1"
		}, "reader", "carry on", "th-1", ""},
		{"a mention by someone who manages plays but did not start the run", func(f *runnerFixture) string {
			f.perm.grants["manager"] = []permissions.Action{permissions.PlaysRead, permissions.PlaysWrite, permissions.TicketsRead}
			seedTrail(f, "tr-1", TrailDone, "th-1")
			return "conv-tr-1"
		}, "manager", "carry on", "th-1", ""},
		{"an empty mention", func(f *runnerFixture) string {
			seedTrail(f, "tr-1", TrailDone, "th-1")
			return "conv-tr-1"
		}, starter, "  ", "th-1", ""},
		{"a conversation whose thread moved past the run", func(f *runnerFixture) string {
			seedTrail(f, "tr-1", TrailDone, "th-1")
			return "conv-tr-1"
		}, starter, "carry on", "th-2", ""},
		{"a pick of a computer the run isn't on", func(f *runnerFixture) string {
			seedTrail(f, "tr-1", TrailDone, "th-1")
			return "conv-tr-1"
		}, starter, "carry on", "th-1", "pc-2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newRunnerFixture()
			conv := tt.conversation(f)

			m := agent.Mention{ConversationID: conv, ThreadID: tt.thread, ComputerID: tt.computer, UserID: tt.user, Message: tt.message}
			assert.False(t, f.runner.ContinueThread(t.Context(), m))
			assert.Empty(t, f.turns.reqs, "nothing was sent")
		})
	}
}

// threadConvs keeps the conversation's one agent thread and how far it was seen, as chat does.
type threadConvs struct {
	*agentConvs
	mu           sync.Mutex
	thread, seen string
}

func (c *threadConvs) SetThread(_ context.Context, _, id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.thread = id
	return nil
}

func (c *threadConvs) MarkSeen(_ context.Context, _, marker string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seen = marker
	return nil
}

func (c *threadConvs) GetConversation(ctx context.Context, id string) (agent.Conversation, error) {
	conv, err := c.agentConvs.GetConversation(ctx, id)
	c.mu.Lock()
	defer c.mu.Unlock()
	conv.ThreadID, conv.SeenMarker = c.thread, c.seen
	return conv, err
}

// A target's runs share one conversation, whose agent thread moves on with each of them; what follows a run up goes to that run's own.
func TestRunner_FollowUpsOfARun_GoOnItsOwnThread(t *testing.T) {
	own := func(t *testing.T, state TrailState, sessionID string) (*runnerFixture, *threadConvs, chan harness.Target) {
		f := newRunnerFixture()
		seedTrail(f, "tr-1", state, sessionID)
		f.trails.byID["tr-1"].Question = &TrailQuestion{Question: askedQuestion(), AskedAt: fixedNow}
		asked := make(chan harness.Target, 4)
		open := func(tgt harness.Target) (harness.StartResult, error) {
			asked <- tgt
			ch := make(chan harness.Update, 1)
			ch <- harness.Update{Terminal: &harness.TurnResult{State: harness.TurnError, LastError: "lost the connection"}}
			close(ch)
			return harness.StartResult{SessionID: tgt.SessionID, Updates: ch}, nil
		}
		client := &harnesstest.Client{
			StartTurnFn: func(_ context.Context, tgt harness.Target, _ string, _ harness.TurnPrompts) (harness.StartResult, error) {
				return open(tgt)
			},
			WatchFn: func(_ context.Context, tgt harness.Target) (harness.StartResult, error) { return open(tgt) },
		}
		convs := &threadConvs{agentConvs: &agentConvs{ticketID: ticketID}, thread: "th-later", seen: "later-run"}
		f.runner.turns = agent.NewService(agent.Config{Conversations: convs, Targets: agentTargets{}, Harnesses: harnesstest.Registry(client), Tickets: agentTickets{}, Live: agentLive{}})
		return f, convs, asked
	}

	t.Run("continue", func(t *testing.T) {
		f, convs, asked := own(t, TrailDone, "th-own")
		_, err := f.runner.Continue(ctxAs(starter), "tr-1", "One more thing.", ViaWeb)
		require.NoError(t, err)
		<-f.trails.terminal
		assert.Equal(t, "th-own", (<-asked).SessionID)
		assert.Len(t, f.trails.all(), 1, "the play did not start again")
		conv, err := convs.GetConversation(t.Context(), "conv-tr-1")
		require.NoError(t, err)
		assert.Equal(t, "th-own", conv.ThreadID, "the conversation goes on where the run went")
		assert.Empty(t, conv.SeenMarker, "the later thread's marker would replay this one's whole past")
	})
	t.Run("answer", func(t *testing.T) {
		f, _, asked := own(t, TrailWaiting, "th-own")
		_, err := f.runner.Answer(identitytest.OwnDevice(onDevice(starter)), "tr-1", "", yesAnswer())
		require.NoError(t, err)
		<-f.trails.terminal
		assert.Equal(t, "th-own", (<-asked).SessionID)
	})
	t.Run("restart", func(t *testing.T) {
		f, _, asked := own(t, TrailRunning, "th-own")
		require.NoError(t, f.runner.ResumeRunsAfterRestart(t.Context()))
		<-f.trails.terminal
		assert.Equal(t, "th-own", (<-asked).SessionID)
	})
	t.Run("continue a run that never got a thread", func(t *testing.T) {
		f, _, asked := own(t, TrailFailed, "")
		next, err := f.runner.Continue(ctxAs(starter), "tr-1", "Try again.", ViaWeb)
		require.NoError(t, err)
		assert.NotEqual(t, "tr-1", next.ID, "the play starts again, rather than its message reaching another run's agent")
		<-f.trails.terminal
		assert.False(t, (<-asked).KeepSession)
	})
}
