package agent

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/harness/harnesstest"
	"github.com/otal-labs/nexul/internal/pairing"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// twoCut is two mentions on one conversation, each on another computer and so in a thread of its own, cut by one shutdown
// with both prompts delivered.
func twoCut(t *testing.T) *fakeConversations {
	t.Helper()
	conv := newFakeConversations(Conversation{ID: "conv-1"})
	stopping, lost, opened := make(chan struct{}), make(chan struct{}), make(chan struct{})
	client := &harnesstest.Client{StartTurnFn: func(_ context.Context, tgt harness.Target, _ string, _ harness.TurnPrompts) (harness.StartResult, error) {
		tgt.Opening("th-" + tgt.TurnID)
		opened <- struct{}{}
		<-lost
		return harness.StartResult{}, errors.New("T3 connection lost")
	}}
	svc := NewService(Config{Conversations: conv, Targets: &fakeTargets{target: testTarget()}, Harnesses: harnesstest.Registry(client), Live: &fakeLive{}, Shutdown: stopping})
	var wg sync.WaitGroup
	for _, who := range []string{"alice", "bob"} {
		wg.Go(func() {
			svc.RunTurn(t.Context(), TurnRequest{ConversationID: "conv-1", ViaUserID: who, RequestBody: "go", RequestMessageID: "m-" + who, Target: &TargetOverride{ComputerID: "c-" + who}})
		})
		<-opened
	}
	close(stopping)
	close(lost)
	wg.Wait()
	return conv
}

// aliceAway has alice's computer gone until it is back, and bob's there.
type aliceAway struct {
	*fakeTargets
	back bool
}

func (a *aliceAway) ResolveTargetOverride(ctx context.Context, user, project, computer, provider, model string, o []harness.OptionSetting) (*pairing.ResolvedTarget, error) {
	if computer == "c-alice" && !a.back {
		return nil, &pairing.NotConfiguredError{Reason: pairing.ReasonOffline, Computer: "alice-laptop"}
	}
	return a.fakeTargets.ResolveTargetOverride(ctx, user, project, computer, provider, model, o)
}

// Each cut mention is looked for on the thread its own prompt went to. One whose computer is away says so once, holds up
// nothing else on the conversation, and is answered when that computer is heard from again.
func TestResumeTurnsAfterRestart_TwoMentionsOnTwoComputers_EachIsAnswered(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		conv := twoCut(t)
		var looked []string
		client := &harnesstest.Client{WatchFn: func(_ context.Context, tgt harness.Target) (harness.StartResult, error) {
			looked = append(looked, tgt.SessionID+" "+tgt.TurnID)
			return harness.StartResult{SessionID: tgt.SessionID, Updates: updatesChan(harness.Update{Snapshot: &harness.Snapshot{MessageID: "r", Text: "Done."}},
				harness.Update{Terminal: &harness.TurnResult{State: harness.TurnDone, Marker: "run-1"}})}, nil
		}}
		targets := &aliceAway{fakeTargets: &fakeTargets{target: testTarget()}}
		svc := NewService(Config{Conversations: conv, Targets: targets, Harnesses: harnesstest.Registry(client), Live: &fakeLive{}})
		settle := func() { time.Sleep(2 * time.Minute); synctest.Wait() }

		require.NoError(t, svc.ResumeTurnsAfterRestart(t.Context()))
		settle()
		assert.Equal(t, []string{"th-m-bob m-bob"}, looked)
		svc.OnSessionUpdate("bob", "c-bob", harness.SessionUpdate{SessionID: "th-m-bob", Latest: "run-2"})
		settle()
		assert.Equal(t, []string{"th-m-bob m-bob", "th-m-bob "}, looked, "what bob does there next shows")

		targets.back = true
		back := eventbus.Event{Topic: "computer.presence_changed", Payload: []byte(`{"computer_id":"c-alice","state":"connected"}`)}
		require.NoError(t, svc.HandlePresenceChanged(t.Context(), back))
		settle()
		assert.Equal(t, "th-m-alice m-alice", looked[len(looked)-1])
		assert.Equal(t, "th-m-bob", conv.threads["conv-1"], "the conversation goes on where its last turn was")

		_, notes := conv.snapshot()
		told := 0
		for _, n := range notes {
			assert.NotEqual(t, neverReachedLine, n.body, "both agents had their message")
			if n.body == cutAwayLine {
				told++
			}
		}
		assert.Equal(t, 1, told)
		open, err := conv.ConversationsWithOpenTurns(t.Context())
		require.NoError(t, err)
		assert.Empty(t, open)
	})
}

// The computer is heard again while another turn has the conversation, and says nothing more: its cut turn is followed
// once that turn is over.
func TestResumeCut_ConversationIsTaken_FollowsOnceItIsFree(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		conv := newFakeConversations(Conversation{ID: "conv-1", ThreadID: "th-1"})
		conv.seen["conv-1"] = seenMark{Turns: []openTurnRecord{{ID: "m-1", UserID: "u-1", ComputerID: "c-1", ThreadID: "th-1"}}}.String()
		var looked []string
		client := &harnesstest.Client{WatchFn: func(_ context.Context, tgt harness.Target) (harness.StartResult, error) {
			looked = append(looked, tgt.TurnID)
			return harness.StartResult{SessionID: tgt.SessionID, Updates: updatesChan(harness.Update{Terminal: &harness.TurnResult{State: harness.TurnDone}})}, nil
		}}
		svc := NewService(Config{Conversations: conv, Targets: &fakeTargets{target: testTarget()}, Harnesses: harnesstest.Registry(client), Live: &fakeLive{}})
		other := &activeTurn{}
		svc.setActive("conv-1", other)
		require.NoError(t, svc.ResumeTurnsAfterRestart(t.Context()))
		synctest.Wait()
		assert.Empty(t, looked)
		svc.endTurn(t.Context(), Conversation{ID: "conv-1"}, other)
		synctest.Wait()
		assert.Equal(t, []string{"m-1"}, looked)
	})
}

func TestResumeCut_TwoComputersComeBackWhileItIsTaken_FollowsBoth(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cut := []openTurnRecord{{ID: "m-1", UserID: "u-1", ComputerID: "c-1", ThreadID: "th-1"}, {ID: "m-2", UserID: "u-1", ComputerID: "c-2", ThreadID: "th-2"}}
		conv := newFakeConversations(Conversation{ID: "conv-1", ThreadID: "th-1"})
		conv.seen["conv-1"] = seenMark{Turns: cut}.String()
		var looked []string
		client := &harnesstest.Client{WatchFn: func(_ context.Context, tgt harness.Target) (harness.StartResult, error) {
			looked = append(looked, tgt.TurnID)
			return harness.StartResult{SessionID: tgt.SessionID, Updates: updatesChan(harness.Update{Terminal: &harness.TurnResult{State: harness.TurnDone}})}, nil
		}}
		svc := NewService(Config{Conversations: conv, Targets: &fakeTargets{target: testTarget()}, Harnesses: harnesstest.Registry(client), Live: &fakeLive{}})
		other := &activeTurn{}
		svc.setActive("conv-1", other)
		svc.cutTurns["conv-1"] = cut
		svc.startCut("conv-1", "c-1")
		svc.startCut("conv-1", "c-2")
		svc.endTurn(t.Context(), Conversation{ID: "conv-1"}, other)
		synctest.Wait()
		assert.ElementsMatch(t, []string{"m-1", "m-2"}, looked)
	})
}
