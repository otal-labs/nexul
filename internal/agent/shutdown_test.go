package agent

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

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

// cutMention runs a mention's turn that opens thread and is cut off by the server's shutdown.
func cutMention(t *testing.T, conv *fakeConversations, thread string) {
	t.Helper()
	stopping := make(chan struct{})
	client := &harnesstest.Client{StartTurnFn: func(_ context.Context, tgt harness.Target, _ string, _ harness.TurnPrompts) (harness.StartResult, error) {
		tgt.Opening(thread)
		close(stopping)
		return harness.StartResult{}, errors.New("T3 connection lost")
	}}
	svc := NewService(Config{Conversations: conv, Targets: &fakeTargets{target: testTarget()}, Harnesses: harnesstest.Registry(client), Live: &fakeLive{}, Shutdown: stopping})
	svc.RunTurn(t.Context(), TurnRequest{ConversationID: "conv-1", ViaUserID: "u-1", RequestBody: "go", RequestMessageID: "m-1", Target: &TargetOverride{ComputerID: "c-1"}})
}

// The person gets the reply, or a line saying the agent never heard them, whatever became of the prompt.
func TestResumeTurnsAfterRestart_ACutMention_IsAnsweredOrSaysItWasNot(t *testing.T) {
	replied := func() <-chan harness.Update {
		return updatesChan(harness.Update{Snapshot: &harness.Snapshot{MessageID: "r-1", Text: "Done."}}, harness.Update{Terminal: &harness.TurnResult{State: harness.TurnDone, Marker: "run-1"}})
	}
	tests := []struct {
		name  string
		watch func() (harness.StartResult, error)
		// away is a computer that comes back only after the boot gave up waiting for it.
		away    bool
		replies int
		notes   []string
	}{
		{"it finished while Nexul was down", func() (harness.StartResult, error) {
			return harness.StartResult{SessionID: "th-2", Updates: replied()}, nil
		}, false, 1, nil},
		{"the prompt never got there", func() (harness.StartResult, error) { return harness.StartResult{}, harness.ErrSessionGone }, false, 0, []string{neverReachedLine}},
		{"its computer comes back later", func() (harness.StartResult, error) {
			return harness.StartResult{SessionID: "th-2", Updates: replied()}, nil
		}, true, 1,
			[]string{"laptop is offline: it isn't connected to Nexul.", cutAwayLine}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				conv := newFakeConversations(Conversation{ID: "conv-1"})
				cutMention(t, conv, "th-2")
				var watched []harness.Target
				client := &harnesstest.Client{WatchFn: func(_ context.Context, tgt harness.Target) (harness.StartResult, error) {
					watched = append(watched, tgt)
					return tt.watch()
				}}
				targets := &fakeTargets{target: testTarget()}
				if tt.away {
					targets.offlineFor.Store(1 << 20)
				}
				svc := NewService(Config{Conversations: conv, Targets: targets, Harnesses: harnesstest.Registry(client), Live: &fakeLive{}})

				require.NoError(t, svc.ResumeTurnsAfterRestart(t.Context()))
				time.Sleep(2 * time.Minute)
				synctest.Wait()
				if tt.away {
					assert.Empty(t, watched)
					targets.offlineFor.Store(0)
					svc.OnSessionUpdate("u-1", "c-1", harness.SessionUpdate{SessionID: "th-2", Latest: "run-1"})
					synctest.Wait()
				}

				require.Len(t, watched, 1)
				assert.Equal(t, []any{"th-2", "m-1", true}, []any{watched[0].SessionID, watched[0].TurnID, watched[0].OnlyTurn}, "looked for by the mention's own id")
				replies, notes := conv.snapshot()
				assert.Len(t, replies, tt.replies)
				var said []string
				for _, n := range notes {
					said = append(said, n.body)
				}
				assert.Equal(t, tt.notes, said)
				open, err := conv.ConversationsWithOpenTurns(t.Context())
				require.NoError(t, err)
				assert.Empty(t, open, "the next boot has nothing to take up")
			})
		})
	}
}

// Two turns on one conversation each stay on record until their own end, and a seen marker saved meanwhile is kept.
func TestSeenMark_HoldsEveryOpenTurnBesideTheMarker(t *testing.T) {
	conv := newFakeConversations(Conversation{ID: "conv-1", SeenMarker: "run-1"})
	s := NewService(Config{Conversations: conv, Live: &fakeLive{}})
	c, err := conv.GetConversation(t.Context(), "conv-1")
	require.NoError(t, err)
	s.noteOpen(t.Context(), c, openTurnRecord{ID: "a", UserID: "u-1"})
	s.noteOpen(t.Context(), c, openTurnRecord{ID: "b", UserID: "u-2"})
	s.markSeenOn(t.Context(), "conv-1", "", nil, &harness.TurnResult{Marker: "run-2"})
	s.noteEnded(t.Context(), "conv-1", "a")
	assert.Equal(t, seenMark{Since: "run-2", Turns: []openTurnRecord{{ID: "b", UserID: "u-2"}}}, parseSeen(conv.seen["conv-1"]))
	s.noteEnded(t.Context(), "conv-1", "b")
	assert.Equal(t, "run-2", conv.seen["conv-1"])
}

// A failed turn on a thread it opened leaves that thread's work as news, which used to read as the past.
func TestRunTurn_FailsOnItsOwnNewThread_ItsLaterWorkIsNews(t *testing.T) {
	client := &harnesstest.Client{StartTurnFn: func(_ context.Context, tgt harness.Target, _ string, _ harness.TurnPrompts) (harness.StartResult, error) {
		tgt.Opening("th-2")
		return harness.StartResult{}, errors.New("timed out")
	}}
	conv := newFakeConversations(Conversation{ID: "conv-1"})
	svc := NewService(Config{Conversations: conv, Targets: &fakeTargets{target: testTarget()}, Harnesses: reporting(client), Live: &fakeLive{}})
	svc.RunTurn(t.Context(), TurnRequest{ConversationID: "conv-1", ViaUserID: "u-1", RequestBody: "go"})
	assert.Equal(t, "th-2", conv.threads["conv-1"])
	assert.Equal(t, sinceStart, conv.seen["conv-1"])
}

// The second of two mentions waits behind the first on one thread; the shutdown cuts both.
func TestResumeTurnsAfterRestart_TwoMentionsOnOneThread_FollowsBoth(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		conv := newFakeConversations(Conversation{ID: "conv-1", ThreadID: "th-1"})
		conv.seen["conv-1"] = seenMark{Since: "run-1", Turns: []openTurnRecord{{ID: "m-1", UserID: "u-1"}, {ID: "m-2", UserID: "u-1"}}}.String()
		var looked []string
		client := &harnesstest.Client{WatchFn: func(_ context.Context, tgt harness.Target) (harness.StartResult, error) {
			looked = append(looked, tgt.TurnID)
			return harness.StartResult{SessionID: tgt.SessionID, Updates: updatesChan(harness.Update{Terminal: &harness.TurnResult{State: harness.TurnDone, Marker: "run-" + tgt.TurnID}})}, nil
		}}
		svc := NewService(Config{Conversations: conv, Targets: &fakeTargets{target: testTarget()}, Harnesses: harnesstest.Registry(client), Live: &fakeLive{}})
		require.NoError(t, svc.ResumeTurnsAfterRestart(t.Context()))
		synctest.Wait()
		assert.Equal(t, []string{"m-1", "m-2"}, looked)
		assert.Equal(t, "run-m-2", conv.seen["conv-1"])
	})
}

// reportingClient also reports what changes on its threads, as T3 Code on protocol 2 does.
type reportingClient struct{ *harnesstest.Client }

func (reportingClient) WatchSessions(context.Context, harness.Session, func(harness.SessionUpdate)) (harness.Conn, error) {
	return nil, errors.New("no session to watch")
}

func reporting(c *harnesstest.Client) map[harness.Kind]harness.Client {
	registry := harnesstest.Registry(c)
	for kind := range registry {
		registry[kind] = reportingClient{c}
	}
	return registry
}
