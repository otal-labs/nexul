package agent

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/pairing"
)

func TestHandleMessageCreated_ShowsWorkingBeforeTheComputerAnswers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		live := &fakeLive{}
		svc := NewService(Config{Conversations: newFakeConversations(Conversation{ID: "conv-1"}), Targets: &fakeTargets{hang: true}, Harnesses: registryOf(&fakeHarness{}), Live: live})

		require.NoError(t, svc.HandleMessageCreated(t.Context(), messageCreatedEvent(t, "conv-1", "u-1", "@Agent go", true)))
		synctest.Wait()
		assert.Equal(t, []StreamFrame{{ConversationID: "conv-1", Streaming: true}}, live.snapshot(), "one working frame while the computer is still being picked")

		time.Sleep(chatSilence)
		synctest.Wait()
		frames := live.snapshot()
		require.Len(t, frames, 2)
		assert.False(t, frames[1].Streaming, "a turn that never opened takes the bubble back")
	})
}

func TestHandleMessageCreated_RefusedTarget_ClearsTheWorkingBubble(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		live := &fakeLive{}
		refused := &pairing.NotConfiguredError{Reason: pairing.ReasonOffline, Computer: "laptop", Why: "it isn't connected to Nexul"}
		svc := NewService(Config{Conversations: newFakeConversations(Conversation{ID: "conv-1"}), Targets: &fakeTargets{err: refused}, Harnesses: registryOf(&fakeHarness{}), Live: live})

		require.NoError(t, svc.HandleMessageCreated(t.Context(), messageCreatedEvent(t, "conv-1", "u-1", "@Agent go", true)))
		synctest.Wait()

		assert.Equal(t, []StreamFrame{{ConversationID: "conv-1", Streaming: true}, {ConversationID: "conv-1"}}, live.snapshot())
	})
}

func TestHandleMessageCreated_TurnUnderWay_KeepsItsBubbleWhenTheNextFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		live := &fakeLive{}
		svc := NewService(Config{Conversations: newFakeConversations(Conversation{ID: "conv-1"}), Targets: &fakeTargets{err: &pairing.NotConfiguredError{Reason: pairing.ReasonUnpaired}}, Harnesses: registryOf(&fakeHarness{}), Live: live})
		svc.setActive("conv-1", &activeTurn{target: harness.Target{SessionID: "th-1"}})

		require.NoError(t, svc.HandleMessageCreated(t.Context(), messageCreatedEvent(t, "conv-1", "u-1", "@Agent also this", true)))
		synctest.Wait()

		assert.Equal(t, []StreamFrame{{ConversationID: "conv-1", Streaming: true}}, live.snapshot(), "the turn under way still shows")
	})
}
