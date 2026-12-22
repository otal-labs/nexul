package t3clientv2

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/t3rpc/t3rpctest"
)

// giveUp starts a turn on th-1, or in a new worktree, and cancels it once T3 has the prompt but has not answered; it
// returns the id the prompt went out under.
func giveUp(t *testing.T, f *t3rpctest.Server, h *Harness, target harness.Target) string {
	t.Helper()
	f.Unanswered = map[string]bool{"message.dispatch": true, "orchestration.launchThread": true}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := h.StartTurn(ctx, target, "Fix login", testPrompts)
		done <- err
	}()
	id := ""
	if target.Worktree {
		id = t3rpctest.WaitFor(t, f.Launched, "launch")["initialMessage"].(map[string]any)["messageId"].(string)
	}
	if !target.Worktree {
		f.Write(t3rpctest.Chunk(t3rpctest.WaitFor(t, f.Subscribed, "subscribeThread"), threadAt([]any{}, map[string]any{"thread": map[string]any{"runtimeMode": fullAccess, "projectId": "pr-1", "modelSelection": map[string]any{"instanceId": "claudeAgent", "model": "m"}}})))
		id = t3rpctest.WaitFor(t, f.Dispatched, "message.dispatch")["messageId"].(string)
	}
	cancel()
	var unanswered *harness.UnansweredError
	require.ErrorAs(t, <-done, &unanswered, "cancelled, or its socket closed by the cancel first")
	return id
}

// takeBack takes the prompt id back from threadID, and hands over what came of it.
func takeBack(t *testing.T, f *t3rpctest.Server, h *Harness, threadID, id string, worktree bool) <-chan takenBack {
	t.Helper()
	done := make(chan takenBack, 1)
	go func() {
		marker, err := h.TakeBack(t.Context(), harness.Target{Session: laptop(f), SessionID: threadID, TurnID: strings.TrimPrefix(id, nexulMessagePrefix), Worktree: worktree, Since: "run-seen"})
		done <- takenBack{marker, err}
	}()
	return done
}

type takenBack struct {
	marker string
	err    error
}

func TestTakeBack_PromptOnAThread_StopsItsOwnRunOnlyAndWaitsForItsEnd(t *testing.T) {
	t.Parallel()
	f, h := newFake(t, 2)
	id := giveUp(t, f, h, harness.Target{Session: laptop(f), ProjectID: "pr-1", Provider: "claudeAgent", Model: "m", SessionID: "th-1"})

	typed := runAt(2, "msg-typed", "running")
	runs := []any{runOf(id, "running"), typed}
	f.Projections = map[string]any{"th-1": map[string]any{"runs": runs}}
	done := takeBack(t, f, h, "th-1", id, false)
	subID := t3rpctest.WaitFor(t, f.Subscribed, "the look for its run")
	f.Write(t3rpctest.Chunk(subID, threadAt(runs, nil)))

	stop := t3rpctest.WaitFor(t, f.Dispatched, "run.interrupt")
	assert.Equal(t, "run.interrupt", stop["type"])
	assert.Equal(t, runOne, stop["runId"], "a run someone typed in T3 meanwhile goes on")
	assert.Empty(t, done, "its last moments would read as news")
	f.Write(t3rpctest.Chunk(subID, event(3, "run.updated", runOf(id, "interrupted"))))
	got := <-done
	require.NoError(t, got.err)
	assert.Equal(t, runOne, got.marker, "what comes after it, the typed run, is still news")
}

func TestTakeBack_PromptWithANewWorktree_StopsTheRunOnceItStarts(t *testing.T) {
	t.Parallel()
	f, h := newFake(t, 2)
	f.Branches = map[string]string{"/home/me/app": "main"}
	f.Projections = map[string]any{}
	target := worktreeTarget(f)
	id := giveUp(t, f, h, target)

	done := takeBack(t, f, h, "th-new", id, true)
	subID := t3rpctest.WaitFor(t, f.Subscribed, "the look for its run")
	f.Write(t3rpctest.Chunk(subID, threadAt([]any{}, nil)))
	assert.Empty(t, f.Dispatched, "there is no run to stop yet")
	f.Projections["th-new"] = map[string]any{"runs": []any{runOf(id, "running")}}
	f.Write(t3rpctest.Chunk(subID, event(3, "run.created", runOf(id, "running"))))

	assert.Equal(t, "run.interrupt", t3rpctest.WaitFor(t, f.Dispatched, "run.interrupt")["type"])
	f.Write(t3rpctest.Chunk(subID, event(4, "run.updated", runOf(id, "interrupted"))))
	got := <-done
	require.NoError(t, got.err)
	assert.Equal(t, runOne, got.marker, "its end is no news")
}

func TestTakeBack_RunIsOverAlready_LeavesTheThreadAlone(t *testing.T) {
	t.Parallel()
	f, h := newFake(t, 2)
	done := takeBack(t, f, h, "th-1", nexulMessagePrefix+"tr-1", false)
	f.Write(t3rpctest.Chunk(t3rpctest.WaitFor(t, f.Subscribed, "the look for its run"),
		threadAt([]any{runOf(nexulMessagePrefix+"tr-1", "interrupted"), runAt(2, "msg-typed", "running")}, nil)))
	got := <-done
	require.NoError(t, got.err)
	assert.Empty(t, f.Dispatched)
}

// The run's answer went into a turn T3 made of it, and Stop looks for that answer's own id, which T3 never saw.
func TestTakeBack_TurnT3MadeOfAnAnswer_StopsOnlyOneToTheRunsOwnQuestion(t *testing.T) {
	t.Parallel()
	goneOn := make(chan struct{})
	close(goneOn)
	for name, tt := range map[string]struct {
		asker   string
		ofUntil <-chan struct{}
		stops   bool
	}{
		"the run asked":                  {runOne, nil, true},
		"a mention asked":                {"run:thread:th-1:ordinal:2", nil, false},
		"the run asked, and has gone on": {runOne, goneOn, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, h := newFake(t, 2)
			extra := map[string]any{
				"nodes":           []any{map[string]any{"id": "node-1", "runId": tt.asker}},
				"runtimeRequests": []any{map[string]any{"id": "rq-1", "nodeId": "node-1", "status": "resolved"}},
			}
			at := func(status string) []any {
				return []any{runAt(1, "nexul-tr-1", runCompleted), runAt(2, "nexul-m-1", runCompleted), runAt(3, "async-answer:rq-1", status)}
			}
			f.Projections = map[string]any{"th-1": map[string]any{"runs": at("running")}}
			done := make(chan error, 1)
			go func() {
				_, err := h.TakeBack(t.Context(), harness.Target{Session: laptop(f), SessionID: "th-1", TurnID: "tr-1-answer", Of: "tr-1", OfUntil: tt.ofUntil})
				done <- err
			}()
			f.Write(t3rpctest.Chunk(t3rpctest.WaitFor(t, f.Subscribed, "the look for its run"), threadAt(at("running"), extra)))
			if !tt.stops {
				require.ErrorIs(t, <-done, harness.ErrSessionGone)
				assert.Empty(t, f.Dispatched)
				return
			}
			subID := t3rpctest.WaitFor(t, f.Subscribed, "the look for the answer's turn")
			f.Write(t3rpctest.Chunk(subID, threadAt(at("running"), extra)))
			assert.Equal(t, "run:thread:th-1:ordinal:3", t3rpctest.WaitFor(t, f.Dispatched, "run.interrupt")["runId"])
			f.Write(t3rpctest.Chunk(subID, event(3, "run.updated", at("interrupted")[2])))
			require.NoError(t, <-done)
		})
	}
}

// Continue on a run stopped before T3 had its prompt: there is nothing to go on with, so the play starts again.
func TestStartTurn_KeptThreadThatRanNothing_IsGone(t *testing.T) {
	t.Parallel()
	f, h := newFake(t, 2)
	done := beginAs(t, h, harness.Target{Session: laptop(f), ProjectID: "pr-1", Provider: "claudeAgent", Model: "m", SessionID: "th-1", KeepSession: true}, testPrompts)
	f.Write(t3rpctest.Chunk(t3rpctest.WaitFor(t, f.Subscribed, "subscribeThread"), threadAt([]any{}, nil)))
	require.ErrorIs(t, (<-done).err, harness.ErrSessionGone)
	assert.Empty(t, f.Dispatched)
}

// The look holds back news on the thread, so it ends soon where the prompt can't be on its way any more, worktree or not.
func TestTakeBack_ThreadRanOthersButNotOurs_GivesUpSoon(t *testing.T) {
	t.Parallel()
	f, h := newFake(t, 2)
	begun := time.Now()
	done := takeBack(t, f, h, "th-1", nexulMessagePrefix+"tr-1", true)
	f.Write(t3rpctest.Chunk(t3rpctest.WaitFor(t, f.Subscribed, "the look for its run"), threadAt([]any{runOf("msg-typed", "running")}, nil)))
	require.ErrorIs(t, (<-done).err, harness.ErrSessionGone)
	assert.Less(t, time.Since(begun), arrivesWithin)
	assert.Empty(t, f.Dispatched, "someone's own run goes on")
}

func TestTakeBack_SeenMarkerIsPastIt_MovesNoMarkerBack(t *testing.T) {
	t.Parallel()
	f, h := newFake(t, 2)
	done := make(chan takenBack, 1)
	seen := runAt(2, "msg-2", runCompleted)
	go func() {
		marker, err := h.TakeBack(t.Context(), harness.Target{Session: laptop(f), SessionID: "th-1", TurnID: "tr-1", Since: seen["id"].(string)})
		done <- takenBack{marker, err}
	}()
	f.Write(t3rpctest.Chunk(t3rpctest.WaitFor(t, f.Subscribed, "the look for its run"), threadAt([]any{runOf(nexulMessagePrefix+"tr-1", "interrupted"), seen}, nil)))
	assert.Equal(t, takenBack{}, <-done)
}
