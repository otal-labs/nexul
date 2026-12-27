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

// turnOf is the first turn of its provider thread; nth moves it.
func turnOf(id, attemptID, driver, from, to string, usage map[string]any) map[string]any {
	t := map[string]any{"id": id, "runAttemptId": attemptID, "nativeTurnRef": map[string]any{"driver": driver}, "status": "completed",
		"startedAt": from, "completedAt": to, "ordinal": 1, "providerThreadId": "pth-1"}
	if usage != nil {
		t["turnTokenUsage"] = usage
	}
	return t
}

// nth gives a provider turn its place on its provider thread, which T3 counts from 1.
func nth(ordinal int, turn map[string]any) map[string]any {
	turn["ordinal"] = ordinal
	return turn
}

// settled is the provider thread as T3 sends it at a turn's end, with the background tasks still going then.
func settled(at string, tasks ...any) map[string]any {
	return map[string]any{"id": "pth-1", "updatedAt": at, "pendingBackgroundTasks": append([]any{}, tasks...)}
}

// moreHistory marks a snapshot as a window that leaves older history out.
func moreHistory(t *testing.T, raw json.RawMessage) json.RawMessage {
	t.Helper()
	var item map[string]any
	require.NoError(t, json.Unmarshal(raw, &item))
	item["hasMoreHistory"] = true
	b, err := json.Marshal(item)
	require.NoError(t, err)
	return b
}

// alone is what a run whose only turn ended so may show: a count that carries on from a turn before is not all its own.
func alone(end harness.TurnResult) *harness.TokenUsage {
	if end.UsageAfter != "" {
		return nil
	}
	return end.Usage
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
		{"a second provider turn after one that left a task going", append(turn(usageOf(nil)), "provider-turn.updated",
			nth(2, turnOf("pt-2", "a-1", "claudeAgent", at("31"), at("40"), usageOf(nil))),
			"provider-thread.updated", settled(at("30"), map[string]any{"taskId": "task-1", "kind": "command"}),
			"provider-thread.updated", settled(at("33"))), nil},
		{"a second provider turn cut short", append(turn(usageOf(nil)), "provider-turn.updated",
			nth(2, turnOf("pt-2", "a-1", "claudeAgent", at("31"), at("40"), usageOf(map[string]any{"usageStatus": "partial"})))), nil},
		{"a task handed to a thread of its own", append(turn(usageOf(nil)), "subagent.updated",
			map[string]any{"id": "sub-1", "runId": runOne, "origin": "app_owned", "status": "completed", "startedAt": at("02"), "completedAt": at("09")}), nil},
		{"a subagent that outlived the turn", append(turn(usageOf(map[string]any{"hasSubagents": true})), "subagent.updated",
			nativeSubagent(runOne, at("02"), at("31"))), nil},

		{"a complete count", codex(usageOf(map[string]any{"otherUsage": nil})), counted(100, 10, &forty)},
		{"subagents counted by the ledger, whose cached part is unknown", append(turn(usageOf(map[string]any{"hasSubagents": true, "otherUsage": other})),
			"subagent.updated", nativeSubagent(runOne, at("02"), at("09"))), counted(150, 15, nil)},
		{"two provider turns", append(turn(usageOf(nil)), "provider-turn.updated", nth(2, turnOf("pt-2", "a-1", "claudeAgent", at("31"), at("40"), usageOf(nil))),
			"provider-thread.updated", settled(at("30"))),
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
			assert.Equal(t, tt.want, alone(endOf(t, newWatch("m-1"), items)))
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
	snapshot := func(place int, tasks []any, second map[string]any) []json.RawMessage {
		return []json.RawMessage{snapshotItem(9, map[string]any{
			"thread":          map[string]any{},
			"runs":            []any{startedRun(runOne, "m-1", runCompleted, 1), startedRun(wake, "m-2", runCompleted, 2)},
			"messages":        []any{map[string]any{"id": "m-2", "role": "user", "notification": map[string]any{"source": map[string]any{"kind": "background_task", "work": "subagent", "childThreadId": "th-2"}}}},
			"subagents":       []any{map[string]any{"id": "sub-1", "runId": runOne, "origin": "provider_native", "status": "completed", "childThreadId": "th-2", "startedAt": at("02"), "completedAt": at("35")}},
			"attempts":        []any{attemptOf("a-1", runOne), attemptOf("a-2", wake)},
			"providerThreads": []any{settled(at("30"), tasks...)},
			"providerTurns": []any{
				turnOf("pt-1", "a-1", "claudeAgent", at("01"), at("30"), usageOf(map[string]any{"hasSubagents": true})),
				nth(place, turnOf("pt-2", "a-2", "claudeAgent", at("36"), at("40"), second)),
			},
		})}
	}
	assert.Nil(t, endOf(t, newWatch("m-1"), snapshot(3, nil, usageOf(nil))).Usage, "another turn between them may hold part of the subagent's tokens")
	assert.Nil(t, endOf(t, newWatch("m-1"), snapshot(2, nil, usageOf(map[string]any{"otherUsage": nil}))).Usage, "the woken run must count the subagent too")
	assert.Nil(t, endOf(t, newWatch("m-1"), snapshot(2, []any{map[string]any{"taskId": "task-1"}}, usageOf(nil))).Usage, "the task's empty result takes tokens with it")
	eighty := int64(80)
	end := endOf(t, newWatch("m-1"), snapshot(2, nil, usageOf(nil)))
	assert.Equal(t, counted(200, 20, &eighty), end.Usage)
	assert.Equal(t, []string{"", ""}, []string{end.UsageAfter, end.UsageThrough}, "the list at the last turn's end was never heard")
}

func TestWatch_Usage_NamesTheTurnItsLedgerCarriesOnFrom(t *testing.T) {
	t.Parallel()
	window := func(items ...any) json.RawMessage {
		return moreHistory(t, snapshotItem(200, map[string]any{"thread": map[string]any{}, "runs": []any{startedRun(runOne, "m-1", runWaiting, 1)}, "turnItems": items,
			"attempts": []any{attemptOf("a-1", runOne)}, "providerThreads": []any{settled(at("30"))},
			"providerTurns": []any{nth(5, turnOf("pt-1", "a-1", "claudeAgent", at("01"), at("30"), usageOf(nil)))}}))
	}
	end := endOf(t, newWatch("m-1"), []json.RawMessage{window(map[string]any{"id": "i-1", "runId": runOne, "type": "user_message", "messageId": "m-1", "ordinal": 9})})
	forty := int64(40)
	assert.Equal(t, counted(100, 10, &forty), end.Usage, "a window that reaches back to the turn's own message holds all of it")
	assert.Equal(t, []string{"pth-1#4", "pth-1#5"}, []string{end.UsageAfter, end.UsageThrough})
}

// After a restart the run is followed by its id; only its own message's run is the turn from its first token on.
func TestWatch_AfterARestart_CountsOnlyTheTurnItFollowedFromItsStart(t *testing.T) {
	t.Parallel()
	forty := int64(40)
	for name, tt := range map[string]struct {
		messageID, version, cli string
		want                    *harness.TokenUsage
		through                 string
	}{
		"a later run of the work":               {"async-answer:rq-1", "0.1.17", "", nil, ""},
		"a T3 Code that counts some twice":      {"nexul-tr-1", "0.1.16", "", nil, ""},
		"a nightly from before 0.1.17 was done": {"nexul-tr-1", "0.1.17-nightly.20261212.6100", "", nil, ""},
		"the turn's own run":                    {"nexul-tr-1", "0.1.17", "", counted(100, 10, &forty), "pth-1#1"},
		"a Claude that restarts its ledger":     {"nexul-tr-1", "0.1.17", "2.1.279", counted(100, 10, &forty), ""},
		"a later nightly":                       {"nexul-tr-1", "0.1.19-nightly.20261227.6872", "", counted(100, 10, &forty), "pth-1#1"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, h := newFake(t, 2)
			f.Version, f.ProviderVersion = tt.version, tt.cli
			done := make(chan started, 1)
			go func() {
				r, err := h.Watch(t.Context(), harness.Target{Session: laptop(f), SessionID: "th-1", Provider: "claudeAgent", TurnID: "tr-1", Seen: true, Of: "tr-1"})
				done <- started{r, err}
			}()
			f.Write(t3rpctest.Chunk(t3rpctest.WaitFor(t, f.Subscribed, "subscribeThread"), threadAt([]any{runAt(1, tt.messageID, runCompleted)}, map[string]any{
				"providerThreads": []any{settled(at("30"))},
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
			assert.Equal(t, tt.through, end.UsageThrough)
		})
	}
}

// What T3 leaves out of a snapshot's window, or spent before the turn, must never end up in a number.
func TestWatch_Usage_TokensTheTurnCannotVouchFor(t *testing.T) {
	t.Parallel()
	const wake = "run:thread:th-1:ordinal:2"
	other := map[string]any{"inputTokens": 50, "outputTokens": 5}
	run := func(status string) map[string]any { return startedRun(runOne, "m-1", status, 1) }
	fresh := snapshotItem(1, map[string]any{"thread": map[string]any{}})
	started := []json.RawMessage{fresh, event(2, "run.created", run("running")), event(3, "run-attempt.created", attemptOf("a-1", runOne))}
	counted := nth(2, turnOf("pt-1", "a-1", "claudeAgent", at("01"), at("30"), usageOf(map[string]any{"otherUsage": other})))
	window := func(p map[string]any) json.RawMessage {
		p["thread"] = map[string]any{}
		return moreHistory(t, snapshotItem(200, p))
	}
	tests := []struct {
		name  string
		items []json.RawMessage
	}{
		{"an earlier run's subagent worked into the turn, and the reconnect's window lacks that run", append(started,
			event(4, "subagent.updated", nativeSubagent("run-0", "2026-12-20T09:59:00.000Z", at("05"))),
			window(map[string]any{"runs": []any{run(runWaiting)}, "attempts": []any{attemptOf("a-1", runOne)}, "providerTurns": []any{counted}}))},
		{"the turn handed work to another thread, and the reconnect's window holds only the run it woke", append(started,
			event(4, "provider-turn.updated", nth(1, turnOf("pt-1", "a-1", "claudeAgent", at("01"), at("10"), usageOf(nil)))),
			event(5, "subagent.updated", map[string]any{"id": "sub-1", "runId": runOne, "origin": "app_owned", "status": "completed", "childThreadId": "th-2",
				"startedAt": at("02"), "completedAt": at("20"), "completionDelivery": map[string]any{"state": "pending"}}),
			event(6, "run.updated", run(runCompleted)),
			window(map[string]any{
				"runs":          []any{run(runCompleted), startedRun(wake, "m-2", runCompleted, 2)},
				"messages":      []any{map[string]any{"id": "m-2", "role": "user", "delegatedCompletion": map[string]any{"parentRunId": runOne}}},
				"attempts":      []any{attemptOf("a-2", wake)},
				"providerTurns": []any{nth(2, turnOf("pt-2", "a-2", "claudeAgent", at("21"), at("40"), usageOf(nil)))},
			}))},
		{"Nexul restarted in a run whose compaction is older than the window", []json.RawMessage{
			window(map[string]any{"runs": []any{run(runWaiting)}, "attempts": []any{attemptOf("a-1", runOne)},
				"providerTurns": []any{nth(1, turnOf("pt-1", "a-1", "codex", at("01"), at("30"), usageOf(map[string]any{"otherUsage": nil})))}})}},
		{"a subagent ended between the turn before and this one", append(started,
			event(4, "provider-turn.updated", nth(1, turnOf("pt-0", "a-0", "claudeAgent", "2026-12-20T09:57:00.000Z", "2026-12-20T09:58:30.000Z", usageOf(nil)))),
			event(5, "subagent.updated", nativeSubagent("run-0", "2026-12-20T09:58:00.000Z", "2026-12-20T09:59:59.000Z")),
			event(6, "provider-turn.updated", counted), event(7, "run.updated", run(runWaiting)))},
		{"the turn before was stopped, and Claude's restored ledger still holds it", append(started,
			event(4, "provider-turn.updated", nth(1, turnOf("pt-0", "a-0", "claudeAgent", "2026-12-20T09:57:00.000Z", "2026-12-20T09:58:30.000Z",
				map[string]any{"usageStatus": "unavailable", "hasSubagents": false}))),
			event(5, "provider-turn.updated", counted), event(6, "run.updated", run(runWaiting)))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Nil(t, alone(endOf(t, newWatch("m-1"), tt.items)))
		})
	}
}

// T3 drops the empty result a leftover task brings when the session is resumed, and the tokens up to it with it, so a turn
// that ended with one still going keeps its own count but nothing carries on from it.
func TestWatch_Usage_NothingCarriesOnFromATurnThatLeftATaskGoing(t *testing.T) {
	t.Parallel()
	task := map[string]any{"taskId": "task-1", "kind": "command"}
	for name, tt := range map[string]struct {
		threads []map[string]any
		through string
	}{
		"a task still going":           {[]map[string]any{settled(at("30"), task)}, ""},
		"a task that ended since":      {[]map[string]any{settled(at("30"), task), settled(at("33"))}, ""},
		"a list from before the end":   {[]map[string]any{settled(at("20"))}, ""},
		"no task at the end of a turn": {[]map[string]any{settled(at("20"), task), settled(at("30"))}, "pth-1#1"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			items := []json.RawMessage{snapshotItem(1, map[string]any{"thread": map[string]any{}}), event(2, "run.created", startedRun(runOne, "m-1", "running", 1)),
				event(3, "run-attempt.created", attemptOf("a-1", runOne)), event(4, "provider-turn.updated", turnOf("pt-1", "a-1", "claudeAgent", at("01"), at("30"), usageOf(nil)))}
			for _, th := range tt.threads {
				items = append(items, event(len(items)+1, "provider-thread.updated", th))
			}
			end := endOf(t, newWatch("m-1"), append(items, event(len(items)+1, "run.updated", startedRun(runOne, "m-1", runWaiting, 1))))
			forty := int64(40)
			assert.Equal(t, counted(100, 10, &forty), end.Usage)
			assert.Equal(t, tt.through, end.UsageThrough)
		})
	}
}
