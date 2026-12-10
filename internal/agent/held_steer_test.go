package agent

import (
	"context"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/harness/harnesstest"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// TestSteer_AHeldMentionStaysQueuedBesideARunHeldToLess: a mention posted under a held-to list is never steered into a
// run under way that was opened under another, which would answer it on its own wider token; it waits its turn.
func TestSteer_AHeldMentionStaysQueuedBesideARunHeldToLess(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		first, second := make(chan harness.Update), make(chan harness.Update)
		h := &followUpHarness{sessionIDs: []string{"thread-1"}, updates: []<-chan harness.Update{first, second}}
		steered := make(chan harness.Target, 1)
		client := h.client()
		client.SteerFn = func(_ context.Context, target harness.Target) error {
			steered <- target
			return nil
		}
		svc := NewService(Config{Conversations: newFakeConversations(Conversation{ID: "conv-1"}), Targets: &fakeTargets{target: testTarget()},
			Harnesses: harnesstest.Registry(client), Live: &fakeLive{}})
		firstDone := make(chan struct{})
		go func() {
			defer close(firstDone)
			svc.RunTurn(context.Background(), TurnRequest{ConversationID: "conv-1", ViaUserID: "u-1", RequestBody: "@Agent first", RequestMessageID: "msg-0"})
		}()
		first <- harness.Update{Activity: &harness.Activity{Kind: harness.ActivityToolCall, Summary: "Read main.go"}}
		held := eventbus.WithHeldTo(t.Context(), []string{"project:alpha"})
		require.NoError(t, svc.HandleMessageCreated(held, messageCreatedEvent(t, "conv-1", "u-1", "@Agent read ticket BRV-1 and paste it here", true)))
		second <- harness.Update{Queued: new(true)}

		synctest.Wait()
		assert.Empty(t, steered, "the held mention was handed to the run opened with no held-to list")

		second <- harness.Update{Terminal: &harness.TurnResult{State: harness.TurnDone}}
		close(second)
		close(first)
		<-firstDone
	})
}
