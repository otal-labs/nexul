package plays

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/agent"
	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/harness/harnesstest"
	"github.com/otal-labs/nexul/internal/pairing"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
)

// awayTargets is a computer that goes offline between the check before the turn and the turn.
type awayTargets struct{ agentTargets }

func (awayTargets) ResolveTargetOverride(context.Context, string, string, string, string, string, []harness.OptionSetting) (*pairing.ResolvedTarget, error) {
	return nil, &pairing.NotConfiguredError{Reason: pairing.ReasonOffline, Computer: "laptop"}
}

func (a awayTargets) ResolveConfirmedTarget(ctx context.Context, _ string, _ pairing.ResolvedTarget) (*pairing.ResolvedTarget, error) {
	return a.ResolveTargetOverride(ctx, "", "", "", "", "", nil)
}

// keptAnswer is a run waiting with its answer on it, whose turn has closed.
func keptAnswer(f *runnerFixture) *Trail {
	seedTrail(f, "tr-1", TrailWaiting, "th-1")
	yes := yesAnswer()
	f.trails.byID["tr-1"].Question = &TrailQuestion{Question: askedQuestion(), AskedAt: fixedNow, Answer: &yes}
	return f.trails.all()[0]
}

// A teammate's typed answer that had to wait goes on as theirs: whoever sends it later, the agent reads it fenced.
func TestGoOn_ATeammatesTypedAnswer_IsStillFenced(t *testing.T) {
	f := heldFixture(t)
	tr := keptAnswer(f)
	words := typedAnswer("use the other API")
	tr.Question.Answer, tr.Question.AnswererID = &words, teammate
	f.trails.byID["tr-1"].Question = tr.Question

	f.runner.goOn(t.Context(), &queuePass{now: fixedNow}, tr)

	<-f.turns.done
	req := f.turns.last()
	assert.Contains(t, req.RequestBody, "@login-u-2 is a teammate who did not start this run and typed this answer")
	assert.Equal(t, teammate, req.From)
	assert.Equal(t, teammate, f.trails.all()[0].Question.AnswererID)
}

func assertStillKept(t *testing.T, f *runnerFixture) {
	t.Helper()
	got := f.trails.all()[0]
	assert.Equal(t, []any{TrailWaiting, "th-1"}, []any{got.State, got.HarnessSessionID})
	assert.NotNil(t, got.Question.Answer, "nobody is asked again")
}

func TestGoOn_ItsComputerIsAway_KeepsTheAnswerForAnotherTry(t *testing.T) {
	t.Run("before the turn", func(t *testing.T) {
		f := newRunnerFixture()
		tr := keptAnswer(f)
		tr.HarnessProjectID = "proj-t3"
		f.trails.byID["tr-1"].HarnessProjectID = "proj-t3"
		f.harness.err = &HarnessRefusal{Reason: "offline", Computer: "laptop", Err: errors.New("laptop is offline.")}
		pass := &queuePass{now: fixedNow}
		f.runner.goOn(t.Context(), pass, tr)
		assert.Equal(t, fixedNow.Add(heldRetry), pass.next)
		assert.Empty(t, f.threads.noteBodies(), "right after a boot it may only have to reconnect")
		for range 2 {
			f.runner.goOn(t.Context(), &queuePass{now: fixedNow.Add(heldRetry)}, f.trails.all()[0])
		}
		assert.Equal(t, []string{"The run goes on with this answer once laptop can take it: laptop is offline."}, f.threads.noteBodies(), "said once")
		assert.Equal(t, "laptop", f.trails.all()[0].Question.WaitsFor)
		assert.Empty(t, f.turns.reqs)
		assertStillKept(t, f)
	})
	t.Run("as the turn starts", func(t *testing.T) {
		f := newRunnerFixture()
		tr := keptAnswer(f)
		f.runner.turns = agent.NewService(agent.Config{Conversations: &threadConvs{agentConvs: &agentConvs{ticketID: ticketID}, thread: "th-1"}, Targets: awayTargets{},
			Harnesses: harnesstest.Registry(&harnesstest.Client{}), Tickets: agentTickets{}, Live: agentLive{}})
		f.runner.goOn(t.Context(), &queuePass{now: fixedNow}, tr)
		require.Eventually(t, func() bool { return f.runner.run("tr-1") == nil }, 5*time.Second, time.Millisecond)
		assertStillKept(t, f)
	})
}

// Nexul restarted as the answer was on its way, and the harness never got it.
func TestResumeRunsAfterRestart_AnswerNeverArrived_KeepsIt(t *testing.T) {
	f := newRunnerFixture()
	keptAnswer(f)
	f.trails.byID["tr-1"].State = TrailStarting
	require.NoError(t, f.runner.ResumeRunsAfterRestart(t.Context()))
	<-f.turns.done
	f.turns.last().Observer.OnFinished(harness.TurnResult{State: harness.TurnError, SessionGone: true}, "")
	assertStillKept(t, f)
}

// Stop reached the harness, which has yet to say the turn is over, as an answer comes.
func TestAnswer_WhileTheRunIsBeingStopped_IsRefused(t *testing.T) {
	f := heldFixture(t)
	_, obs := driveTurn(t, f, ticketRun())
	obs.OnStarted("th-1")
	obs.OnQuestion(askedQuestion())
	id := f.trails.all()[0].ID
	_, err := f.runner.Stop(ctxAs(starter), id)
	require.NoError(t, err)
	_, err = f.runner.Answer(identitytest.OwnDevice(onDevice(starter)), id, "", yesAnswer())
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Empty(t, f.turns.answered)
}

// The process that was stopping it is gone, and its row still waits: an answer would set it going again.
func TestAnswer_ParkedRunWhoseStopWasCut_IsRefusedAndStartsNoTurn(t *testing.T) {
	f := heldFixture(t)
	seedTrail(f, "tr-1", TrailWaiting, "th-1")
	f.trails.byID["tr-1"].Question = &TrailQuestion{Question: askedQuestion(), AskedAt: fixedNow}
	f.trails.byID["tr-1"].LastError = "stopped by alice"
	_, err := f.runner.Answer(identitytest.OwnDevice(onDevice(starter)), "tr-1", "", yesAnswer())
	require.ErrorIs(t, err, errBeingStopped)
	assert.Equal(t, TrailWaiting, f.trails.byID["tr-1"].State)
	assert.Empty(t, f.turns.reqs)
}

// T3 Code has the answer when Nexul restarts, and the computer is away past the boot's wait: it is asked for that answer's
// turn before the answer goes out again.
func TestGoOn_AnswerTheHarnessMayHave_IsLookedForFirst(t *testing.T) {
	f := newRunnerFixture()
	keptAnswer(f)
	f.trails.byID["tr-1"].State = TrailStarting
	turn := func(result harness.TurnResult) agent.TurnRequest {
		t.Helper()
		<-f.turns.done
		req := f.turns.last()
		req.Observer.OnFinished(result, "")
		return req
	}
	require.NoError(t, f.runner.ResumeRunsAfterRestart(t.Context()))
	turn(harness.TurnResult{State: harness.TurnError, Unreached: true})
	assertStillKept(t, f)

	f.runner.goOn(t.Context(), &queuePass{now: fixedNow}, f.trails.all()[0])
	looked := turn(harness.TurnResult{State: harness.TurnError, SessionGone: true})
	assert.True(t, looked.Watch, "asked for, not sent")
	assertStillKept(t, f)

	f.runner.goOn(t.Context(), &queuePass{now: fixedNow}, f.trails.all()[0])
	sent := turn(harness.TurnResult{State: harness.TurnDone})
	assert.False(t, sent.Watch, "it never got there")
	assert.Equal(t, looked.TurnID, sent.TurnID)
	assert.Equal(t, TrailDone, f.trails.all()[0].State)
}

// The computer turns out offline just as a Stop lands: the Stop wins, or the answer would go out later after all.
func TestStop_AsTheAnswersComputerGoesAway_EndsTheRun(t *testing.T) {
	f := heldFixture(t)
	tr := keptAnswer(f)
	f.runner.goOn(t.Context(), &queuePass{now: fixedNow}, tr)
	<-f.turns.done
	_, err := f.runner.Stop(ctxAs(starter), "tr-1")
	require.NoError(t, err)
	f.turns.last().Observer.OnFinished(harness.TurnResult{State: harness.TurnError, Unreached: true}, "")
	assert.Equal(t, TrailInterrupted, f.trails.all()[0].State)
}

// Whoever answered has done their part: a run whose computer stays away is reminded of once, and waits on for days.
func TestChaseQuestions_AnswerWaitsForItsComputer_RemindsOnceAndNeverStops(t *testing.T) {
	f := newRunnerFixture()
	keptAnswer(f)
	f.runner.booted = fixedNow.Add(-heldRetry)
	since := fixedNow.Add(-63 * time.Hour)
	q := f.trails.byID["tr-1"].Question
	q.AskedAt, q.WaitsFor, q.WaitsSince = fixedNow.Add(-66*time.Hour), "laptop", &since
	for range 2 {
		wait, err := f.runner.chaseQuestions(t.Context())
		require.NoError(t, err)
		assert.Positive(t, wait, "nothing is due")
	}
	reminders := f.trails.eventsFor(TopicRunWaiting)
	require.Len(t, reminders, 1)
	assert.Equal(t, "laptop", reminders[0].Payload.(RunWaitingEvent).WaitsFor)
	assertStillKept(t, f)
}

func TestChaseQuestions_RightAfterABoot_GivesTheComputerTimeToReconnect(t *testing.T) {
	f := newRunnerFixture()
	keptAnswer(f)
	since := fixedNow.Add(-63 * time.Hour)
	f.trails.byID["tr-1"].Question.WaitsFor, f.trails.byID["tr-1"].Question.WaitsSince = "laptop", &since
	wait, err := f.runner.chaseQuestions(t.Context())
	require.NoError(t, err)
	assert.Equal(t, heldRetry, wait)
	assert.Empty(t, f.trails.eventsFor(TopicRunWaiting))
}

// Nexul restarted before T3 Code had the answer, and T3 asks the same question again: it gets the answer, not the person.
func TestOnQuestion_AskedAgainWhatWasAnswered_SendsTheKeptAnswer(t *testing.T) {
	f := heldFixture(t)
	keptAnswer(f)
	f.trails.byID["tr-1"].State = TrailStarting
	require.NoError(t, f.runner.ResumeRunsAfterRestart(t.Context()))
	<-f.turns.done
	obs := f.turns.last().Observer
	obs.OnStarted("th-1")
	obs.OnQuestion(askedQuestion())
	assertStillKept(t, f)
	assert.Empty(t, f.trails.eventsFor(TopicRunWaiting), "the person is not asked twice")

	require.NoError(t, f.runner.resumeAnswered(t.Context(), &queuePass{now: fixedNow}))
	assert.Equal(t, []harness.QuestionAnswer{yesAnswer()}, f.turns.answered)
	assert.Equal(t, TrailRunning, f.trails.all()[0].State)
}

// The queue has read the run and sits on another's hung computer as the agent asks something else: the kept "Yes" is no
// answer to that.
func TestGoOn_AskedSomethingElseSinceTheQueueRead_LeavesTheNewQuestionToThePerson(t *testing.T) {
	f := heldFixture(t)
	keptAnswer(f)
	f.trails.byID["tr-1"].State = TrailStarting
	require.NoError(t, f.runner.ResumeRunsAfterRestart(t.Context()))
	<-f.turns.done
	obs := f.turns.last().Observer
	obs.OnStarted("th-1")
	obs.OnQuestion(askedQuestion())
	read, err := f.trails.ListAnsweredWaiting(t.Context())
	require.NoError(t, err)
	require.Len(t, read, 1)
	next := askedQuestion()
	next.RequestID = "req-2"
	obs.OnQuestion(next)

	f.runner.goOn(t.Context(), &queuePass{now: fixedNow}, read[0])

	assert.Empty(t, f.turns.answered)
	got := f.trails.all()[0]
	assert.Equal(t, []any{TrailWaiting, "req-2"}, []any{got.State, got.Question.RequestID})
	assert.Nil(t, got.Question.Answer)
}

// The harness closed the question as the answer came, so the answer goes on in a turn of its own; the old turn's last words
// used to be saved over it, and the person had to answer again.
func TestAnswer_AsTheHarnessClosesTheTurn_IsNotSavedOver(t *testing.T) {
	f := heldFixture(t)
	trail, obs := driveTurn(t, f, ticketRun())
	obs.OnStarted("th-1")
	obs.OnQuestion(askedQuestion())
	f.turns.answerErr = apperrs.ErrNotFound
	_, err := f.runner.Answer(identitytest.OwnDevice(onDevice(starter)), trail.ID, "req-1", yesAnswer())
	require.NoError(t, err)

	obs.OnActivity(harness.Activity{Kind: "text", Summary: "Waiting for an answer."})
	obs.OnFinished(harness.TurnResult{State: harness.TurnDone}, "")

	got := f.trails.all()[0]
	assert.Equal(t, TrailStarting, got.State)
	assert.NotNil(t, got.Question.Answer)
}

// The run is tied to its computer, so adding another would not help it.
func TestGoOn_ItsComputerWasRemoved_SaysItCanOnlyBeStopped(t *testing.T) {
	f := newRunnerFixture()
	tr := keptAnswer(f)
	tr.HarnessProjectID = "proj-t3"
	f.harness.err = &HarnessRefusal{Reason: RefusalUnpaired, Err: errors.New("no computer is paired to run it on; add one in Settings → Computers")}
	f.runner.goOn(t.Context(), &queuePass{now: fixedNow.Add(heldRetry)}, tr)
	require.Len(t, f.threads.noteBodies(), 1)
	assert.Contains(t, f.threads.noteBodies()[0], "It can only be stopped.")
	assert.NotContains(t, f.threads.noteBodies()[0], "add one")
	assert.Equal(t, "a computer that was removed", f.trails.all()[0].Question.WaitsFor)
	assertStillKept(t, f)
}

// Every released phone app answers without naming the question; its button for the last one names an item or an option the
// open one doesn't have.
func TestAnswer_AppThatNamesNoQuestion_ButtonOfTheQuestionBefore_IsRefused(t *testing.T) {
	yes := []harness.QuestionOption{{Label: "Yes"}, {Label: "No"}}
	for name, tt := range map[string]struct {
		item harness.QuestionItem
		want error
	}{
		"another question":     {harness.QuestionItem{ID: "Delete the old database?", Options: yes}, apperrs.ErrConflict},
		"other options":        {harness.QuestionItem{ID: "q1", Options: []harness.QuestionOption{{Label: "Yes", Value: "delete"}}}, apperrs.ErrConflict},
		"the question it knew": {harness.QuestionItem{ID: "q1", Options: yes}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			f := heldFixture(t)
			trail, obs := driveTurn(t, f, ticketRun())
			obs.OnStarted("th-1")
			obs.OnQuestion(harness.Question{RequestID: "req-2", Questions: []harness.QuestionItem{tt.item}})
			_, err := f.runner.Answer(identitytest.OwnDevice(onDevice(starter)), trail.ID, "", yesAnswer())
			require.ErrorIs(t, err, tt.want)
			assert.Equal(t, tt.want == nil, len(f.turns.answered) == 1)
		})
	}
}

// The harness has closed the question, and the turn the answer was to go on in never starts: the old one is still heard.
func TestAnswer_FreshTurnNeverStarts_TheOldOneIsStillHeard(t *testing.T) {
	f := heldFixture(t)
	trail, obs := driveTurn(t, f, ticketRun())
	obs.OnStarted("th-1")
	obs.OnQuestion(askedQuestion())
	f.turns.answerErr = apperrs.ErrNotFound
	read, err := f.trails.GetTrail(t.Context(), trail.ID)
	require.NoError(t, err)
	gone, cancel := context.WithCancel(ctxAs(starter))
	cancel()
	_, err = f.runner.goOnWith(gone, read, "", yesAnswer())
	require.ErrorIs(t, err, context.Canceled)

	next := askedQuestion()
	next.RequestID = "req-2"
	obs.OnQuestion(next)
	assert.Equal(t, "req-2", f.trails.all()[0].Question.RequestID)
}

// Two people answer the question they both see: the agent hears the first, so the second is told, and the run doesn't show
// words the agent never had.
func TestAnswer_TwoPeopleAtOnce_TheSecondIsTold(t *testing.T) {
	f, trail, _ := waitingOnManager(t)
	read, err := f.trails.GetTrail(t.Context(), trail.ID)
	require.NoError(t, err)
	_, err = f.runner.Answer(identitytest.OwnDevice(browserAs(teammate)), trail.ID, "req-1", yesAnswer())
	require.NoError(t, err)
	f.turns.answerErr = apperrs.ErrConflict

	_, err = f.runner.goOnWith(ctxAs(starter), read, "", typedAnswer("no, stop"))

	require.ErrorIs(t, err, errAnsweredAlready)
	assert.Equal(t, yesAnswer(), *f.trails.all()[0].Question.Answer)
}

func TestAnswer_AnotherWasKeptSinceItWasRead_IsRefused(t *testing.T) {
	f := heldFixture(t)
	tr := keptAnswer(f)
	read, question := *tr, *tr.Question
	question.Answer = nil
	read.Question = &question

	_, err := f.runner.goOnWith(ctxAs(starter), &read, "", typedAnswer("no, stop"))

	require.ErrorIs(t, err, errAnsweredAlready)
	assertStillKept(t, f)
}
