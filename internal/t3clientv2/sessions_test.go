package t3clientv2

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/t3rpc/t3rpctest"
)

// shellRow is a thread's sidebar row as T3's shell sends it, with only what the row needs to say; the rest is noise.
func shellRow(id string, latest, activity any, items int) map[string]any {
	return map[string]any{"id": id, "projectId": "pr-1", "title": "Fix login", "latestRunId": latest, "activeRunId": nil,
		"activityRunStatus": activity, "status": "idle", "itemCount": items, "deletedAt": nil, "createdBy": "user",
		"lineage": map[string]any{"parentThreadId": nil, "relationshipToParent": nil, "rootThreadId": id}}
}

// lineRow is a running thread of parent's line on a plain instance, as a delegated task's or a fork's is.
func lineRow(id, relationship, root string) map[string]any {
	row := shellRow(id, "run-1", "running", 1)
	row["providerInstanceId"] = "claudeAgent"
	row["lineage"] = map[string]any{"parentThreadId": root, "relationshipToParent": relationship, "rootThreadId": root}
	return row
}

func TestWatchSessions_ReportsEachThreadsNewsOnceUntilClosed(t *testing.T) {
	t.Parallel()
	f, h := newFake(t, 2)
	f.ShellThreads = []any{shellRow("th-1", "run-1", nil, 4), shellRow("th-2", nil, nil, 0)}
	monitoring := shellRow("th-1", "run-2", nil, 13)
	monitoring["pendingBackgroundTasks"] = []any{map[string]any{"taskId": "task-1", "kind": "monitor", "description": "Watch the tests"}}
	updates := make(chan harness.SessionUpdate, 16)

	conn, err := h.WatchSessions(t.Context(), laptop(f), func(u harness.SessionUpdate) { updates <- u })
	require.NoError(t, err)
	subID := t3rpctest.WaitFor(t, f.ShellSubscribed, "subscribeShell")
	f.Write(t3rpctest.Chunk(subID,
		map[string]any{"kind": "thread.updated", "sequence": 2, "location": "active", "thread": shellRow("th-1", "run-1", nil, 9)},
		map[string]any{"kind": "thread.updated", "sequence": 3, "location": "active", "thread": shellRow("th-1", "run-2", "running", 10)},
		map[string]any{"kind": "thread.updated", "sequence": 4, "location": "active", "thread": shellRow("th-1", "run-2", "waiting", 12)},
		map[string]any{"kind": "thread.updated", "sequence": 5, "location": "active", "thread": monitoring},
		map[string]any{"kind": "thread.updated", "sequence": 6, "location": "active", "thread": shellRow("th-1", "run-2", nil, 14)},
		map[string]any{"kind": "thread.removed", "sequence": 7, "location": "active", "threadId": "th-2"},
	))

	want := []harness.SessionUpdate{
		{SessionID: "th-1", Latest: "run-1"},
		{SessionID: "th-2"},
		{SessionID: "th-1", Latest: "run-2", Working: true},
		{SessionID: "th-1", Latest: "run-2"},
		{SessionID: "th-1", Latest: "run-2", Background: true},
		{SessionID: "th-1", Latest: "run-2"},
		{SessionID: "th-2", Gone: true},
	}
	for i, w := range want {
		select {
		case got := <-updates:
			got.Row = harness.SessionRow{}
			assert.Equal(t, w, got, "update %d", i)
		case <-time.After(5 * time.Second):
			t.Fatalf("update %d never came", i)
		}
	}
	assert.Empty(t, updates, "the second snapshot and a row whose item count alone moved say nothing new")

	require.NoError(t, conn.Close())
	select {
	case <-conn.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("Done never fired after Close")
	}
}

func TestShellThreadUpdate_NewestRunThatNeverRan_IsNoLatest(t *testing.T) {
	t.Parallel()
	started := "2026-10-06T15:47:27.000Z"
	tests := []struct {
		name       string
		status     string
		startedAt  *string
		wantLatest string
	}{
		{"cancelled before it started, its message steered into the run before", "cancelled", nil, ""},
		{"queued behind a run still going", "queued", nil, ""},
		{"cancelled after it started", "cancelled", &started, "run-2"},
		{"completed", "completed", &started, "run-2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			run := "run-2"
			row := shellThread{ID: "th-1", LatestRunID: &run, Status: tt.status, LatestRunStartedAt: tt.startedAt}
			assert.Equal(t, harness.SessionUpdate{SessionID: "th-1", Latest: tt.wantLatest}, row.update())
		})
	}
}

func TestWatchSessions_ServerOnTheOldOrchestrator_IsRefused(t *testing.T) {
	t.Parallel()
	f, h := newFake(t, 1)
	_, err := h.WatchSessions(t.Context(), laptop(f), func(harness.SessionUpdate) {})
	require.ErrorIs(t, err, harness.ErrProtocol)
}

func TestShellUpdates_ReadsEveryKindItCarriesAndNothingElse(t *testing.T) {
	t.Parallel()
	latest, preparing := "run-3", "preparing"
	tests := []struct {
		name string
		item shellItem
		want []harness.SessionUpdate
	}{
		{"a deleted row is gone", shellItem{Kind: "thread.updated", Thread: shellThread{ID: "th-1", DeletedAt: &latest}},
			[]harness.SessionUpdate{{SessionID: "th-1", Gone: true}}},
		{"a preparing run is working", shellItem{Kind: "thread.updated", Thread: shellThread{ID: "th-1", LatestRunID: &latest, ActivityRunStatus: &preparing}},
			[]harness.SessionUpdate{{SessionID: "th-1", Latest: "run-3", Working: true}}},
		{"a project change is no thread's news", shellItem{Kind: "project.updated"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, shellUpdates(tt.item))
		})
	}
}

func TestShellThreadUpdate_RowSaysWhatAListShows(t *testing.T) {
	t.Parallel()
	var row shellThread
	require.NoError(t, json.Unmarshal([]byte(`{"id":"th-1","title":"Fix login","projectId":"pr-1","branch":"fix-login","providerInstanceId":"nexul-guest-01a2",
		"lineage":{"rootThreadId":"th-1"},"latestRunId":"run-1","activityRunStatus":"running","activityRunStartedAt":"2026-12-22T09:30:00.000Z","status":"running","pendingRuntimeRequest":{"id":"rq-1","kind":"approval"}}`), &row))

	assert.Equal(t, harness.SessionUpdate{SessionID: "th-1", Latest: "run-1", Working: true, Row: harness.SessionRow{
		Title: "Fix login", ProjectID: "pr-1", Branch: "fix-login", Asking: true, Since: time.Date(2026, 12, 22, 9, 30, 0, 0, time.UTC),
	}}, row.update())

	var idle shellThread
	require.NoError(t, json.Unmarshal([]byte(`{"title":"Fix login","projectId":"pr-1","branch":null,"activityRunStartedAt":null,"pendingRuntimeRequest":null,"providerInstanceId":"codex"}`), &idle))
	assert.Equal(t, harness.SessionRow{Title: "Fix login", ProjectID: "pr-1"}, idle.update().Row)
}

func TestWatchSessions_AChangeOnlyAListShows_SaysSo(t *testing.T) {
	t.Parallel()
	f, h := newFake(t, 2)
	f.ShellThreads = []any{shellRow("th-1", "run-1", nil, 4)}
	renamed := shellRow("th-1", "run-1", nil, 4)
	renamed["title"] = "Fix the login page"
	updates := make(chan harness.SessionUpdate, 4)

	conn, err := h.WatchSessions(t.Context(), laptop(f), func(u harness.SessionUpdate) { updates <- u })
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, conn.Close()) })
	subID := t3rpctest.WaitFor(t, f.ShellSubscribed, "subscribeShell")
	f.Write(t3rpctest.Chunk(subID, map[string]any{"kind": "thread.updated", "sequence": 2, "location": "active", "thread": renamed}))

	assert.False(t, t3rpctest.WaitFor(t, updates, "the snapshot").RowOnly)
	got := t3rpctest.WaitFor(t, updates, "the rename")
	assert.True(t, got.RowOnly)
	assert.Equal(t, "Fix the login page", got.Row.Title)
}

func TestListSessions_ReadsTheSnapshotAndHangsUp(t *testing.T) {
	t.Parallel()
	f, h := newFake(t, 2)
	f.ShellThreads = []any{shellRow("th-1", "run-1", "running", 4), shellRow("th-2", nil, nil, 0)}

	got, err := h.ListSessions(t.Context(), laptop(f))

	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.True(t, got[0].Working)
	assert.False(t, got[1].Working)
}

func TestListSessions_AThreadIsJudgedByTheRootOfItsLine(t *testing.T) {
	t.Parallel()
	f, h := newFake(t, 2)
	guest := shellRow("th-guest", "run-1", nil, 1)
	guest["providerInstanceId"] = "nexul-guest-01a2"
	byAgent := shellRow("th-launched", "run-1", "running", 1)
	byAgent["createdBy"] = "agent"
	forkedByAgent := lineRow("th-forked-by-agent", "fork", "th-1")
	forkedByAgent["createdBy"] = "agent"
	noLineage := shellRow("th-old", "run-1", "running", 1)
	delete(noLineage, "lineage")
	f.ShellThreads = []any{
		lineRow("th-delegated", "subagent", "th-guest"), lineRow("th-fork", "fork", "th-guest"), lineRow("th-orphan", "fork", "th-gone"),
		lineRow("th-own-fork", "fork", "th-1"), guest, shellRow("th-1", "run-1", nil, 1), byAgent, noLineage, forkedByAgent,
	}

	got, err := h.ListSessions(t.Context(), laptop(f))

	require.NoError(t, err)
	type judged struct {
		root                             string
		subagent, own, byAgent, byPerson bool
	}
	out := map[string]judged{}
	for _, u := range got {
		out[u.SessionID] = judged{u.Row.RootID, u.Row.Subagent, u.Row.OwnToken, u.Row.ByAgent, u.Row.ByPerson}
	}
	assert.Equal(t, map[string]judged{
		"th-delegated":       {"th-guest", true, true, false, true},
		"th-fork":            {"th-guest", false, true, false, true},
		"th-orphan":          {"", false, false, false, false},
		"th-own-fork":        {"th-1", false, false, false, true},
		"th-guest":           {"th-guest", false, true, false, true},
		"th-1":               {"th-1", false, false, false, true},
		"th-launched":        {"th-launched", false, false, true, false},
		"th-old":             {"", false, false, false, false},
		"th-forked-by-agent": {"th-1", false, false, false, false},
	}, out)
}

func TestWatchSessions_AChildThatComesLaterIsJudgedByARootSeenBefore(t *testing.T) {
	t.Parallel()
	f, h := newFake(t, 2)
	guest := shellRow("th-guest", "run-1", "running", 1)
	guest["providerInstanceId"] = "nexul-guest-01a2"
	f.ShellThreads = []any{guest}
	updates := make(chan harness.SessionUpdate, 4)
	conn, err := h.WatchSessions(t.Context(), laptop(f), func(u harness.SessionUpdate) { updates <- u })
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, conn.Close()) })
	subID := t3rpctest.WaitFor(t, f.ShellSubscribed, "subscribeShell")
	f.Write(t3rpctest.Chunk(subID, map[string]any{"kind": "thread.updated", "sequence": 2, "location": "active", "thread": lineRow("th-fork", "fork", "th-guest")}))

	t3rpctest.WaitFor(t, updates, "the snapshot")
	assert.True(t, t3rpctest.WaitFor(t, updates, "the child").Row.OwnToken)
}
