package agent

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/harness/harnesstest"
)

// openedThread runs one mention's turn against start, on a conversation whose earlier turns were on th-1.
func openedThread(t *testing.T, shutdown <-chan struct{}, start func(tgt harness.Target) error) (*fakeConversations, *fakeObserver) {
	t.Helper()
	client := &harnesstest.Client{StartTurnFn: func(_ context.Context, tgt harness.Target, _ string, _ harness.TurnPrompts) (harness.StartResult, error) {
		return harness.StartResult{}, start(tgt)
	}}
	conv, obs := newFakeConversations(Conversation{ID: "conv-1", ThreadID: "th-1"}), &fakeObserver{}
	svc := NewService(Config{Conversations: conv, Targets: &fakeTargets{target: testTarget()}, Harnesses: harnesstest.Registry(client), Live: &fakeLive{}, Shutdown: shutdown})
	svc.RunTurn(t.Context(), TurnRequest{ConversationID: "conv-1", ViaUserID: "u-1", RequestBody: "go", Observer: obs})
	return conv, obs
}

// A mention has no trail to follow it by, so its thread is on the conversation before the prompt goes out: news there
// brings the agent's work back (ADR 0127), whatever stopped the server.
func TestRunTurn_CutByTheServersShutdown_LeavesItsThreadToBeFollowedAndSaysNothing(t *testing.T) {
	stopping := make(chan struct{})
	conv, obs := openedThread(t, stopping, func(tgt harness.Target) error {
		tgt.Opening("th-2")
		close(stopping)
		return errors.New("T3 connection lost")
	})
	assert.Equal(t, "th-2", conv.threads["conv-1"])
	_, notes := conv.snapshot()
	assert.Empty(t, notes, "the turn did not fail")
	assert.Equal(t, harness.TurnError, obs.result.State, "the caller decides what it means for its record")
}

func TestRunTurn_PromptRefused_PutsTheConversationsThreadBack(t *testing.T) {
	conv, _ := openedThread(t, nil, func(tgt harness.Target) error {
		tgt.Opening("th-2")
		tgt.Opening("")
		return errors.New("the project was deleted")
	})
	assert.Equal(t, "th-1", conv.threads["conv-1"])
	_, notes := conv.snapshot()
	require.Len(t, notes, 1)
	assert.Contains(t, notes[0].body, "the project was deleted")
}
