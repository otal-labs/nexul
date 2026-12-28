package plays

import (
	"cmp"
	"context"
	"errors"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/agent"
	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/harness/harnesstest"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// driveTurn starts a run over the fake turn runner and returns the observer the pipeline would drive.
func driveTurn(t *testing.T, f *runnerFixture, in RunInput) (*Trail, agent.Observer) {
	t.Helper()
	trail, err := f.runner.Run(ctxAs(starter), in)
	require.NoError(t, err)
	<-f.turns.done
	releaseUnheldTurn(f, trail.ID)
	return trail, f.turns.last().Observer
}

// releaseUnheldTurn drops the live entry of a turn the fake already returned from, as the runner's goroutine would
// on exit; done is sent before RunTurn returns, so without this a Stop races that exit.
func releaseUnheldTurn(f *runnerFixture, trailID string) {
	if !f.turns.hold {
		f.runner.clearRun(trailID, f.runner.run(trailID))
	}
}

func TestFinish_WritesRunStartedAndFinishedEvents(t *testing.T) {
	f := newRunnerFixture()
	in := ticketRun()
	in.Via = ViaMCP
	trail, obs := driveTurn(t, f, in)

	obs.OnStarted("sess-1")
	obs.OnActivity(step("Read", "Read main.go"))
	obs.OnFinished(harness.TurnResult{State: harness.TurnDone}, "reply-1")

	ref := RunRef{TrailID: trail.ID, PlayID: fixPlayID, PlayLabel: "Fix with AI", TargetType: TargetTicket, TargetID: ticketID, TargetTitle: "NEX-1", StarterID: starter, Via: ViaMCP, WorkspaceID: workspaceID}
	started := f.trails.eventsFor(TopicRunStarted)
	require.Len(t, started, 1)
	assert.NotEmpty(t, started[0].ID)
	assert.Equal(t, RunStartedEvent{RunRef: ref, HarnessSessionID: "sess-1"}, started[0].Payload)
	finished := f.trails.eventsFor(TopicRunFinished)
	require.Len(t, finished, 1)
	assert.Equal(t, RunFinishedEvent{RunRef: ref, Outcome: TrailDone, ReplyMessageID: "reply-1"}, finished[0].Payload)
}

func TestFinish_FailedOutcome_EventCarriesTheReason(t *testing.T) {
	f := newRunnerFixture()
	_, obs := driveTurn(t, f, RunInput{PlayID: docPlayID, TargetType: TargetDoc, TargetID: docID})

	obs.OnFinished(harness.TurnResult{State: harness.TurnError, LastError: "harness refused"}, "")

	finished := f.trails.eventsFor(TopicRunFinished)
	require.Len(t, finished, 1)
	e := finished[0].Payload.(RunFinishedEvent)
	assert.Equal(t, TrailFailed, e.Outcome)
	assert.Equal(t, "harness refused", e.LastError)
	assert.False(t, e.Stalled, "an error the harness reported is no stall")
	assert.Equal(t, "Roadmap", e.TargetTitle, "a doc run names the doc")
	assert.Empty(t, f.trails.eventsFor(TopicRunStarted), "a run that never reached running has no started event")
}

func TestRun_HarnessNotReady_WritesFinishedEvent(t *testing.T) {
	f := newRunnerFixture()
	f.harness.err = errors.New("not paired")
	_, err := f.runner.Run(ctxAs(starter), ticketRun())
	require.Error(t, err)

	finished := f.trails.eventsFor(TopicRunFinished)
	require.Len(t, finished, 1)
	assert.Equal(t, TrailFailed, finished[0].Payload.(RunFinishedEvent).Outcome)
	frames := f.live.snapshot()
	require.Len(t, frames, 1)
	assert.Equal(t, TrailFailed, frames[0].State)
}

func TestObserver_PublishesLiveFramesOnStateAndActivity(t *testing.T) {
	f := newRunnerFixture()
	trail, obs := driveTurn(t, f, ticketRun())

	obs.OnStarted("sess-1")
	obs.OnActivity(step("Read", "Read main.go"))
	obs.OnSnapshot()
	obs.OnActivity(step("Bash", "Bash go test"))
	obs.OnFinished(harness.TurnResult{State: harness.TurnDone}, "reply-1")

	frames := f.live.snapshot()
	require.Len(t, frames, 5, "starting, running, two activity lines, done; snapshots publish nothing")
	assert.Equal(t, TrailStarting, frames[0].State, "the run shows on its target as soon as its trail exists, before the harness opens the turn")
	frames = frames[1:]
	assert.Equal(t, RunFrame{TrailID: trail.ID, PlayID: fixPlayID, TargetType: TargetTicket, TargetID: ticketID, State: TrailRunning, Activity: nil, StarterID: starter, ProjectID: "proj-1", WorkspaceID: "workspace-1"}, frames[0], "the frame names the run's starter, project and workspace")
	require.NotNil(t, frames[1].Activity)
	assert.Equal(t, ActivityEntry(step("Read", "Read main.go")), *frames[1].Activity, "the frame carries the whole latest step")
	assert.Equal(t, "Bash go test", frames[2].Activity.Summary)
	assert.Equal(t, TrailDone, frames[3].State)
	assert.Equal(t, "Bash go test", frames[3].Activity.Summary, "the latest step rides along with the terminal state")
	require.NotNil(t, frames[3].EndedAt)
}

// Calls made side by side end in any order; an open page draws each step from the frames alone.
func TestObserver_AnEarlierCallEndsLast_ItsFrameCarriesIt(t *testing.T) {
	f := newRunnerFixture()
	_, obs := driveTurn(t, f, ticketRun())
	call := func(id, summary string) harness.Activity {
		return harness.Activity{Kind: harness.ActivityToolCall, CallID: id, Tool: "Bash", Summary: summary}
	}
	ended := call("a", "go test")
	ended.Kind = harness.ActivityToolResult

	obs.OnStarted("sess-1")
	obs.OnActivity(call("a", "go test"))
	obs.OnActivity(call("b", "go vet"))
	obs.OnActivity(ended)
	obs.OnActivity(call("c", "go build"))

	frames := f.live.snapshot()
	last, next := frames[len(frames)-2], frames[len(frames)-1]
	require.NotNil(t, last.Changed)
	assert.Equal(t, ActivityEntry(ended), *last.Changed)
	assert.Equal(t, "b", last.Activity.CallID, "a list row still shows the newest step")
	assert.Nil(t, next.Changed, "told once")
}

func TestObserver_SecondTerminal_IsIgnored(t *testing.T) {
	f := newRunnerFixture()
	_, obs := driveTurn(t, f, ticketRun())

	obs.OnFinished(harness.TurnResult{State: harness.TurnError, LastError: "first"}, "")
	obs.OnFinished(harness.TurnResult{State: harness.TurnDone}, "reply-late")
	obs.OnActivity(step("Bash", "late line"))

	final := f.trails.all()[0]
	assert.Equal(t, TrailFailed, final.State)
	assert.Equal(t, "first", final.LastError)
	assert.Empty(t, final.Activity)
	assert.Len(t, f.trails.eventsFor(TopicRunFinished), 1)
}

func TestRun_PostStartedMessageFails_NotesTheReason(t *testing.T) {
	f := newRunnerFixture()
	f.threads.postErr = errors.New("chat down")

	_, err := f.runner.Run(ctxAs(starter), ticketRun())

	require.Error(t, err)
	assert.Equal(t, []string{"Run failed: post started message: chat down"}, f.threads.noteBodies())
	assert.Len(t, f.trails.eventsFor(TopicRunFinished), 1)
}

// silentHarness accepts the turn and then sends nothing; the returned channel lets a test feed updates.
func silentHarness() (*harnesstest.Client, chan harness.Update) {
	ch := make(chan harness.Update, 16)
	return &harnesstest.Client{StartTurnFn: func(context.Context, harness.Target, string, harness.TurnPrompts) (harness.StartResult, error) {
		return harness.StartResult{SessionID: "sess-1", Updates: ch}, nil
	}}, ch
}

func TestSilence_NoHarnessUpdate_FailsTheRunOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newRunnerFixture()
		client, _ := silentHarness()
		interrupted := make(chan string, 1)
		client.InterruptFn = func(_ context.Context, target harness.Target) error {
			interrupted <- target.SessionID
			return nil
		}
		convs := newHarnessRunner(f, client)

		_, err := f.runner.Run(ctxAs(starter), ticketRun())
		require.NoError(t, err)

		final := <-f.trails.terminal
		synctest.Wait()

		assert.Equal(t, TrailFailed, final.State)
		assert.Equal(t, "no harness update for 15m", final.LastError)
		assert.Equal(t, "sess-1", final.HarnessSessionID, "the harness had accepted before going quiet")
		assert.Equal(t, []string{"Run failed: no harness update for 15m"}, f.threads.noteBodies())
		finished := f.trails.eventsFor(TopicRunFinished)
		require.Len(t, finished, 1)
		assert.True(t, finished[0].Payload.(RunFinishedEvent).Stalled, "the starter's notice says it stalled")
		_, pipelineNotes := convs.snapshot()
		assert.Empty(t, pipelineNotes, "the cancelled pipeline leaves the note to the runner")
		assert.Equal(t, []TrailState{TrailStarting, TrailRunning, TrailFailed}, f.trails.recordedStates(), "the pipeline's later terminal is ignored")
		assert.Equal(t, "sess-1", <-interrupted, "the harness stops the turn the trail gave up on")
		f.runner.mu.Lock()
		assert.Empty(t, f.runner.runs, "the cancelled turn released its live entry")
		f.runner.mu.Unlock()
	})
}

func TestSilence_InterruptFails_StillFailsTheRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newRunnerFixture()
		client, _ := silentHarness()
		client.InterruptFn = func(context.Context, harness.Target) error { return errors.New("computer offline") }
		newHarnessRunner(f, client)

		_, err := f.runner.Run(ctxAs(starter), ticketRun())
		require.NoError(t, err)

		final := <-f.trails.terminal
		synctest.Wait()

		assert.Equal(t, TrailFailed, final.State)
		assert.Equal(t, "no harness update for 15m", final.LastError)
		f.runner.mu.Lock()
		assert.Empty(t, f.runner.runs, "the turn is released even when the harness could not be stopped")
		f.runner.mu.Unlock()
	})
}

func TestSilence_ContinuousActivity_KeepsTheRunAlive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newRunnerFixture()
		client, ch := silentHarness()
		newHarnessRunner(f, client)

		_, err := f.runner.Run(ctxAs(starter), ticketRun())
		require.NoError(t, err)
		go func() {
			for i := 0; i < 4; i++ {
				time.Sleep(HarnessSilenceTimeout / 2)
				ch <- harness.Update{Snapshot: &harness.Snapshot{MessageID: "m-1", Text: "working", Streaming: true}}
				time.Sleep(HarnessSilenceTimeout / 2)
				ch <- harness.Update{Activity: &harness.Activity{Kind: harness.ActivityToolCall, Tool: "Bash", Summary: "step"}}
			}
			ch <- harness.Update{Terminal: &harness.TurnResult{State: harness.TurnDone}}
			close(ch)
		}()

		final := <-f.trails.terminal
		synctest.Wait()

		assert.Equal(t, TrailDone, final.State, "four windows of steady updates never trip the timeout")
		assert.Len(t, final.Activity, 5, "the text streamed before the first step becomes a step of its own, then four tool steps")
		assert.Empty(t, f.threads.noteBodies())
	})
}

func TestStop_Starter_InterruptsTheHarnessAndKeepsTheActivity(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newRunnerFixture()
		client, ch := silentHarness()
		client.InterruptFn = func(context.Context, harness.Target) error {
			ch <- harness.Update{Terminal: &harness.TurnResult{State: harness.TurnInterrupted}}
			close(ch)
			return nil
		}
		convs := newHarnessRunner(f, client)
		trail, err := f.runner.Run(ctxAs(starter), ticketRun())
		require.NoError(t, err)
		ch <- harness.Update{Activity: &harness.Activity{Kind: harness.ActivityToolCall, Tool: "Read", Summary: "Read main.go"}}
		synctest.Wait()

		stopped, err := f.runner.Stop(ctxAs(starter), trail.ID)
		require.NoError(t, err)
		assert.Equal(t, trail.ID, stopped.ID)

		final := <-f.trails.terminal
		synctest.Wait()
		assert.Equal(t, TrailInterrupted, final.State)
		assert.Equal(t, "stopped by login-u-1", final.LastError)
		assert.Equal(t, []string{"Read main.go", "Run stopped by login-u-1."}, summaries(final.Activity), "the stop is the trail's last line")
		assert.Equal(t, ActivityNote, final.Activity[1].Kind)
		assert.Equal(t, []string{"Run stopped by login-u-1."}, f.threads.noteBodies())
		_, pipelineNotes := convs.snapshot()
		assert.Equal(t, []string{"Agent turn interrupted."}, pipelineNotes)
	})
}

func TestStop_HarnessRacesWithDone_EndsInterruptedNotDone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newRunnerFixture()
		client, ch := silentHarness()
		client.InterruptFn = func(context.Context, harness.Target) error {
			// The harness had already finished the turn when the interrupt request landed.
			ch <- harness.Update{Terminal: &harness.TurnResult{State: harness.TurnDone}}
			close(ch)
			return nil
		}
		newHarnessRunner(f, client)
		trail, err := f.runner.Run(ctxAs(starter), ticketRun())
		require.NoError(t, err)
		synctest.Wait()

		_, err = f.runner.Stop(ctxAs(starter), trail.ID)
		require.NoError(t, err)

		final := <-f.trails.terminal
		synctest.Wait()
		assert.Equal(t, TrailInterrupted, final.State, "a stop request never reads as done, even if the harness raced to done")
		assert.Equal(t, "stopped by login-u-1", final.LastError)
	})
}

func TestStop_HarnessReportsErrorAfterStop_KeepsTheHarnessErrorText(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newRunnerFixture()
		client, ch := silentHarness()
		client.InterruptFn = func(context.Context, harness.Target) error {
			ch <- harness.Update{Terminal: &harness.TurnResult{State: harness.TurnError, LastError: "connection reset"}}
			close(ch)
			return nil
		}
		newHarnessRunner(f, client)
		trail, err := f.runner.Run(ctxAs(starter), ticketRun())
		require.NoError(t, err)
		synctest.Wait()

		_, err = f.runner.Stop(ctxAs(starter), trail.ID)
		require.NoError(t, err)

		final := <-f.trails.terminal
		synctest.Wait()
		assert.Equal(t, TrailInterrupted, final.State)
		assert.Equal(t, "connection reset", final.LastError, "the harness's own error text wins over the stop reason")
	})
}

func TestStop_HarnessInterruptFails_ClosesTheTrailHere(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newRunnerFixture()
		client, _ := silentHarness()
		client.InterruptFn = func(context.Context, harness.Target) error { return errors.New("socket gone") }
		convs := newHarnessRunner(f, client)
		trail, err := f.runner.Run(ctxAs(starter), ticketRun())
		require.NoError(t, err)
		synctest.Wait()

		_, err = f.runner.Stop(ctxAs(starter), trail.ID)
		require.NoError(t, err)

		final := <-f.trails.terminal
		synctest.Wait()
		assert.Equal(t, TrailInterrupted, final.State)
		assert.Equal(t, "stopped by login-u-1", final.LastError)
		assert.Equal(t, []string{"Run stopped by login-u-1."}, f.threads.noteBodies())
		_, pipelineNotes := convs.snapshot()
		assert.Empty(t, pipelineNotes, "the cancelled pipeline posts nothing of its own")
		assert.Equal(t, []TrailState{TrailStarting, TrailRunning, TrailRunning, TrailInterrupted}, f.trails.recordedStates())
	})
}

func TestStop_PlaysWriteHolder_ClosesAStuckTrail(t *testing.T) {
	f := newRunnerFixture()
	f.perm.grants["manager"] = []permissions.Action{permissions.PlaysRead, permissions.PlaysWrite, permissions.TicketsRead}
	trail, _ := driveTurn(t, f, ticketRun())

	stopped, err := f.runner.Stop(ctxAs("manager"), trail.ID)
	require.NoError(t, err)

	assert.Equal(t, TrailInterrupted, stopped.State)
	assert.Equal(t, "stopped by login-manager", stopped.LastError)
	assert.Equal(t, []string{"Run stopped by login-manager."}, f.threads.noteBodies())
	assert.Len(t, f.trails.eventsFor(TopicRunFinished), 1)

	_, err = f.runner.Run(ctxAs(starter), ticketRun())
	require.NoError(t, err, "the target is free again")
}

func TestStop_Refusals(t *testing.T) {
	f := newRunnerFixture()
	f.perm.grants["reader"] = []permissions.Action{permissions.PlaysRead, permissions.TicketsRead}
	trail, _ := driveTurn(t, f, ticketRun())

	_, err := f.runner.Stop(ctxAs("reader"), trail.ID)
	assert.ErrorIs(t, err, apperrs.ErrForbidden, "a third user without plays:write is refused")
	_, err = f.runner.Stop(ctxAs(starter), " ")
	assert.ErrorIs(t, err, apperrs.ErrInvalid)
	_, err = f.runner.Stop(ctxAs(starter), "missing")
	assert.ErrorIs(t, err, apperrs.ErrNotFound)

	_, err = f.runner.Stop(ctxAs(starter), trail.ID)
	require.NoError(t, err)
	_, err = f.runner.Stop(ctxAs(starter), trail.ID)
	assert.ErrorIs(t, err, apperrs.ErrConflict, "a finished run cannot be stopped again")
	assert.Len(t, f.threads.noteBodies(), 1)
}

func seedTrail(f *runnerFixture, id string, state TrailState, sessionID string) {
	f.trails.byID[id] = &Trail{ID: id, WorkspaceID: workspaceID, PlayID: fixPlayID, TargetType: TargetTicket, TargetID: ticketID,
		ConversationID: "conv-" + id, StarterID: starter, State: state, StartedAt: fixedNow, HarnessSessionID: sessionID,
		ComputerID: "pc-1", Provider: "codex", Model: "gpt"}
}

func TestResumeRunsAfterRestart_FollowsRunningRunsAndEndsUnstartedOnes(t *testing.T) {
	f := newRunnerFixture()
	seedTrail(f, "tr-running", TrailRunning, "sess-1")
	seedTrail(f, "tr-starting", TrailStarting, "")
	seedTrail(f, "tr-waiting", TrailWaiting, "sess-2")
	seedTrail(f, "tr-done", TrailDone, "sess-3")

	require.NoError(t, f.runner.ResumeRunsAfterRestart(t.Context()))
	<-f.turns.done

	req := f.turns.last()
	assert.True(t, req.Watch, "the turn is followed, never started again")
	assert.Equal(t, "conv-tr-running", req.ConversationID)
	assert.Equal(t, starter, req.ViaUserID)
	assert.Equal(t, &agent.TargetOverride{ComputerID: "pc-1", Provider: "codex", Model: "gpt", ThreadID: "sess-1"}, req.Target)
	assert.Empty(t, req.RequestBody)

	for id, want := range map[string]TrailState{"tr-running": TrailRunning, "tr-starting": TrailInterrupted, "tr-waiting": TrailWaiting, "tr-done": TrailDone} {
		got, err := f.trails.GetTrail(t.Context(), id)
		require.NoError(t, err)
		assert.Equal(t, want, got.State, id)
	}
	unstarted, err := f.trails.GetTrail(t.Context(), "tr-starting")
	require.NoError(t, err)
	assert.Equal(t, "Nexul restarted before the run started", unstarted.LastError)
	assert.ElementsMatch(t, []string{"Nexul restarted; following the run in T3 Code again.", "Nexul restarted before the run started."}, f.threads.noteBodies())

	req.Observer.OnStarted("sess-1")
	req.Observer.OnFinished(harness.TurnResult{State: harness.TurnDone}, "reply-1")
	ended, err := f.trails.GetTrail(t.Context(), "tr-running")
	require.NoError(t, err)
	assert.Equal(t, TrailDone, ended.State, "the followed run ends with the harness's own outcome")
	assert.Equal(t, "reply-1", ended.ReplyMessageID)
	assert.Empty(t, f.trails.eventsFor(TopicRunStarted), "a followed run announces no second start")
	assert.Len(t, f.trails.eventsFor(TopicRunFinished), 2)
}

func TestResumeRunsAfterRestart_NamesTheTargetAsTheStarter(t *testing.T) {
	f := newRunnerFixture()
	f.targets.needActor = true
	seedTrail(f, "tr-starting", TrailStarting, "")

	require.NoError(t, f.runner.ResumeRunsAfterRestart(t.Context()))

	finished := f.trails.eventsFor(TopicRunFinished)
	require.Len(t, finished, 1)
	assert.Equal(t, "NEX-1", finished[0].Payload.(RunFinishedEvent).TargetTitle, "boot has no signed-in actor, so the target is read as the run's starter")
}

func TestResumeRunsAfterRestart_ListFails_ReturnsTheError(t *testing.T) {
	f := newRunnerFixture()
	f.trails.listErr = errors.New("db down")

	assert.ErrorContains(t, f.runner.ResumeRunsAfterRestart(t.Context()), "db down")
}

func TestFollowThread_NewsOnAnEndedRunsThread_ReopensItsTrailAndCatchesUpFromSince(t *testing.T) {
	f := newRunnerFixture()
	seedTrail(f, "tr-failed", TrailFailed, "th-1")
	f.trails.byID["tr-failed"].LastError = "Lost the connection to T3 Code"

	done, ok := f.runner.FollowThread(t.Context(), "conv-tr-failed", "th-1", starter, "pc-1", "run-7")
	require.True(t, ok)
	<-f.turns.done

	req := f.turns.last()
	assert.True(t, req.Watch, "a catch-up sends nothing")
	assert.Equal(t, "run-7", req.Since)
	assert.Equal(t, "conv-tr-failed", req.ConversationID)
	assert.Equal(t, &agent.TargetOverride{ComputerID: "pc-1", Provider: "codex", Model: "gpt", ThreadID: "th-1"}, req.Target)
	reopened, err := f.trails.GetTrail(t.Context(), "tr-failed")
	require.NoError(t, err)
	assert.Equal(t, TrailRunning, reopened.State)
	assert.Nil(t, reopened.EndedAt)
	assert.Empty(t, reopened.LastError)
	assert.Empty(t, f.threads.noteBodies(), "nothing is said until T3 shows the news to be so")
	assert.Empty(t, f.trails.eventsFor(TopicRunResumed))
	req.Observer.OnStarted("th-1")
	assert.Contains(t, f.threads.noteBodies(), followedAgainNote, "the thread says why the run moved again")
	resumed := f.trails.eventsFor(TopicRunResumed)
	require.Len(t, resumed, 1, "its failed notice must not stand while it works again")
	assert.Equal(t, TrailFailed, resumed[0].Payload.(RunResumedEvent).Was)
	assert.Equal(t, "NEX-1", resumed[0].Payload.(RunResumedEvent).TargetTitle)

	req.Observer.OnStarted("th-1")
	req.Observer.OnFinished(harness.TurnResult{State: harness.TurnDone}, "reply-2")
	<-done
	ended, err := f.trails.GetTrail(t.Context(), "tr-failed")
	require.NoError(t, err)
	assert.Equal(t, TrailDone, ended.State, "it ends with the harness's own outcome this time")
	assert.Equal(t, "reply-2", ended.ReplyMessageID)
	assert.Empty(t, f.trails.eventsFor(TopicRunStarted), "a reopened run announces no second start")
}

// News can be older than the end it tells of, or its computer gone again: the failed run used to end as done, or a done one as failed.
func TestFollowThread_NothingRanSince_PutsTheRunBackAsItWas(t *testing.T) {
	for name, result := range map[string]harness.TurnResult{
		"T3 ran nothing since":       {State: harness.TurnError, SessionGone: true},
		"the computer is gone again": {State: harness.TurnError, Unreached: true},
	} {
		t.Run(name, func(t *testing.T) {
			f := newRunnerFixture()
			seedTrail(f, "tr-failed", TrailFailed, "th-1")
			f.trails.byID["tr-failed"].LastError = "Lost the connection to T3 Code"
			done, ok := f.runner.FollowThread(t.Context(), "conv-tr-failed", "th-1", starter, "pc-1", "run-7")
			require.True(t, ok)
			<-f.turns.done
			f.turns.last().Observer.OnFinished(result, "")
			<-done
			got := f.trails.all()[0]
			assert.Equal(t, []any{TrailFailed, "Lost the connection to T3 Code"}, []any{got.State, got.LastError})
			assert.Empty(t, f.trails.eventsFor(TopicRunFinished))
			assert.Empty(t, f.trails.eventsFor(TopicRunResumed), "the inbox still says it failed")
		})
	}
}

func TestComputerBack_FollowsTheRunGivenUpOnUnlessItsTicketMovedOn(t *testing.T) {
	tests := []struct {
		name  string
		again TrailState
		want  TrailState
	}{
		{"started again elsewhere and done", TrailDone, TrailStarting},
		{"started again elsewhere and going", TrailRunning, TrailFailed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := heldFixture(t)
			seedTrail(f, "tr-1", TrailFailed, "th-1")
			seedTrail(f, "tr-again", tt.again, "th-2")
			f.runner.noteAway(f.trails.byID["tr-1"])
			f.runner.ComputerBack(t.Context(), "pc-1")
			got, err := f.trails.GetTrail(t.Context(), "tr-1")
			require.NoError(t, err)
			assert.Equal(t, tt.want, got.State)
		})
	}
}

func TestFollowThread_NamesTheTargetAsTheStarter(t *testing.T) {
	f := newRunnerFixture()
	f.targets.needActor = true
	seedTrail(f, "tr-done", TrailDone, "th-1")

	done, ok := f.runner.FollowThread(t.Context(), "conv-tr-done", "th-1", starter, "pc-1", "run-7")
	require.True(t, ok)
	<-f.turns.done
	f.turns.last().Observer.OnFinished(harness.TurnResult{State: harness.TurnDone}, "reply-2")
	<-done

	finished := f.trails.eventsFor(TopicRunFinished)
	require.Len(t, finished, 1)
	assert.Equal(t, "NEX-1", finished[0].Payload.(RunFinishedEvent).TargetTitle, "thread news has no signed-in actor, so the target is read as the run's starter")
	assert.Empty(t, f.trails.eventsFor(TopicRunResumed), "a finished notice has nothing to take back")
}

func TestFollowThread_RunsUnreadable_LeavesItToAPlainTurn(t *testing.T) {
	f := newRunnerFixture()
	f.trails.latestErr = errors.New("db down")

	_, ok := f.runner.FollowThread(t.Context(), "conv-1", "th-1", starter, "pc-1", "run-7")

	assert.False(t, ok)
}

func TestFollowThread_NotThisRunsToFollow_LeavesItToAPlainTurn(t *testing.T) {
	tests := []struct {
		name                         string
		state                        TrailState
		thread, user, computer, conv string
	}{
		{"a run still going", TrailRunning, "th-1", starter, "pc-1", "conv-tr-1"},
		{"a run on another thread", TrailDone, "th-2", starter, "pc-1", "conv-tr-1"},
		{"someone else's run", TrailDone, "th-1", "u-other", "pc-1", "conv-tr-1"},
		{"a run on another computer", TrailDone, "th-1", starter, "pc-2", "conv-tr-1"},
		{"a conversation no run used", TrailDone, "th-1", starter, "pc-1", "conv-none"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newRunnerFixture()
			seedTrail(f, "tr-1", tt.state, "th-1")

			_, ok := f.runner.FollowThread(t.Context(), tt.conv, tt.thread, tt.user, tt.computer, "run-7")

			assert.False(t, ok)
			assert.Empty(t, f.turns.done)
			got, err := f.trails.GetTrail(t.Context(), "tr-1")
			require.NoError(t, err)
			assert.Equal(t, tt.state, got.State, "the trail is left as it was")
		})
	}
}

// A closed tab or a sleeping phone ends the request right after its first trail write; what that write began still completes.
func TestRunner_RequestEndsAfterTheTrailIsWritten_TheRunGoesOnOrEnds(t *testing.T) {
	asked := func(f *runnerFixture) {
		seedTrail(f, "tr-1", TrailWaiting, "th-1")
		f.trails.byID["tr-1"].Question = &TrailQuestion{Question: askedQuestion(), AskedAt: fixedNow}
	}
	cut := func(f *runnerFixture, ctx context.Context) context.Context {
		ctx, cancel := context.WithCancel(ctx)
		f.trails.afterWrite = cancel
		return ctx
	}

	t.Run("a pressed run starts its turn", func(t *testing.T) {
		f := heldFixture(t)
		trail, err := f.runner.Run(cut(f, ctxAs(starter)), ticketRun())
		require.NoError(t, err)
		<-f.turns.done
		assert.Len(t, f.threads.snapshot(), 1, "the thread says who started it")
		assert.Equal(t, trail.ConversationID, f.turns.last().ConversationID)
	})
	t.Run("a pressed run that cannot start ends", func(t *testing.T) {
		f := newRunnerFixture()
		f.threads.postErr = errors.New("db down")
		_, err := f.runner.Run(cut(f, ctxAs(starter)), ticketRun())
		require.ErrorContains(t, err, "db down")
		assert.Equal(t, TrailFailed, f.trails.all()[0].State)
		f.threads.postErr = nil
		_, err = f.runner.Run(ctxAs(starter), ticketRun())
		require.NoError(t, err, "the ticket is free again")
	})
	t.Run("an answer reaches the thread and keeps its record", func(t *testing.T) {
		f := heldFixture(t)
		asked(f)
		_, err := f.runner.Answer(identitytest.OwnDevice(cut(f, onDevice(starter))), "tr-1", "", yesAnswer())
		require.NoError(t, err)
		<-f.turns.done
		got, err := f.trails.GetTrail(t.Context(), "tr-1")
		require.NoError(t, err)
		assert.NotNil(t, got.Question.Answer)
		assert.Len(t, f.threads.snapshot(), 1)
	})
	t.Run("a stop says it ended the run", func(t *testing.T) {
		f := newRunnerFixture()
		asked(f)
		_, err := f.runner.Stop(cut(f, ctxAs(starter)), "tr-1")
		require.NoError(t, err)
		got, err := f.trails.GetTrail(t.Context(), "tr-1")
		require.NoError(t, err)
		assert.Equal(t, "stopped by login-"+starter, got.LastError)
		assert.Len(t, f.trails.eventsFor(TopicRunFinished), 1, "the queue hears the ticket is free")
	})
	t.Run("a continue whose thread is gone starts the play again", func(t *testing.T) {
		f := newRunnerFixture()
		seedTrail(f, "tr-1", TrailFailed, "th-1")
		ctx := cut(f, ctxAs(starter))
		out := make(chan continued, 1)
		go func() {
			trail, err := f.runner.Continue(ctx, "tr-1", "Keep two threads.", ViaWeb)
			out <- continued{trail, err}
		}()
		<-f.turns.done
		f.turns.last().Observer.OnFinished(harness.TurnResult{State: harness.TurnError, SessionGone: true}, "")
		got := <-out
		require.NoError(t, got.err)
		assert.NotEqual(t, "tr-1", got.trail.ID)
	})
}

// Thread news reads the ticket's newest run idle, then someone moves the ticket on before the follow takes the run up.
func TestFollowThread_TheTicketMovedOnSinceItWasRead_LeavesItAsItIs(t *testing.T) {
	asked := func(f *runnerFixture) {
		f.trails.byID["tr-1"].State = TrailWaiting
		f.trails.byID["tr-1"].Question = &TrailQuestion{Question: askedQuestion(), AskedAt: fixedNow}
	}
	tests := []struct {
		name    string
		arrange func(f *runnerFixture)
		move    func(f *runnerFixture) error
		want    TrailState
		turns   int
	}{
		{"another run was pressed", func(*runnerFixture) {}, func(f *runnerFixture) error { _, err := f.runner.Run(ctxAs(starter), ticketRun()); return err }, TrailDone, 1},
		{"its question was answered", asked, func(f *runnerFixture) error {
			_, err := f.runner.Answer(identitytest.OwnDevice(onDevice(starter)), "tr-1", "", yesAnswer())
			return err
		}, TrailStarting, 1},
		{"it was stopped", asked, func(f *runnerFixture) error { _, err := f.runner.Stop(ctxAs(starter), "tr-1"); return err }, TrailInterrupted, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := heldFixture(t)
			seedTrail(f, "tr-1", TrailDone, "th-1")
			tt.arrange(f)
			f.targets.onTicket = func() { require.NoError(t, tt.move(f)) }

			done, ok := f.runner.FollowThread(t.Context(), "conv-tr-1", "th-1", starter, "pc-1", "run-7")
			require.True(t, ok, "no plain turn follows the thread beside whoever has the ticket now")

			got, err := f.trails.GetTrail(t.Context(), "tr-1")
			require.NoError(t, err)
			require.Equal(t, tt.want, got.State)
			require.NotContains(t, f.threads.noteBodies(), followedAgainNote)
			for range tt.turns {
				<-f.turns.done
			}
			<-done
			assert.Empty(t, f.turns.done, "one turn at most works on the ticket")
		})
	}
}

// A Stop that lands between a run's row and its turn waits for the turn and stops that, rather than closing a run its turn then reopens.
func TestStop_WhileTheRunIsStarting_StopsItsTurn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := heldFixture(t)
		stopped := make(chan error, 1)
		f.trails.afterWrite = func() {
			id := f.trails.all()[0].ID
			go func() {
				_, err := f.runner.Stop(ctxAs(starter), id)
				stopped <- err
			}()
			synctest.Wait()
		}
		trail, err := f.runner.Run(ctxAs(starter), ticketRun())
		require.NoError(t, err)
		require.NoError(t, <-stopped)
		<-f.turns.done
		obs := f.turns.last().Observer
		obs.OnStarted("th-1")
		obs.OnFinished(harness.TurnResult{State: harness.TurnDone}, "")

		got, err := f.trails.GetTrail(t.Context(), trail.ID)
		require.NoError(t, err)
		assert.Equal(t, TrailInterrupted, got.State)
		assert.Equal(t, []string{trail.ConversationID}, f.turns.interrupted, "the agent heard it")
		assert.Len(t, f.trails.eventsFor(TopicRunFinished), 1)
		f.turns.releaseAll()
		synctest.Wait()
	})
}

// The harness took the run's prompt and the server restarts before the harness answered.
func TestResumeRunsAfterRestart_WhileARunWasOpening_FollowsTheAgentItMayHaveStarted(t *testing.T) {
	sent, watched := make(chan harness.Target, 1), make(chan harness.Target, 1)
	restart := func(t *testing.T, watch func(harness.Target) (harness.StartResult, error)) (*runnerFixture, *threadConvs, *Trail) {
		f := newRunnerFixture()
		convs := &threadConvs{agentConvs: &agentConvs{ticketID: ticketID}, thread: "th-earlier"}
		client := &harnesstest.Client{
			StartTurnFn: func(_ context.Context, tgt harness.Target, _ string, _ harness.TurnPrompts) (harness.StartResult, error) {
				tgt.Opening("th-new")
				sent <- tgt
				<-t.Context().Done()
				return harness.StartResult{}, t.Context().Err()
			},
			WatchFn: func(_ context.Context, tgt harness.Target) (harness.StartResult, error) {
				watched <- tgt
				return watch(tgt)
			},
		}
		f.runner.turns = agent.NewService(agent.Config{Conversations: convs, Targets: agentTargets{}, Harnesses: harnesstest.Registry(client), Tickets: agentTickets{}, Live: agentLive{}})
		trail, err := f.runner.Run(ctxAs(starter), ticketRun())
		require.NoError(t, err)
		prompt := <-sent

		next := NewRunner(RunnerConfig{Plays: f.plays, Trails: f.trails, Perm: f.perm, Targets: f.targets, Docs: f.locks, Rounds: f.rounds,
			Projects: f.runner.projects, Harness: f.harness, Memories: f.mems, Threads: f.threads, Turns: f.runner.turns, Live: f.live, Users: fakeUsers{}})
		require.NoError(t, next.ResumeRunsAfterRestart(t.Context()))
		ended := <-f.trails.terminal
		require.Len(t, watched, 1, "nobody looked for the agent before the run ended %s: %s", ended.State, ended.LastError)
		follow := <-watched
		assert.Equal(t, "th-new", follow.SessionID)
		assert.Equal(t, prompt.TurnID, follow.TurnID, "the turn is looked for by the id it was sent under")
		assert.Equal(t, trail.ID, follow.TurnID)
		return f, convs, f.trails.all()[0]
	}

	t.Run("the agent is at work", func(t *testing.T) {
		f, convs, got := restart(t, func(harness.Target) (harness.StartResult, error) {
			ch := make(chan harness.Update, 1)
			ch <- harness.Update{Terminal: &harness.TurnResult{State: harness.TurnDone}}
			close(ch)
			return harness.StartResult{SessionID: "th-new", Updates: ch}, nil
		})
		assert.Equal(t, TrailDone, got.State)
		assert.Len(t, f.trails.eventsFor(TopicRunStarted), 1, "nobody had heard it start")
		assert.Equal(t, "th-new", convs.thread)
	})
	t.Run("the prompt never got there", func(t *testing.T) {
		_, _, got := restart(t, func(harness.Target) (harness.StartResult, error) {
			return harness.StartResult{}, harness.ErrSessionGone
		})
		assert.Equal(t, TrailInterrupted, got.State)
		assert.Equal(t, restartedUnstarted, got.LastError)
		assert.Empty(t, got.HarnessSessionID, "there is nothing to continue")
	})
	t.Run("its computer cannot be reached", func(t *testing.T) {
		_, convs, got := restart(t, func(harness.Target) (harness.StartResult, error) {
			return harness.StartResult{}, errors.New("no route")
		})
		assert.Equal(t, TrailFailed, got.State)
		assert.Equal(t, "th-new", got.HarnessSessionID, "the agent may be at work there")
		assert.Equal(t, "th-new", convs.thread, "so news on its thread finds the run again")
	})
}

// A stopping server closes every runner first, which is the only way to T3 Code, so each open turn loses its connection.
// None of them failed: the agents work on, and the next boot follows each by the id its prompt went out under.
func TestShutdown_TurnsItCuts_AreFollowedByTheNextBoot(t *testing.T) {
	lost := errors.New("T3 connection lost")
	begin := map[string]struct {
		state  TrailState
		start  func(f *runnerFixture) error
		thread string
		// newest is a turn that may carry on another one there: an answer T3 takes as its own.
		newest bool
	}{
		"a first turn opening": {"", func(f *runnerFixture) error { _, err := f.runner.Run(ctxAs(starter), ticketRun()); return err }, "th-new", false},
		"a continue opening": {TrailDone, func(f *runnerFixture) error {
			_, err := f.runner.Continue(ctxAs(starter), "tr-1", "One more thing.", ViaWeb)
			return err
		}, "th-own", false},
		"an answer opening": {TrailWaiting, func(f *runnerFixture) error {
			_, err := f.runner.Answer(identitytest.OwnDevice(onDevice(starter)), "tr-1", "", yesAnswer())
			return err
		}, "th-own", true},
	}
	for name, tt := range begin {
		t.Run(name, func(t *testing.T) {
			f := newRunnerFixture()
			if tt.state != "" {
				seedTrail(f, "tr-1", tt.state, "th-own")
			}
			if tt.state == TrailWaiting {
				f.trails.byID["tr-1"].Question = &TrailQuestion{Question: askedQuestion(), AskedAt: fixedNow}
			}
			convs := &threadConvs{agentConvs: &agentConvs{ticketID: ticketID}}
			shutdown := make(chan struct{})
			sent, watched := make(chan harness.Target, 1), make(chan harness.Target, 1)
			client := &harnesstest.Client{
				StartTurnFn: func(_ context.Context, tgt harness.Target, _ string, _ harness.TurnPrompts) (harness.StartResult, error) {
					tgt.Opening(cmp.Or(tgt.SessionID, "th-new"))
					close(shutdown)
					sent <- tgt
					return harness.StartResult{}, lost
				},
				WatchFn: func(_ context.Context, tgt harness.Target) (harness.StartResult, error) {
					watched <- tgt
					ch := make(chan harness.Update, 1)
					ch <- harness.Update{Terminal: &harness.TurnResult{State: harness.TurnDone}}
					close(ch)
					return harness.StartResult{SessionID: tgt.SessionID, Updates: ch}, nil
				},
			}
			service := func(shutdown <-chan struct{}) *agent.Service {
				return agent.NewService(agent.Config{Conversations: convs, Targets: agentTargets{}, Harnesses: harnesstest.Registry(client), Tickets: agentTickets{}, Live: agentLive{}, Shutdown: shutdown})
			}
			f.runner.turns, f.runner.shutdown = service(shutdown), shutdown
			require.NoError(t, tt.start(f))
			prompt := <-sent
			require.Eventually(t, func() bool { return f.runner.run(f.trails.all()[0].ID) == nil }, 5*time.Second, time.Millisecond)

			cut := f.trails.all()[0]
			assert.Equal(t, TrailStarting, cut.State, "nothing about it failed")
			assert.Equal(t, tt.thread, cut.HarnessSessionID)
			assert.Empty(t, f.trails.eventsFor(TopicRunFinished))
			assert.Empty(t, convs.notes, "and the thread is told nothing false")

			next := NewRunner(RunnerConfig{Plays: f.plays, Trails: f.trails, Perm: f.perm, Targets: f.targets, Docs: f.locks, Rounds: f.rounds,
				Projects: f.runner.projects, Harness: f.harness, Memories: f.mems, Threads: f.threads, Turns: service(nil), Live: f.live, Users: fakeUsers{}})
			require.NoError(t, next.ResumeRunsAfterRestart(t.Context()))
			assert.Equal(t, TrailDone, (<-f.trails.terminal).State)
			follow := <-watched
			assert.Equal(t, prompt.TurnID, follow.TurnID)
			assert.Equal(t, tt.thread, follow.SessionID)
			assert.Equal(t, !tt.newest, follow.OnlyTurn)
			wantStarted := 0
			if tt.state == "" {
				wantStarted = 1
			}
			assert.Len(t, f.trails.eventsFor(TopicRunStarted), wantStarted)
		})
	}
}

// The thread is recorded before the prompt goes out and once more as the harness answers, on the run and its conversation.
func TestRun_OpenedThroughThePipeline_KeepsItsThread(t *testing.T) {
	f := newRunnerFixture()
	convs := &threadConvs{agentConvs: &agentConvs{ticketID: ticketID}, thread: "th-earlier"}
	client := &harnesstest.Client{StartTurnFn: func(_ context.Context, tgt harness.Target, _ string, _ harness.TurnPrompts) (harness.StartResult, error) {
		tgt.Opening("th-new")
		ch := make(chan harness.Update, 1)
		ch <- harness.Update{Terminal: &harness.TurnResult{State: harness.TurnDone}}
		close(ch)
		return harness.StartResult{SessionID: "th-new", TurnID: "msg-1", Updates: ch}, nil
	}}
	f.runner.turns = agent.NewService(agent.Config{Conversations: convs, Targets: agentTargets{}, Harnesses: harnesstest.Registry(client), Tickets: agentTickets{}, Live: agentLive{}})
	_, err := f.runner.Run(ctxAs(starter), ticketRun())
	require.NoError(t, err)
	assert.Equal(t, "th-new", (<-f.trails.terminal).HarnessSessionID)
	assert.Equal(t, "th-new", convs.thread)
}

func TestShutdown_AnOpenTurnThatLosesItsHarness_StaysRunning(t *testing.T) {
	f := newRunnerFixture()
	shutdown := make(chan struct{})
	f.runner.shutdown = shutdown
	trail, obs := driveTurn(t, f, ticketRun())
	obs.OnStarted("th-1")
	close(shutdown)
	obs.OnFinished(harness.TurnResult{State: harness.TurnError, LastError: "Lost the connection to T3 Code"}, "")
	got, err := f.trails.GetTrail(t.Context(), trail.ID)
	require.NoError(t, err)
	assert.Equal(t, TrailRunning, got.State)

	f.targets.tickets["t-2"] = TicketTarget{ProjectID: projectID, Key: "NEX-3", Stage: StageProgress}
	in := ticketRun()
	in.TargetID = "t-2"
	done, end := driveTurn(t, f, in)
	end.OnStarted("th-2")
	end.OnFinished(harness.TurnResult{State: harness.TurnDone}, "reply-1")
	got, err = f.trails.GetTrail(t.Context(), done.ID)
	require.NoError(t, err)
	assert.Equal(t, TrailDone, got.State, "a real end is still written")
}

// A silent run's stop is sent to a T3 Code that hangs. Whoever looks at the run meanwhile waits for nothing.
func TestContinue_WhileASilentRunsStopHangs_DoesNotHoldUpThePersonsOtherTickets(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := heldFixture(t)
		f.runner.silence = time.Minute
		hung := make(chan struct{})
		f.runner.turns = &hangingTurns{fakeTurns: f.turns, interrupt: hung}
		trail, obs := driveTurn(t, f, ticketRun())
		obs.OnStarted("th-1")
		time.Sleep(time.Minute)
		synctest.Wait()

		go func() { _, _ = f.runner.Continue(ctxAs(starter), trail.ID, "Go on.", ViaWeb) }() //nolint:errcheck // only what it holds meanwhile matters
		synctest.Wait()
		pressed := time.Now()
		f.targets.tickets["t-2"] = TicketTarget{ProjectID: projectID, Key: "NEX-3", Stage: StageProgress}
		in := ticketRun()
		in.TargetID = "t-2"
		_, err := f.runner.Run(ctxAs(starter), in)
		require.NoError(t, err)
		assert.Zero(t, time.Since(pressed))
		close(hung)
		f.turns.releaseAll()
		synctest.Wait()
		time.Sleep(continueWait)
	})
}

type hangingTurns struct {
	*fakeTurns
	interrupt chan struct{}
}

func (h *hangingTurns) Interrupt(ctx context.Context, conversationID string) error {
	select {
	case <-h.interrupt:
	case <-ctx.Done():
	}
	return h.fakeTurns.Interrupt(ctx, conversationID)
}

// A Stop while the harness starts the agent ends the run at once, and the server may stop before that agent is found: the
// run keeps the thread, and the next boot stops the agent by the id its prompt went out under.
func TestStop_WhileOpening_IsFinishedByTheNextBoot(t *testing.T) {
	f := newRunnerFixture()
	convs := &threadConvs{agentConvs: &agentConvs{ticketID: ticketID}}
	sent, takenBack := make(chan harness.Target, 1), make(chan harness.Target, 2)
	client := &harnesstest.Client{
		StartTurnFn: func(ctx context.Context, tgt harness.Target, _ string, _ harness.TurnPrompts) (harness.StartResult, error) {
			tgt.Opening("th-new")
			sent <- tgt
			<-ctx.Done()
			return harness.StartResult{}, &harness.UnansweredError{Err: ctx.Err()}
		},
		TakeBackFn: func(ctx context.Context, tgt harness.Target) (string, error) {
			takenBack <- tgt
			return "", errors.New("T3 connection lost")
		},
	}
	f.runner.turns = agent.NewService(agent.Config{Conversations: convs, Targets: agentTargets{}, Harnesses: harnesstest.Registry(client), Tickets: agentTickets{}, Live: agentLive{}})
	trail, err := f.runner.Run(ctxAs(starter), ticketRun())
	require.NoError(t, err)
	prompt := <-sent
	_, err = f.runner.Stop(ctxAs(starter), trail.ID)
	require.NoError(t, err)
	ended := <-f.trails.terminal
	assert.Equal(t, []any{TrailInterrupted, "th-new"}, []any{ended.State, ended.HarnessSessionID})
	assert.Equal(t, prompt.TurnID, (<-takenBack).TurnID)

	require.NoError(t, f.runner.ResumeRunsAfterRestart(t.Context()))
	again := <-takenBack
	assert.Equal(t, []string{"th-new", prompt.TurnID}, []string{again.SessionID, again.TurnID})
}

func TestResumeRunsAfterRestart_TakesUpOnlyTheStopsTheRestartMayHaveCut(t *testing.T) {
	f := newRunnerFixture()
	stopped := func(id string, ago time.Duration, change func(*Trail)) {
		seedTrail(f, id, TrailInterrupted, "th-"+id)
		at := fixedNow.Add(-ago)
		f.trails.byID[id].EndedAt, f.trails.byID[id].Worktree = &at, true
		change(f.trails.byID[id])
	}
	continued := fixedNow.Add(-2 * time.Minute)
	stopped("first", time.Minute, func(*Trail) {})
	stopped("continued", time.Minute, func(tr *Trail) {
		tr.Activity = []ActivityEntry{{Kind: harness.ActivityUserMessage, At: continued}}
	})
	stopped("answered", time.Minute, func(tr *Trail) {
		tr.Question = &TrailQuestion{Question: askedQuestion(), Answer: &harness.QuestionAnswer{}, AskedAt: fixedNow}
	})
	stopped("yesterday", 24*time.Hour, func(*Trail) {})
	went := func(state TrailState, on time.Time, notes ...ActivityEntry) func(*Trail) {
		return func(tr *Trail) {
			tr.State, tr.Activity = state, append(notes, ActivityEntry{Kind: harness.ActivityUserMessage, At: on})
		}
	}
	byHand := ActivityEntry{Kind: ActivityNote, Summary: "Run stopped by alice.", At: fixedNow.Add(-25 * time.Hour)}
	stopped("stopped-and-went-on", time.Minute, went(TrailDone, continued, byHand))
	unanswered := ActivityEntry{Kind: ActivityNote, Summary: "Run " + unansweredReason + ".", At: byHand.At}
	stopped("unanswered-and-went-on", time.Minute, went(TrailDone, continued, unanswered))
	stopped("failed-and-went-on", time.Minute, went(TrailDone, continued))
	stopped("went-on-yesterday", time.Minute, went(TrailDone, fixedNow.Add(-24*time.Hour), byHand))

	require.NoError(t, f.runner.ResumeRunsAfterRestart(t.Context()))
	got := map[string]bool{}
	for _, req := range f.turns.takenBack {
		got[req.TurnID] = req.Target.Worktree
	}
	answered, _ := f.trails.byID["answered"].promptID()
	assert.Equal(t, map[string]bool{"first": true, "continued-" + strconv.FormatInt(continued.UnixNano(), 36): false, answered: false, "stopped-and-went-on": true, "unanswered-and-went-on": true}, got,
		"only a first turn may still wait for its worktree")
}
