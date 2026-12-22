package plays_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/plays"
)

// askedOnSharedVM is two runs sharing test-vm on real SQLite: t-1's stopped on a question, so t-2's took the machine.
func askedOnSharedVM(t *testing.T) (r *rig, asked, using *plays.Trail) {
	t.Helper()
	r = newRigOn(&rig{clock: time.Now().UTC()}, openStore(t), time.Now)
	r.runsAtOnce(5)
	fix := r.play(t, "Fix it")
	r.autoPlay(t, fix.ID, plays.MomentTicketUnblocked, func(a *plays.AutoPlay) { a.OneAtATime, a.Resource = true, "test-vm" })
	for _, id := range []string{"t-1", "t-2"} {
		r.ticket(id)
		r.unblock(t, id)
		r.dispatch(t)
	}
	require.Empty(t, r.activeOn(t, "t-2"), "one at a time")
	asked = r.activeOn(t, "t-1")[0]
	asked.Question = &plays.TrailQuestion{Question: harness.Question{RequestID: "q", Questions: []harness.QuestionItem{{ID: "q1", Text: "Go on?"}}}, AskedAt: r.clock}
	setState(t, r, asked, plays.TrailWaiting)
	r.dispatch(t)
	using = r.activeOn(t, "t-2")[0]
	setState(t, r, using, plays.TrailRunning)
	return r, asked, using
}

func setState(t *testing.T, r *rig, tr *plays.Trail, state plays.TrailState) {
	t.Helper()
	tr.State = state
	if !state.Active() {
		at := time.Now().UTC()
		tr.EndedAt = &at
	}
	require.NoError(t, r.store.PlayTrails.UpdateTrail(t.Context(), tr))
}

func answerYes(t *testing.T, r *rig, trailID string) (*plays.Trail, error) {
	own := identitytest.OwnDevice(identity.WithActor(t.Context(), identity.Actor{ID: dev, Session: true}))
	return r.Runner.Answer(own, trailID, "", harness.QuestionAnswer{Answers: map[string]harness.AnswerValue{"q1": {Text: "yes"}}})
}

func stateOf(t *testing.T, r *rig, trailID string) plays.TrailState {
	t.Helper()
	tr, err := r.store.PlayTrails.GetTrail(t.Context(), trailID)
	require.NoError(t, err)
	return tr.State
}

func TestAnswer_AnotherRunTookWhatItShares_WaitsAndGoesOnFirstOnceThatIsFree(t *testing.T) {
	r, asked, using := askedOnSharedVM(t)
	r.ticket("t-3")
	r.unblock(t, "t-3")

	got, err := answerYes(t, r, asked.ID)

	require.NoError(t, err)
	assert.Equal(t, plays.TrailWaiting, got.State)
	require.NotNil(t, got.Question.Answer, "the answer is kept, so nobody is asked again")
	r.dispatch(t)
	assert.Equal(t, plays.TrailWaiting, stateOf(t, r, asked.ID), "the machine is still in use")
	_, err = answerYes(t, r, asked.ID)
	require.ErrorIs(t, err, apperrs.ErrConflict, "one answer is enough")
	waiting, err := r.store.PlayTrails.ListWaitingQuestions(t.Context())
	require.NoError(t, err)
	assert.Empty(t, waiting, "no reminder, and no stop after a day without an answer")

	setState(t, r, using, plays.TrailDone)
	r.dispatch(t)

	assert.Equal(t, plays.TrailStarting, stateOf(t, r, asked.ID), "its next turn is on the way")
	assert.Empty(t, r.activeOn(t, "t-3"), "the queued run waits for the one that was there before it")
}

func TestAnswer_NothingUsesWhatItShares_GoesOnAtOnce(t *testing.T) {
	r, asked, using := askedOnSharedVM(t)
	setState(t, r, using, plays.TrailDone)

	got, err := answerYes(t, r, asked.ID)

	require.NoError(t, err)
	assert.Equal(t, plays.TrailStarting, got.State, "its next turn is on the way")
}

func TestAnswer_KeptUntilFree_CanStillBeStopped(t *testing.T) {
	r, asked, using := askedOnSharedVM(t)
	_, err := answerYes(t, r, asked.ID)
	require.NoError(t, err)

	_, err = r.Runner.Stop(as(t.Context(), dev), asked.ID)
	require.NoError(t, err)
	setState(t, r, using, plays.TrailDone)
	r.dispatch(t)

	assert.Equal(t, plays.TrailInterrupted, stateOf(t, r, asked.ID))
}

// Its computer is back while another run still holds the machine: from here it waits for the machine alone.
func TestDispatch_ComputerBackWhileTheMachineIsTaken_ForgetsTheComputer(t *testing.T) {
	r, asked, _ := askedOnSharedVM(t)
	_, err := answerYes(t, r, asked.ID)
	require.NoError(t, err)
	tr, err := r.store.PlayTrails.GetTrail(t.Context(), asked.ID)
	require.NoError(t, err)
	since := r.clock
	tr.Question.WaitsFor, tr.Question.WaitsSince = "laptop", &since
	require.NoError(t, r.store.PlayTrails.UpdateTrail(t.Context(), tr))
	r.dispatch(t)
	tr, err = r.store.PlayTrails.GetTrail(t.Context(), asked.ID)
	require.NoError(t, err)
	assert.Equal(t, plays.TrailWaiting, tr.State)
	assert.Empty(t, tr.Question.WaitsFor)
}
