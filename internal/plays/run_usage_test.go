package plays

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
)

func tokens(in, out int64) *harness.TokenUsage {
	return &harness.TokenUsage{InputTokens: in, OutputTokens: out}
}

// continueRun sends the ended run a message and ends that turn with result.
func continueRun(t *testing.T, f *runnerFixture, trailID string, result harness.TurnResult) *Trail {
	t.Helper()
	done, req := continueAsync(t, f, trailID, "Go on.")
	req.Observer.OnStarted("th-1")
	require.NoError(t, (<-done).err)
	req.Observer.OnFinished(result, "")
	got, err := f.trails.GetTrail(t.Context(), trailID)
	require.NoError(t, err)
	return got
}

func TestUsage_OneUncountedTurn_LeavesTheRunBlank(t *testing.T) {
	t.Parallel()
	f := newRunnerFixture()
	trail := endedRun(t, f)

	got := continueRun(t, f, trail.ID, harness.TurnResult{State: harness.TurnDone, Usage: tokens(100, 10)})

	assert.Nil(t, got.Usage, "the first turn failed without a count")
	require.Len(t, got.Turns, 2)
	assert.Equal(t, tokens(100, 10), got.Turns[1].Usage, "the counted turn keeps its own")
	assert.Nil(t, f.trails.eventsFor(TopicRunFinished)[1].Payload.(RunFinishedEvent).Usage)
}

func TestUsage_ARunFromBeforeCountsWereKept_StaysBlankWhenContinued(t *testing.T) {
	t.Parallel()
	f := newRunnerFixture()
	seedTrail(f, "tr-1", TrailDone, "th-1")

	got := continueRun(t, f, "tr-1", harness.TurnResult{State: harness.TurnDone, Usage: tokens(100, 10)})

	assert.Nil(t, got.Usage, "its earlier turns were never counted")
}

func TestUsage_AGoneThreadsRun_KeepsTheCountItEndedWith(t *testing.T) {
	t.Parallel()
	f := newRunnerFixture()
	trail, obs := driveTurn(t, f, ticketRun())
	obs.OnStarted("th-1")
	obs.OnFinished(harness.TurnResult{State: harness.TurnDone, Usage: tokens(100, 10)}, "")

	done, req := continueAsync(t, f, trail.ID, "Go on.")
	req.Observer.OnFinished(harness.TurnResult{State: harness.TurnError, SessionGone: true}, "")
	<-f.turns.done
	require.NoError(t, (<-done).err)

	got, err := f.trails.GetTrail(t.Context(), trail.ID)
	require.NoError(t, err)
	assert.Equal(t, tokens(100, 10), got.Usage)
}

func TestUsage_EveryTurnCounted_SumsOnTheTrailItsEventAndItsLastFrame(t *testing.T) {
	t.Parallel()
	f := newRunnerFixture()
	trail, obs := driveTurn(t, f, ticketRun())
	obs.OnStarted("th-1")
	obs.OnFinished(harness.TurnResult{State: harness.TurnDone, Usage: tokens(100, 10)}, "")

	got := continueRun(t, f, trail.ID, harness.TurnResult{State: harness.TurnDone, Usage: tokens(200, 20)})

	assert.Equal(t, tokens(300, 30), got.Usage)
	finished := f.trails.eventsFor(TopicRunFinished)
	require.Len(t, finished, 2)
	assert.Equal(t, tokens(100, 10), finished[0].Payload.(RunFinishedEvent).Usage)
	assert.Equal(t, tokens(300, 30), finished[1].Payload.(RunFinishedEvent).Usage)
	frames := f.live.snapshot()
	assert.Equal(t, tokens(300, 30), frames[len(frames)-1].Usage)
	assert.Equal(t, tokens(300, 30), toTrailSummary(got).Usage)
}

func TestUsage_ATurnClosedUnderItsQuestion_CountsTowardTheRun(t *testing.T) {
	t.Parallel()
	f := newRunnerFixture()
	trail, obs := driveTurn(t, f, ticketRun())
	obs.OnStarted("sess-1")
	obs.OnQuestion(askedQuestion())
	obs.OnFinished(harness.TurnResult{State: harness.TurnDone, Usage: tokens(100, 10)}, "")

	got, err := f.trails.GetTrail(t.Context(), trail.ID)
	require.NoError(t, err)
	assert.Nil(t, got.Usage, "the run has not ended")
	require.Len(t, got.Turns, 1)
	assert.Equal(t, tokens(100, 10), got.Turns[0].Usage)
}

func TestUsage_AnAnswerThatNeverReachedTheComputer_AddsNoTurn(t *testing.T) {
	t.Parallel()
	f := newRunnerFixture()
	kept := keptAnswer(f)
	at := fixedNow
	f.trails.byID[kept.ID].Turns = []TurnUsage{{StartedAt: at, EndedAt: &at, Usage: tokens(100, 10)}}

	f.runner.goOn(t.Context(), &queuePass{now: fixedNow}, f.trails.all()[0])
	<-f.turns.done
	f.turns.last().Observer.OnFinished(harness.TurnResult{State: harness.TurnError, Unreached: true}, "")

	assert.Len(t, f.trails.all()[0].Turns, 1)
}

func TestOpenTurn_AfterARestart_GoesOnWithTheTurnThatWasOpen(t *testing.T) {
	t.Parallel()
	trail := &Trail{StartedAt: fixedNow}
	trail.openTurn(fixedNow, true, false)
	trail.openTurn(fixedNow, false, true)
	require.Len(t, trail.Turns, 1)
	trail.endTurn(fixedNow, harness.TurnResult{})
	trail.openTurn(fixedNow, false, true)
	assert.Len(t, trail.Turns, 2, "news on an ended run's thread is a turn of its own")
}

// A ledger's count holds what the turn before it left uncounted, so it is only the run's when that turn is the run's too.
func TestUsage_ACountThatCarriesOnFromAnotherTurn(t *testing.T) {
	t.Parallel()
	turn := func(after, through string) harness.TurnResult {
		return harness.TurnResult{State: harness.TurnDone, Usage: tokens(100, 10), UsageAfter: after, UsageThrough: through}
	}
	for name, tt := range map[string]struct {
		first, second harness.TurnResult
		want          *harness.TokenUsage
	}{
		"the first turn follows someone else's": {turn("pt#1", "pt#2"), turn("pt#2", "pt#3"), nil},
		"another turn ran between the run's":    {turn("", "pt#1"), turn("pt#2", "pt#3"), nil},
		"the turn before has no count":          {harness.TurnResult{State: harness.TurnInterrupted}, turn("pt#1", "pt#2"), nil},
		"the run's turns follow each other":     {turn("", "pt#1"), turn("pt#1", "pt#2"), tokens(200, 20)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newRunnerFixture()
			trail, obs := driveTurn(t, f, ticketRun())
			obs.OnStarted("th-1")
			obs.OnFinished(tt.first, "")
			assert.Equal(t, tt.want, continueRun(t, f, trail.ID, tt.second).Usage)
		})
	}
}
