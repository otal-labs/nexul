package plays

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

func approvalEvent(topic, approvalID, userID, status string) eventbus.Event {
	return eventbus.Event{ID: approvalID + status, Topic: topic,
		Payload: []byte(`{"approval_id":"` + approvalID + `","user_id":"` + userID + `","status":"` + status + `"}`)}
}

func stillRunning(f *runnerFixture) bool {
	synctest.Wait()
	select {
	case <-f.trails.terminal:
		return false
	default:
		return true
	}
}

// TestSilence_ACallWaitingOnTheStartersApproval_PausesTheWindowUntilItIsAnswered: the starter's silence is not the
// harness's, so a run whose call sits in their Inbox is not failed as stalled; once answered, the usual window runs.
func TestSilence_ACallWaitingOnTheStartersApproval_PausesTheWindowUntilItIsAnswered(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newRunnerFixture()
		client, _ := silentHarness()
		newHarnessRunner(f, client)
		_, err := f.runner.Run(ctxAs(starter), ticketRun())
		require.NoError(t, err)

		time.Sleep(HarnessSilenceTimeout - time.Minute)
		require.Error(t, f.runner.HandleApproval(t.Context(), eventbus.Event{Topic: "approval.requested", Payload: []byte("{")}))
		require.NoError(t, f.runner.HandleApproval(t.Context(), approvalEvent("approval.requested", "ap-other", "someone-else", "pending")))
		require.NoError(t, f.runner.HandleApproval(t.Context(), approvalEvent("approval.requested", "ap-1", starter, "pending")))
		time.Sleep(approvalWait)
		require.True(t, stillRunning(f), "a call waiting on the starter holds the window open")

		require.NoError(t, f.runner.HandleApproval(t.Context(), approvalEvent("approval.decided", "ap-1", starter, "approved")))
		time.Sleep(HarnessSilenceTimeout - time.Minute)
		require.True(t, stillRunning(f), "the usual window starts again from the answer")

		final := <-f.trails.terminal
		synctest.Wait()
		assert.Equal(t, "no harness update for 15m", final.LastError)
	})
}

func TestSilence_AnApprovalNobodyAnswers_FailsTheRunOnceItExpiredAndTheWindowRanOut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newRunnerFixture()
		client, _ := silentHarness()
		newHarnessRunner(f, client)
		_, err := f.runner.Run(ctxAs(starter), ticketRun())
		require.NoError(t, err)
		synctest.Wait()
		require.NoError(t, f.runner.HandleApproval(t.Context(), approvalEvent("approval.requested", "ap-1", starter, "pending")))

		time.Sleep(approvalWait + HarnessSilenceTimeout - time.Minute)
		require.True(t, stillRunning(f))

		final := <-f.trails.terminal
		synctest.Wait()
		assert.Equal(t, TrailFailed, final.State)
		assert.Equal(t, "no harness update for 45m while a call waited for its starter's approval", final.LastError)
	})
}
