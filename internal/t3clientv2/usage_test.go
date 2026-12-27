package t3clientv2

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/t3rpc/t3rpctest"
)

// at is a time on the fixture's day, seconds after ten.
func at(seconds string) string { return "2026-12-20T10:00:" + seconds + ".000Z" }

func startedRun(id, messageID, status string, ordinal int) map[string]any {
	r := runOf(messageID, status)
	r["id"], r["ordinal"], r["startedAt"] = id, ordinal, at("00")
	return r
}

func attemptOf(id, runID string) map[string]any { return map[string]any{"id": id, "runId": runID} }

// usageOf is a complete count of 100 in, 40 of it cached, and 10 out, with extra laid over it; a nil value drops its key.
func usageOf(extra map[string]any) map[string]any {
	u := map[string]any{"usageStatus": "complete", "usageScope": "main_agent", "inputTokens": 100, "cachedInputTokens": 40, "outputTokens": 10,
		"hasSubagents": false, "otherUsage": map[string]any{"inputTokens": 0, "outputTokens": 0}}
	for k, v := range extra {
		u[k] = v
		if v == nil {
			delete(u, k)
		}
	}
	return u
}

func turnOf(id, attemptID, driver, from, to string, usage map[string]any) map[string]any {
	t := map[string]any{"id": id, "runAttemptId": attemptID, "nativeTurnRef": map[string]any{"driver": driver}, "status": "completed",
		"startedAt": from, "completedAt": to}
	if usage != nil {
		t["turnTokenUsage"] = usage
	}
	return t
}

func nativeSubagent(runID, from string, to any) map[string]any {
	return map[string]any{"id": "sub-1", "runId": runID, "origin": "provider_native", "status": "completed", "startedAt": from, "completedAt": to}
}

func counted(in, out int64, cached *int64) *harness.TokenUsage {
	return &harness.TokenUsage{InputTokens: in, OutputTokens: out, CachedInputTokens: cached}
}

func TestWatch_Usage(t *testing.T) {
	t.Parallel()
	forty := int64(40)
	other := map[string]any{"inputTokens": 50, "outputTokens": 5}
	turn := func(usage map[string]any) []any {
		return []any{"run-attempt.created", attemptOf("a-1", runOne), "provider-turn.updated", turnOf("pt-1", "a-1", "claudeAgent", at("01"), at("30"), usage)}
	}
	codex := func(usage map[string]any) []any {
		return []any{"run-attempt.created", attemptOf("a-1", runOne), "provider-turn.updated", turnOf("pt-1", "a-1", "codex", at("01"), at("30"), usage)}
	}
	tests := []struct {
		name string
		// events are pairs of an event's type and payload, between the run's start and its end.
		events []any
		want   *harness.TokenUsage
	}{
		{"a T3 Code that sends no usage", turn(nil), nil},
		{"no attempt or turn heard of", nil, nil},
		{"a partial count", turn(usageOf(map[string]any{"usageStatus": "partial"})), nil},
		{"an unavailable count", turn(map[string]any{"usageStatus": "unavailable", "hasSubagents": false}), nil},
		{"a local command's count", turn(usageOf(map[string]any{"localCommand": true})), nil},
		{"subagents without the ledger's rest", codex(usageOf(map[string]any{"hasSubagents": true, "otherUsage": nil})), nil},
		{"Claude without the ledger's rest", turn(usageOf(map[string]any{"otherUsage": nil})), nil},
		{"a compaction without the ledger's rest", append(codex(usageOf(map[string]any{"otherUsage": nil})), "turn-item.updated",
			map[string]any{"id": "i-1", "runId": runOne, "type": "compaction", "status": "completed", "ordinal": 3}), nil},
		{"a second try nobody counted", append(turn(usageOf(nil)), "run-attempt.created", attemptOf("a-2", runOne)), nil},
		{"a second provider turn cut short", append(turn(usageOf(nil)), "provider-turn.updated",
			turnOf("pt-2", "a-1", "claudeAgent", at("31"), at("40"), usageOf(map[string]any{"usageStatus": "partial"}))), nil},
		{"a task handed to a thread of its own", append(turn(usageOf(nil)), "subagent.updated",
			map[string]any{"id": "sub-1", "runId": runOne, "origin": "app_owned", "status": "completed", "startedAt": at("02"), "completedAt": at("09")}), nil},
		{"a subagent that outlived the turn", append(turn(usageOf(map[string]any{"hasSubagents": true})), "subagent.updated",
			nativeSubagent(runOne, at("02"), at("31"))), nil},
		{"a subagent an earlier run left working", append(turn(usageOf(nil)), "subagent.updated", nativeSubagent("run-0", "2026-12-20T09:59:00.000Z", at("05"))), nil},

		{"a complete count", codex(usageOf(map[string]any{"otherUsage": nil})), counted(100, 10, &forty)},
		{"an earlier run's subagent that was done", append(turn(usageOf(nil)), "subagent.updated",
			nativeSubagent("run-0", "2026-12-20T09:58:00.000Z", "2026-12-20T09:59:00.000Z")), counted(100, 10, &forty)},
		{"subagents counted by the ledger, whose cached part is unknown", append(turn(usageOf(map[string]any{"hasSubagents": true, "otherUsage": other})),
			"subagent.updated", nativeSubagent(runOne, at("02"), at("09"))), counted(150, 15, nil)},
		{"two provider turns", append(turn(usageOf(nil)), "provider-turn.updated", turnOf("pt-2", "a-1", "claudeAgent", at("31"), at("40"), usageOf(nil))),
			counted(200, 20, func() *int64 { n := int64(80); return &n }())},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			items := []json.RawMessage{snapshotItem(1, map[string]any{"thread": map[string]any{}}), event(2, "run.created", startedRun(runOne, "m-1", "running", 1))}
			for i := 0; i+1 < len(tt.events); i += 2 {
				items = append(items, event(len(items)+1, tt.events[i].(string), tt.events[i+1]))
			}
			items = append(items, event(len(items)+1, "run.updated", startedRun(runOne, "m-1", runWaiting, 1)))
			assert.Equal(t, tt.want, endOf(t, newWatch("m-1"), items).Usage)
		})
	}
}

// endOf is the terminal result items end w's turn with.
func endOf(t *testing.T, w *watch, items []json.RawMessage) harness.TurnResult {
	t.Helper()
	got := fold(t, w, items)
	require.NotEmpty(t, got)
	require.NotNil(t, got[len(got)-1].Terminal)
	return *got[len(got)-1].Terminal
}

// A background subagent's result wakes a second run, whose count holds the rest of the subagent's tokens.
func TestWatch_Usage_OfATurnInTwoRunsReadFromASnapshot(t *testing.T) {
	t.Parallel()
	const wake = "run:thread:th-1:ordinal:2"
	snapshot := func(between string, second map[string]any) []json.RawMessage {
		return []json.RawMessage{snapshotItem(9, map[string]any{
			"thread":    map[string]any{},
			"runs":      []any{startedRun(runOne, "m-1", runCompleted, 1), startedRun("run-x", "m-x", runCompleted, 2), startedRun(wake, "m-2", runCompleted, 3)},
			"messages":  []any{map[string]any{"id": "m-2", "role": "user", "notification": map[string]any{"source": map[string]any{"kind": "background_task", "work": "subagent", "childThreadId": "th-2"}}}},
			"subagents": []any{map[string]any{"id": "sub-1", "runId": runOne, "origin": "provider_native", "status": "completed", "childThreadId": "th-2", "startedAt": at("02"), "completedAt": at("35")}},
			"attempts":  []any{attemptOf("a-1", runOne), attemptOf("a-2", wake), attemptOf("a-x", between)},
			"providerTurns": []any{
				turnOf("pt-1", "a-1", "claudeAgent", at("01"), at("30"), usageOf(map[string]any{"hasSubagents": true})),
				turnOf("pt-x", "a-x", "claudeAgent", at("30"), at("31"), usageOf(nil)),
				turnOf("pt-2", "a-2", "claudeAgent", at("36"), at("40"), second),
			},
		})}
	}
	withoutOther := func(items []json.RawMessage) []json.RawMessage {
		var item map[string]any
		require.NoError(t, json.Unmarshal(items[0], &item))
		runs := item["projection"].(map[string]any)["runs"].([]any)
		runs[1].(map[string]any)["startedAt"] = nil
		b, err := json.Marshal(item)
		require.NoError(t, err)
		return []json.RawMessage{b}
	}

	assert.Nil(t, endOf(t, newWatch("m-1"), snapshot("run-x", usageOf(nil))).Usage, "another run between them may hold part of the subagent's tokens")
	assert.Nil(t, endOf(t, newWatch("m-1"), withoutOther(snapshot("run-x", usageOf(map[string]any{"otherUsage": nil})))).Usage, "the woken run must count the subagent too")
	eighty := int64(80)
	assert.Equal(t, counted(200, 20, &eighty), endOf(t, newWatch("m-1"), withoutOther(snapshot("run-x", usageOf(nil)))).Usage)

	joined := newWatch("m-1")
	joined.usage.joined = true
	assert.Nil(t, endOf(t, joined, withoutOther(snapshot("run-x", usageOf(nil)))).Usage, "a Watch that joined at a later run missed the first ones")
}

// After a restart the run is followed by its id; only its own message's run is the turn from its first token on.
func TestWatch_AfterARestart_CountsOnlyTheTurnItFollowedFromItsStart(t *testing.T) {
	t.Parallel()
	forty := int64(40)
	for name, tt := range map[string]struct {
		messageID string
		want      *harness.TokenUsage
	}{
		"a later run of the work": {"async-answer:rq-1", nil},
		"the turn's own run":      {"nexul-tr-1", counted(100, 10, &forty)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, h := newFake(t, 2)
			done := make(chan started, 1)
			go func() {
				r, err := h.Watch(t.Context(), harness.Target{Session: laptop(f), SessionID: "th-1", TurnID: "tr-1", Seen: true, Of: "tr-1"})
				done <- started{r, err}
			}()
			f.Write(t3rpctest.Chunk(t3rpctest.WaitFor(t, f.Subscribed, "subscribeThread"), threadAt([]any{runAt(1, tt.messageID, runCompleted)}, map[string]any{
				"attempts":        []any{attemptOf("a-1", runOne)},
				"providerTurns":   []any{turnOf("pt-1", "a-1", "claudeAgent", at("01"), at("30"), usageOf(nil))},
				"nodes":           []any{map[string]any{"id": "node-1", "runId": runOne}},
				"runtimeRequests": []any{map[string]any{"id": "rq-1", "nodeId": "node-1", "status": "resolved"}},
			})))
			s := <-done
			require.NoError(t, s.err)
			_, end := drainEnd(t, s.result.Updates)
			require.NotNil(t, end)
			assert.Equal(t, tt.want, end.Usage)
		})
	}
}
