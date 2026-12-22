package t3client

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/t3rpc/t3rpctest"
)

// watchAsync runs Watch beside the test, which has to answer the subscribe before Watch can return.
func watchAsync(t *testing.T, f *t3rpctest.Server) (<-chan harness.StartResult, <-chan error) {
	t.Helper()
	h := NewHarness(Options{HTTPClient: f.Client(), RPCTimeout: 5 * time.Second})
	started, failed := make(chan harness.StartResult, 1), make(chan error, 1)
	go func() {
		result, err := h.Watch(testCtx(t), harness.Target{Session: f.Session(), SessionID: "th-1"})
		if err != nil {
			failed <- err
			return
		}
		started <- result
	}()
	return started, failed
}

// withSession sets the snapshot's session status, active turn, and last error.
func withSession(item map[string]any, status string, activeTurnID, lastError any) map[string]any {
	session := item["snapshot"].(map[string]any)["thread"].(map[string]any)["session"].(map[string]any)
	session["status"], session["activeTurnId"], session["lastError"] = status, activeTurnID, lastError
	return item
}

func reply(id, turnID, text string, streaming bool) map[string]any {
	return map[string]any{"id": id, "role": "assistant", "text": text, "streaming": streaming, "turnId": turnID, "updatedAt": "2026-10-04T08:00:05Z"}
}

func TestHarness_Watch_EmptySessionID_IsInvalid(t *testing.T) {
	fake := &fakeT3Client{}
	_, err := harnessWithFake(fake).Watch(t.Context(), harness.Target{})
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.Equal(t, 0, fake.subscribeCalls)
}

func TestHarness_Watch_DeletedThread_FailsWithoutSendingAnything(t *testing.T) {
	t.Parallel()
	f := t3rpctest.New(t)
	_, failed := watchAsync(t, f)
	deleted := snapshotItem(5, []map[string]any{oldReply}, nil, "idle")
	deleted["snapshot"].(map[string]any)["thread"].(map[string]any)["deletedAt"] = "2026-10-04T07:00:00Z"
	f.Write(t3rpctest.Chunk(t3rpctest.WaitFor(t, f.Subscribed, "subscribeThread"), deleted))

	err := t3rpctest.WaitFor(t, failed, "Watch error")
	assert.ErrorContains(t, err, "the thread was deleted in T3 Code")
	assert.Empty(t, f.Dispatched)
}

func TestHarness_Watch_NeverStartsATurn(t *testing.T) {
	fake := &fakeT3Client{subscription: newFakeSubscription(Update{Terminal: &TurnResult{State: TurnDone}})}
	result, err := harnessWithFake(fake).Watch(t.Context(), harness.Target{SessionID: "th-1"})
	require.NoError(t, err)
	drain(t, result.Updates)

	assert.Equal(t, harness.StartResult{SessionID: "th-1", Updates: result.Updates, PromptSent: false}, result)
	assert.Equal(t, 0, fake.startTurnCalls)
	assert.Equal(t, 0, fake.createThreadCalls)
	assert.True(t, fake.closed)
}

func TestHarness_Watch_IdleThread_EndsAtOnce(t *testing.T) {
	t.Parallel()
	userMsg := map[string]any{"id": "m-user", "role": "user", "text": "do it", "streaming": false, "updatedAt": "2026-10-04T08:00:00Z"}
	tests := []struct {
		name     string
		snapshot map[string]any
		want     []harness.Update
	}{
		{"settled with a reply ends done on that reply",
			snapshotItem(10, []map[string]any{oldReply, userMsg, reply("m1", "turn-1", "All done", false)}, []map[string]any{namedTool("act-a", "Read main.go", "2026-10-04T08:00:01Z")}, "ready"),
			[]harness.Update{{Snapshot: &harness.Snapshot{MessageID: "m1", Text: "All done"}}, {Terminal: &harness.TurnResult{State: harness.TurnDone}}}},
		{"no session and no reply ends done",
			snapshotItem(10, nil, nil, "idle"),
			[]harness.Update{{Terminal: &harness.TurnResult{State: harness.TurnDone}}}},
		{"a session that errored ends with its error",
			withSession(snapshotItem(10, []map[string]any{oldReply}, nil, ""), "error", nil, "provider exploded"),
			[]harness.Update{{Terminal: &harness.TurnResult{State: harness.TurnError, LastError: "provider exploded"}}}},
		{"an interrupted session ends interrupted",
			withSession(snapshotItem(10, []map[string]any{oldReply}, nil, ""), "interrupted", nil, nil),
			[]harness.Update{{Terminal: &harness.TurnResult{State: harness.TurnInterrupted}}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := t3rpctest.New(t)
			started, _ := watchAsync(t, f)
			f.Write(t3rpctest.Chunk(t3rpctest.WaitFor(t, f.Subscribed, "subscribeThread"), tt.snapshot))

			assert.Equal(t, tt.want, drain(t, t3rpctest.WaitFor(t, started, "Watch").Updates))
			assert.Empty(t, f.Dispatched)
		})
	}
}

func TestHarness_Watch_TurnMidRun_FollowsItToTheEnd(t *testing.T) {
	t.Parallel()
	before := []map[string]any{namedTool("act-a", "Read main.go", "2026-10-04T08:00:01Z")}
	tests := []struct {
		name     string
		snapshot map[string]any
		events   []any
		want     []harness.Update
	}{
		{"a streaming reply carries its text over",
			withSession(snapshotItem(10, []map[string]any{oldReply, reply("m1", "turn-1", "Hel", true)}, before, ""), "running", "turn-1", nil),
			[]any{
				sequenced(11, toolEvent(namedTool("act-b", "Bash go test", "2026-10-04T08:00:06Z"))),
				sequenced(12, messageSent("th-1", "m1", "assistant", "lo", true)),
				sequenced(13, messageSent("th-1", "m1", "assistant", "", false)),
				sequenced(14, sessionSet("th-1", "ready", nil, nil)),
			},
			[]harness.Update{
				{Snapshot: &harness.Snapshot{MessageID: "m1", Text: "Hel", Streaming: true}},
				{Activity: &harness.Activity{Kind: harness.ActivityToolResult, Summary: "Bash go test", At: time.Date(2026, 10, 4, 8, 0, 6, 0, time.UTC)}},
				{Snapshot: &harness.Snapshot{MessageID: "m1", Text: "Hello", Streaming: true}},
				{Snapshot: &harness.Snapshot{MessageID: "m1", Text: "Hello", Streaming: false}},
				{Terminal: &harness.TurnResult{State: harness.TurnDone}},
			}},
		{"a reply streaming past a settled session still ends it",
			snapshotItem(10, []map[string]any{oldReply, reply("m1", "turn-1", "Hel", true)}, before, "ready"),
			[]any{
				sequenced(11, messageSent("th-1", "m1", "assistant", "lo", true)),
				sequenced(12, messageSent("th-1", "m1", "assistant", "", false)),
			},
			[]harness.Update{
				{Snapshot: &harness.Snapshot{MessageID: "m1", Text: "Hel", Streaming: true}},
				{Snapshot: &harness.Snapshot{MessageID: "m1", Text: "Hello", Streaming: true}},
				{Snapshot: &harness.Snapshot{MessageID: "m1", Text: "Hello", Streaming: false}},
				{Terminal: &harness.TurnResult{State: harness.TurnDone}},
			}},
		{"a reply closed before the session settled ends on the settle",
			withSession(snapshotItem(10, []map[string]any{oldReply, reply("m1", "turn-1", "Hello", false)}, before, ""), "running", "turn-1", nil),
			[]any{sequenced(11, sessionSet("th-1", "ready", nil, nil))},
			[]harness.Update{
				{Snapshot: &harness.Snapshot{MessageID: "m1", Text: "Hello", Streaming: false}},
				{Terminal: &harness.TurnResult{State: harness.TurnDone}},
			}},
		{"a turn that errors ends with its error",
			withSession(snapshotItem(10, []map[string]any{oldReply}, before, ""), "running", "turn-1", nil),
			[]any{sequenced(11, sessionSet("th-1", "error", nil, "provider exploded"))},
			[]harness.Update{{Terminal: &harness.TurnResult{State: harness.TurnError, LastError: "provider exploded"}}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := t3rpctest.New(t)
			started, _ := watchAsync(t, f)
			subID := t3rpctest.WaitFor(t, f.Subscribed, "subscribeThread")
			f.Write(t3rpctest.Chunk(subID, tt.snapshot))
			result := t3rpctest.WaitFor(t, started, "Watch")
			// Events at or before the snapshot are already in it, so a replayed one is dropped.
			f.Write(t3rpctest.Chunk(subID, sequenced(10, toolEvent(namedTool("act-a", "Read main.go", "2026-10-04T08:00:01Z")))))
			f.Write(t3rpctest.Chunk(subID, tt.events...))

			assert.Equal(t, tt.want, drain(t, result.Updates))
			assert.False(t, result.PromptSent)
			assert.Empty(t, f.Dispatched)
		})
	}
}

func TestHarness_Watch_ConnectionDropsMidFollow_ResumesAfterTheSnapshot(t *testing.T) {
	f := t3rpctest.New(t)
	started, _ := watchAsync(t, f)
	f.Write(t3rpctest.Chunk(t3rpctest.WaitFor(t, f.Subscribed, "subscribeThread"),
		withSession(snapshotItem(10, []map[string]any{reply("m1", "turn-1", "Hel", true)}, nil, ""), "running", "turn-1", nil)))
	updates := t3rpctest.WaitFor(t, started, "Watch").Updates
	assert.Equal(t, "Hel", t3rpctest.WaitFor(t, updates, "reply so far").Snapshot.Text)

	f.Drop()
	assert.Equal(t, reconnectingNote, t3rpctest.WaitFor(t, updates, "reconnect note").Activity.Summary)
	subID := t3rpctest.WaitFor(t, f.Subscribed, "resubscribe after the drop")
	t3rpctest.WaitFor(t, f.SubscribeIn, "first subscribe input")
	assert.Equal(t, map[string]any{"threadId": "th-1", "afterSequence": float64(10)}, t3rpctest.WaitFor(t, f.SubscribeIn, "resume input"))
	f.Write(t3rpctest.Chunk(subID,
		sequenced(11, messageSent("th-1", "m1", "assistant", "lo", true)),
		sequenced(12, messageSent("th-1", "m1", "assistant", "", false)),
		sequenced(13, sessionSet("th-1", "ready", nil, nil)),
	))

	assert.Equal(t, []harness.Update{
		{Snapshot: &harness.Snapshot{MessageID: "m1", Text: "Hello", Streaming: true}},
		{Snapshot: &harness.Snapshot{MessageID: "m1", Text: "Hello", Streaming: false}},
		{Terminal: &harness.TurnResult{State: harness.TurnDone}},
	}, drain(t, updates))
	assert.Empty(t, f.Dispatched)
}

// A restart looks for a turn by the id its message went out under.
func TestWatch_NamedTurn_FollowsThatTurnOrSaysItNeverCame(t *testing.T) {
	user := func(id string) map[string]any {
		return map[string]any{"id": id, "role": "user", "text": "go", "streaming": false, "turnId": nil, "updatedAt": "2026-10-04T08:00:00Z"}
	}
	oldReply := reply("m-old", "turn-old", "From before.", false)
	begins := []any{sequenced(11, sessionSet("th-1", "running", "turn-1", nil)), sequenced(12, sessionSet("th-1", "stopped", nil, nil))}
	tests := []struct {
		name     string
		messages []map[string]any
		orNewest bool
		then     []any
		gone     bool
		want     []string
	}{
		{"its message is there and T3 has not begun", []map[string]any{user("m-1"), oldReply, user("tr-1")}, false, begins, false, []string{""}},
		{"the thread holds nothing yet", nil, false, begins, false, []string{""}},
		{"only earlier turns are there", []map[string]any{user("m-1"), oldReply}, false, nil, true, nil},
		{"an answer that never arrived, though the turn that asked is over", []map[string]any{user("m-1"), oldReply}, true, nil, true, nil},
		{"it is over", []map[string]any{user("tr-1"), oldReply}, false, nil, false, []string{"From before.", ""}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := t3rpctest.New(t)
			h := NewHarness(Options{HTTPClient: f.Client(), RPCTimeout: 5 * time.Second})
			type answer struct {
				result harness.StartResult
				err    error
			}
			done := make(chan answer, 1)
			go func() {
				r, err := h.Watch(testCtx(t), harness.Target{Session: f.Session(), SessionID: "th-1", TurnID: "tr-1", OnlyTurn: !tt.orNewest})
				done <- answer{r, err}
			}()
			subID := t3rpctest.WaitFor(t, f.Subscribed, "subscription")
			f.Write(t3rpctest.Chunk(subID, withSession(snapshotItem(10, tt.messages, nil, ""), "ready", nil, nil)))
			if len(tt.messages) == 0 {
				subID = t3rpctest.WaitFor(t, f.Subscribed, "the next look at an empty thread")
				f.Write(t3rpctest.Chunk(subID, withSession(snapshotItem(10, []map[string]any{user("tr-1")}, nil, ""), "ready", nil, nil)))
			}
			got := <-done
			if tt.gone {
				require.ErrorIs(t, got.err, harness.ErrSessionGone)
				return
			}
			require.NoError(t, got.err)
			for _, item := range tt.then {
				f.Write(t3rpctest.Chunk(subID, item))
			}
			var texts []string
			for u := range got.result.Updates {
				text := ""
				if u.Snapshot != nil {
					text = u.Snapshot.Text
				}
				texts = append(texts, text)
			}
			assert.Equal(t, tt.want, texts)
		})
	}
}

// Protocol 1 aborts whatever is active on a thread, so a prompt is taken back only while its own turn is the active one.
func TestTakeBackAndInterruptOnlyTurn_AbortOnlyThePromptsOwnTurn(t *testing.T) {
	said := func(role, id string) map[string]any {
		return map[string]any{"id": id, "role": role, "text": "go", "streaming": false, "turnId": nil, "updatedAt": "2026-10-04T08:00:00Z"}
	}
	tests := []struct {
		name     string
		messages []map[string]any
		running  bool
		aborts   bool
	}{
		{"it is running", []map[string]any{said("user", "m-1"), said("assistant", "r-1"), said("user", "tr-1")}, true, true},
		{"it is over", []map[string]any{said("user", "tr-1"), said("assistant", "r-1")}, false, false},
		{"someone's own turn runs after it", []map[string]any{said("user", "tr-1"), said("assistant", "r-1"), said("user", "m-2")}, true, false},
	}
	check := func(t *testing.T, messages []map[string]any, running, aborts bool, stop func(h *Harness, target harness.Target) error) {
		t.Helper()
		f := t3rpctest.New(t)
		h := NewHarness(Options{HTTPClient: f.Client(), RPCTimeout: 5 * time.Second})
		done := make(chan error, 1)
		go func() {
			done <- stop(h, harness.Target{Session: f.Session(), SessionID: "th-1", TurnID: "tr-1", OnlyTurn: true})
		}()
		status := "ready"
		var turn any
		if running {
			status, turn = "running", "turn-1"
		}
		f.Write(t3rpctest.Chunk(t3rpctest.WaitFor(t, f.Subscribed, "subscription"), withSession(snapshotItem(10, messages, nil, ""), status, turn, nil)))
		if err := <-done; err != nil {
			require.ErrorIs(t, err, apperrs.ErrNotFound, "an Interrupt says its turn is over, which a Stop tried again ends on")
		}
		if !aborts {
			assert.Empty(t, f.Dispatched)
			return
		}
		assert.Equal(t, "thread.turn.interrupt", t3rpctest.WaitFor(t, f.Dispatched, "the interrupt")["type"])
	}
	for _, tt := range tests {
		t.Run("take back: "+tt.name, func(t *testing.T) {
			check(t, tt.messages, tt.running, tt.aborts, func(h *Harness, target harness.Target) error {
				_, err := h.TakeBack(testCtx(t), target)
				return err
			})
		})
		t.Run("interrupt: "+tt.name, func(t *testing.T) {
			check(t, tt.messages, tt.running, tt.aborts, func(h *Harness, target harness.Target) error { return h.Interrupt(testCtx(t), target) })
		})
	}
}

func TestInterrupt_OnlyATurnNobodyNamed_AbortsNothing(t *testing.T) {
	fake := &fakeT3Client{}
	require.ErrorIs(t, harnessWithFake(fake).Interrupt(t.Context(), harness.Target{SessionID: "th-1", OnlyTurn: true}), apperrs.ErrNotFound)
	assert.Empty(t, fake.interruptThreadID)
}
