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
		f.harness.err = &HarnessRefusal{Reason: "offline", Err: errors.New("laptop is offline")}
		pass := &queuePass{now: fixedNow}
		f.runner.goOn(t.Context(), pass, tr)
		assert.Equal(t, fixedNow.Add(heldRetry), pass.next)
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
	_, err = f.runner.Answer(identitytest.OwnDevice(onDevice(starter)), id, yesAnswer())
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Empty(t, f.turns.answered)
}
