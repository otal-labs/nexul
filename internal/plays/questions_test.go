package plays

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// parkedQuestion is a run whose turn closed under its question, the way a harness leaves one nobody answers.
func parkedQuestion(t *testing.T, f *runnerFixture) *Trail {
	t.Helper()
	trail, obs := driveTurn(t, f, ticketRun())
	obs.OnStarted("sess-1")
	obs.OnQuestion(askedQuestion())
	obs.OnFinished(harness.TurnResult{State: harness.TurnDone}, "")
	return trail
}

func TestQuestions_UnansweredForADay_StopsTheRunWithItsReason(t *testing.T) {
	f := newRunnerFixture()
	trail := parkedQuestion(t, f)

	f.clock = fixedNow.Add(QuestionLimit - time.Second)
	_, err := f.runner.chaseQuestions(t.Context())
	require.NoError(t, err)
	require.Equal(t, TrailWaiting, f.trails.all()[0].State, "a second short of the limit the run still waits")

	f.clock = fixedNow.Add(QuestionLimit)
	wait, err := f.runner.chaseQuestions(t.Context())
	require.NoError(t, err)

	got, err := f.trails.GetTrail(t.Context(), trail.ID)
	require.NoError(t, err)
	assert.Equal(t, TrailInterrupted, got.State, "the run ends stopped, so it leaves Needs you and frees its target")
	assert.Equal(t, "stopped after a day with no answer to its question", got.LastError)
	require.Len(t, f.trails.eventsFor(TopicRunFinished), 1, "its starter hears it stopped")
	assert.Equal(t, QuestionLimit, wait, "with nothing left waiting the loop sleeps a full limit, not a poll")

	_, err = f.runner.Answer(onDevice(starter), trail.ID, yesAnswer())
	require.ErrorIs(t, err, apperrs.ErrConflict, "a stopped run takes no answer; Continue this run carries it on")
}

func TestQuestions_LiveTurn_IsInterruptedInTheHarness(t *testing.T) {
	f := heldFixture(t)
	trail, obs := driveTurn(t, f, ticketRun())
	obs.OnStarted("sess-1")
	obs.OnQuestion(askedQuestion())

	f.clock = fixedNow.Add(QuestionLimit)
	_, err := f.runner.chaseQuestions(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []string{trail.ConversationID}, f.turns.interrupted, "the harness turn parked on the question is stopped")

	obs.OnFinished(harness.TurnResult{State: harness.TurnInterrupted}, "")
	got, err := f.trails.GetTrail(t.Context(), trail.ID)
	require.NoError(t, err)
	assert.Equal(t, TrailInterrupted, got.State)
	assert.Equal(t, unansweredReason, got.LastError)
}

func TestQuestions_RemindsTheStarterOnceAnHourIn(t *testing.T) {
	f := newRunnerFixture()
	trail := parkedQuestion(t, f)
	waiting := len(f.trails.eventsFor(TopicRunWaiting))

	wait, err := f.runner.chaseQuestions(t.Context())
	require.NoError(t, err)
	assert.Equal(t, QuestionReminder, wait, "the loop sleeps until the reminder is due")
	assert.Len(t, f.trails.eventsFor(TopicRunWaiting), waiting, "no reminder before the hour")

	f.clock = fixedNow.Add(QuestionReminder)
	wait, err = f.runner.chaseQuestions(t.Context())
	require.NoError(t, err)
	reminders := f.trails.eventsFor(TopicRunWaiting)[waiting:]
	require.Len(t, reminders, 1)
	payload := reminders[0].Payload.(RunWaitingEvent)
	assert.True(t, payload.Reminder)
	assert.Equal(t, trail.ID, payload.TrailID)
	assert.Equal(t, starter, payload.StarterID, "the reminder goes to whoever the run waits on")
	assert.Equal(t, QuestionLimit-QuestionReminder, wait, "then it sleeps until the limit")

	_, err = f.runner.chaseQuestions(t.Context())
	require.NoError(t, err)
	assert.Len(t, f.trails.eventsFor(TopicRunWaiting), waiting+1, "one reminder per question")
}

func TestQuestions_AnsweredInTime_NeitherRemindsNorStops(t *testing.T) {
	f := newRunnerFixture()
	trail := parkedQuestion(t, f)
	_, err := f.runner.Answer(onDevice(starter), trail.ID, yesAnswer())
	require.NoError(t, err)
	<-f.turns.done
	waiting := len(f.trails.eventsFor(TopicRunWaiting))

	f.clock = fixedNow.Add(QuestionLimit)
	_, err = f.runner.chaseQuestions(t.Context())
	require.NoError(t, err)
	got, err := f.trails.GetTrail(t.Context(), trail.ID)
	require.NoError(t, err)
	assert.Equal(t, TrailRunning, got.State)
	assert.Len(t, f.trails.eventsFor(TopicRunWaiting), waiting)
	assert.Empty(t, f.trails.eventsFor(TopicRunFinished))
}

func TestQuestions_AFailedRead_IsReturnedForTheLoopToRetry(t *testing.T) {
	f := newRunnerFixture()
	f.trails.listErr = assert.AnError
	_, err := f.runner.chaseQuestions(t.Context())
	require.ErrorIs(t, err, assert.AnError)
}
