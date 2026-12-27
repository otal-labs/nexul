package traces

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	coltracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/plays"
)

const (
	owner  = "u-owner"
	member = "u-member"
	// trailID is a UUID, as every trail id is, so its trace id is its own bytes.
	trailID = "0190f2a4-0000-7000-8000-00000000abcd"
)

// ownerGate lets the owner change the instance and everyone read it, as the instance's roles do by default.
type ownerGate struct{}

func (ownerGate) RequireAnywhere(ctx context.Context, action permissions.Action) error {
	a, _ := identity.ActorFromCtx(ctx)
	if action == permissions.InstanceWrite && a.ID != owner {
		return apperrs.ErrForbidden
	}
	return nil
}

// collector is a fake OTLP/HTTP receiver that decodes each request and answers with status.
type collector struct {
	*httptest.Server
	got    chan *coltracepb.ExportTraceServiceRequest
	status int
}

func newCollector(t *testing.T, status int) *collector {
	c := &collector{got: make(chan *coltracepb.ExportTraceServiceRequest, 8), status: status}
	c.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/default/v1/traces", r.URL.Path)
		assert.Equal(t, "application/x-protobuf", r.Header.Get("Content-Type"))
		assert.Equal(t, "nexul", r.Header.Get("stream-name"))
		user, pass, _ := r.BasicAuth()
		assert.Equal(t, []string{"logs@example.com", "pw"}, []string{user, pass})
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		var req coltracepb.ExportTraceServiceRequest
		assert.NoError(t, proto.Unmarshal(body, &req))
		c.got <- &req
		w.WriteHeader(c.status)
	}))
	t.Cleanup(c.Close)
	return c
}

func newService(store *storage.Store, endpoint string) *Service {
	return NewService(Config{
		Repo: store.PlayTraces, Trails: store.PlayTrails, Gate: ownerGate{},
		Store: logging.OTLP{Endpoint: endpoint, User: "logs@example.com", Token: "pw", Stream: "nexul"},
	})
}

func as(ctx context.Context, id string) context.Context {
	return identity.WithActor(ctx, identity.Actor{ID: id})
}

// recordedTrail saves a failed two-turn run whose every step carries text that must never leave in a span.
func recordedTrail(t *testing.T, store *storage.Store) *plays.Trail {
	start := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	at := func(s int) time.Time { return start.Add(time.Duration(s) * time.Second) }
	ended := at(60)
	tr := &plays.Trail{
		ID: trailID, WorkspaceID: "workspace-default", PlayID: "play-1", PlayLabel: "Implement", TargetType: plays.TargetTicket,
		TargetID: "ticket-1", ProjectID: "project-general", ConversationID: "conv-1", StarterID: "u-alice", Via: plays.ViaWeb,
		SelectedMemoryIDs: []string{}, Provider: "claudeAgent", Model: "model-x", State: plays.TrailFailed, StartedAt: start,
		EndedAt: &ended, LastError: "stopped by alice",
		Activity: []plays.ActivityEntry{
			{Kind: harness.ActivityText, Summary: "Reading the ticket body: SECRET-TICKET-TEXT", At: at(2)},
			{Kind: harness.ActivityToolResult, CallID: "call-1", Tool: "Bash", Summary: "cat .env", Detail: `{"input":"cat .env","output":"TOKEN=SECRET-TOOL-OUTPUT"}`, At: at(10)},
			{Kind: harness.ActivityQuestion, CallID: "q-1", Summary: "Which database, alice@example.com?", At: at(15)},
			{Kind: harness.ActivityUserMessage, Summary: "Use SQLite, SECRET-PROMPT", Detail: "Use SQLite, SECRET-PROMPT", At: at(30)},
			{Kind: harness.ActivityToolCall, CallID: "call-2", Tool: "Edit a file\n<script>", Summary: "edit main.go · failed", Detail: "SECRET-ARGS", At: at(45)},
			{Kind: harness.ActivityNote, Summary: "Run stopped by alice.", At: at(60)},
		},
	}
	require.NoError(t, store.PlayTrails.CreateTrail(t.Context(), tr))
	return tr
}

func finished(t *testing.T, tr *plays.Trail) eventbus.Event {
	raw, err := json.Marshal(plays.RunFinishedEvent{RunRef: plays.RunRef{TrailID: tr.ID}, Outcome: tr.State, LastError: tr.LastError})
	require.NoError(t, err)
	return eventbus.Event{ID: "ev-1", Topic: plays.TopicRunFinished, Payload: raw}
}

func receive(t *testing.T, c *collector) *coltracepb.ExportTraceServiceRequest {
	select {
	case got := <-c.got:
		return got
	case <-time.After(5 * time.Second):
		t.Fatal("the collector received nothing")
		return nil
	}
}

func attrs(s *tracepb.Span) map[string]any {
	out := map[string]any{}
	for _, kv := range s.Attributes {
		switch v := kv.Value.Value.(type) {
		case *commonpb.AnyValue_StringValue:
			out[kv.Key] = v.StringValue
		case *commonpb.AnyValue_IntValue:
			out[kv.Key] = v.IntValue
		case *commonpb.AnyValue_BoolValue:
			out[kv.Key] = v.BoolValue
		}
	}
	return out
}

func TestSetEnabled_RefusesAMemberAndAnInstanceWithoutALogStore(t *testing.T) {
	store := migrated.Store(t)
	svc := newService(store, "http://127.0.0.1:1/api/default")

	_, err := svc.SetEnabled(as(t.Context(), member), true)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	view, err := svc.View(as(t.Context(), member))
	require.NoError(t, err)
	assert.False(t, view.Enabled, "a refused change saves nothing")
	assert.True(t, view.Available)

	_, err = newService(store, "").SetEnabled(as(t.Context(), owner), true)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	view, err = svc.View(as(t.Context(), owner))
	require.NoError(t, err)
	assert.False(t, view.Enabled)
}

func TestHandleRunFinished_SendsOneTraceOfTheRunsStructureOnlyWhileOn(t *testing.T) {
	store := migrated.Store(t)
	c := newCollector(t, http.StatusOK)
	svc := newService(store, c.URL+"/api/default")
	tr := recordedTrail(t, store)

	require.NoError(t, svc.HandleRunFinished(t.Context(), finished(t, tr)))
	assert.Empty(t, svc.queue, "off by default: nothing is built or sent")

	_, err := svc.SetEnabled(as(t.Context(), owner), true)
	require.NoError(t, err)
	require.NoError(t, svc.HandleRunFinished(t.Context(), finished(t, tr)))
	require.Len(t, svc.queue, 1)
	// Sending inline, not through Run: the collector holds the request before the client counts it as sent.
	svc.send(t.Context(), svc.batch(<-svc.queue))
	got := receive(t, c)

	require.Len(t, got.ResourceSpans, 1)
	spans := got.ResourceSpans[0].ScopeSpans[0].Spans
	byName := map[string][]*tracepb.Span{}
	for _, s := range spans {
		byName[s.Name] = append(byName[s.Name], s)
		assert.Equal(t, "0190f2a400007000800000000000abcd", hex.EncodeToString(s.TraceId), "the trace id is the trail id")
	}
	require.Len(t, byName["invoke_agent"], 1)
	root := byName["invoke_agent"][0]
	assert.Empty(t, root.ParentSpanId)
	assert.Equal(t, tracepb.Status_STATUS_CODE_ERROR, root.Status.Code)
	assert.Empty(t, root.Status.Message)
	ra := attrs(root)
	assert.Equal(t, "Implement", ra["gen_ai.agent.name"])
	assert.Equal(t, "failed", ra["nexul.run.outcome"])
	assert.Equal(t, "failed", ra["error.type"])
	assert.Equal(t, "model-x", ra["gen_ai.request.model"])
	assert.Equal(t, "ticket-1", ra["nexul.run.target.id"])
	assert.EqualValues(t, 2, ra["nexul.run.turns"])
	assert.EqualValues(t, 2, ra["nexul.run.tool_calls"])

	turns := byName["turn"]
	require.Len(t, turns, 2, "the person's message opened a second turn")
	for _, tn := range turns {
		assert.Equal(t, root.SpanId, tn.ParentSpanId)
	}
	assert.Equal(t, "question", turns[0].Events[0].Name)
	require.Len(t, byName["execute_tool Bash"], 1)
	bash := byName["execute_tool Bash"][0]
	assert.Equal(t, turns[0].SpanId, bash.ParentSpanId)
	assert.Equal(t, uint64(8*time.Second), bash.EndTimeUnixNano-bash.StartTimeUnixNano, "from the step before it to its own")
	require.Len(t, byName["execute_tool"], 1, "a tool name that is not a plain identifier never becomes a span name")
	edit := byName["execute_tool"][0]
	assert.Equal(t, "other", attrs(edit)["gen_ai.tool.name"])
	assert.Equal(t, turns[1].SpanId, edit.ParentSpanId)
	assert.Equal(t, tracepb.Status_STATUS_CODE_ERROR, edit.Status.Code)

	whole, err := protojson.Marshal(got)
	require.NoError(t, err)
	for _, text := range []string{"SECRET", "alice", "cat .env", "main.go", "Which database", "u-alice", "stopped by", "<script>"} {
		assert.NotContains(t, string(whole), text, "no step text, error text or person leaves in a span")
	}
	assert.EqualValues(t, 1, svc.settings(true).Sent)
}

func TestSend_DropsWithAReasonWhenTheStoreIsDownFullOrSwitchedOff(t *testing.T) {
	store := migrated.Store(t)
	c := newCollector(t, http.StatusServiceUnavailable)
	svc := newService(store, c.URL+"/api/default")
	tr := recordedTrail(t, store)
	ctx := as(t.Context(), owner)
	_, err := svc.SetEnabled(ctx, true)
	require.NoError(t, err)

	require.NoError(t, svc.HandleRunFinished(t.Context(), finished(t, &plays.Trail{ID: "deleted-run"})))
	assert.Empty(t, svc.queue, "a run deleted before its trace was built sends nothing")
	for range queueSize + 2 {
		require.NoError(t, svc.HandleRunFinished(t.Context(), finished(t, tr)), "a full queue never fails or holds the run")
	}
	svc.send(t.Context(), svc.batch(<-svc.queue))
	receive(t, c)
	view, err := svc.View(ctx)
	require.NoError(t, err)
	assert.Equal(t, Dropped{QueueFull: 2, Unreachable: maxBatch}, view.Dropped)
	assert.Zero(t, view.Sent)

	_, err = svc.SetEnabled(ctx, false)
	require.NoError(t, err)
	assert.Empty(t, svc.queue)
	view, err = svc.View(ctx)
	require.NoError(t, err)
	assert.EqualValues(t, queueSize-maxBatch, view.Dropped.SwitchedOff, "turning it off drops what still waits")
}

func TestRunSpans_NamesHowARunEndedByACodeNeverItsText(t *testing.T) {
	start := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name      string
		state     plays.TrailState
		lastError string
		reason    string
		code      tracepb.Status_StatusCode
		errorType any
	}{
		{"done", plays.TrailDone, "", "", tracepb.Status_STATUS_CODE_OK, nil},
		{"interrupted", plays.TrailInterrupted, "stopped by alice", "", tracepb.Status_STATUS_CODE_UNSET, nil},
		{"stalled", plays.TrailFailed, "no harness update for 15m", "", tracepb.Status_STATUS_CODE_ERROR, "stalled"},
		{"refused", plays.TrailFailed, "laptop is offline", "no_computer_ready", tracepb.Status_STATUS_CODE_ERROR, "no_computer_ready"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := &plays.Trail{ID: "run-" + tc.name, State: tc.state, LastError: tc.lastError, FailureReason: tc.reason, StartedAt: start}

			root := runSpans(tr).ScopeSpans[0].Spans[0]

			assert.Equal(t, tc.code, root.Status.Code)
			assert.Equal(t, tc.errorType, attrs(root)["error.type"])
			assert.Equal(t, tc.name == "stalled", attrs(root)["nexul.run.stalled"])
			assert.Len(t, root.TraceId, 16, "an id that is not a UUID is hashed to a trace id")
			assert.Equal(t, root.StartTimeUnixNano, root.EndTimeUnixNano, "a run with no end yet ends where it started")
		})
	}
}

func TestRoutes_AMemberReadsTheSwitchButCannotTurnItOn(t *testing.T) {
	store := migrated.Store(t)
	svc := newService(store, "http://127.0.0.1:1/api/default")
	h := NewHandler(svc).Routes()
	call := func(method, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(as(t.Context(), member), method, "/api/instance/play-traces", strings.NewReader(body))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	assert.Equal(t, http.StatusForbidden, call(http.MethodPut, `{"enabled":true}`).Code)
	got := call(http.MethodGet, "")
	require.Equal(t, http.StatusOK, got.Code)
	assert.JSONEq(t, `{"enabled":false,"available":true,"sent":0,"dropped":{"queue_full":0,"unreachable":0,"switched_off":0}}`, got.Body.String())
	assert.Equal(t, http.StatusBadRequest, call(http.MethodPut, `{`).Code)
}

func TestRunSpans_CallsFinishingOutOfOrderNeverEndBeforeTheyStart(t *testing.T) {
	start := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	at := func(s int) time.Time { return start.Add(time.Duration(s) * time.Second) }
	ended := at(20)
	// A result is written over its call in place, so the steps keep call order while At is when each result came.
	tr := &plays.Trail{ID: "run-parallel", State: plays.TrailDone, StartedAt: start, EndedAt: &ended, Activity: []plays.ActivityEntry{
		{Kind: harness.ActivityToolResult, CallID: "a", Tool: "Read", At: at(9)},
		{Kind: harness.ActivityToolResult, CallID: "b", Tool: "Grep", At: at(5)},
	}}

	for _, s := range runSpans(tr).ScopeSpans[0].Spans {
		assert.GreaterOrEqual(t, s.EndTimeUnixNano, s.StartTimeUnixNano, s.Name)
	}
}

func TestRunSpans_ATokenShapedNameIsSentAsOther(t *testing.T) {
	const token = "ghp_ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789ab"
	tr := &plays.Trail{ID: "run-token", PlayLabel: "Deploy " + token, State: plays.TrailDone, StartedAt: time.Now(), Activity: []plays.ActivityEntry{
		{Kind: harness.ActivityToolCall, CallID: "c", Tool: token, At: time.Now()},
	}}

	got := runSpans(tr)

	whole, err := protojson.Marshal(got)
	require.NoError(t, err)
	assert.NotContains(t, string(whole), token)
	spans := got.ScopeSpans[0].Spans
	assert.Equal(t, "other", attrs(spans[0])["gen_ai.agent.name"])
	assert.Equal(t, "execute_tool", spans[1].Name)
	assert.Equal(t, "other", attrs(spans[1])["gen_ai.tool.name"])
}

func TestRunSpans_Usage(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	at := func(s int) time.Time { return start.Add(time.Duration(s) * time.Second) }
	end := at(60)
	cached := int64(0)
	first := &harness.TokenUsage{InputTokens: 100, OutputTokens: 10, CachedInputTokens: &cached}
	second := &harness.TokenUsage{InputTokens: 200, OutputTokens: 20}
	kept := func(from, to int, u *harness.TokenUsage) plays.TurnUsage {
		ended := at(to)
		return plays.TurnUsage{StartedAt: at(from), EndedAt: &ended, Usage: u}
	}
	firstAttrs := map[string]any{"gen_ai.usage.input_tokens": int64(100), "gen_ai.usage.output_tokens": int64(10), "gen_ai.usage.cache_read.input_tokens": int64(0)}
	secondAttrs := map[string]any{"gen_ai.usage.input_tokens": int64(200), "gen_ai.usage.output_tokens": int64(20)}
	none := map[string]any{}
	tests := []struct {
		name  string
		total *harness.TokenUsage
		turns []plays.TurnUsage
		// want is the usage attributes of the run's span, then of each turn's.
		want []map[string]any
	}{
		{"a run from before usage was kept", nil, nil, []map[string]any{none, none, none}},
		{"a turn without a count", nil, []plays.TurnUsage{kept(1, 25, nil), kept(31, 60, second)}, []map[string]any{none, none, secondAttrs}},
		{"a harness turn a steer split", first, []plays.TurnUsage{kept(1, 60, first)}, []map[string]any{firstAttrs, none, none}},
		{"a turn whose end nobody heard", nil, []plays.TurnUsage{{StartedAt: at(1)}, kept(31, 60, second)}, []map[string]any{none, none, none}},
		{"a turn that carries on from the one before", second, []plays.TurnUsage{kept(1, 25, first),
			{StartedAt: at(31), EndedAt: &end, Usage: second, After: "pt#1", Through: "pt#2"}}, []map[string]any{secondAttrs, firstAttrs, none}},
		// The trail keeps whole seconds, so the last turn can end a moment after the run does.
		{"every turn counted", second, []plays.TurnUsage{kept(1, 25, first), kept(31, 61, second)}, []map[string]any{secondAttrs, firstAttrs, secondAttrs}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			spans := runSpans(&plays.Trail{ID: trailID, State: plays.TrailDone, StartedAt: start, EndedAt: &end, Usage: tt.total, Turns: tt.turns,
				Activity: []plays.ActivityEntry{
					{Kind: harness.ActivityText, Summary: "Reading", At: at(2)},
					{Kind: harness.ActivityUserMessage, Summary: "Go on", At: at(30)},
					{Kind: harness.ActivityText, Summary: "Done", At: at(50)},
				}}).ScopeSpans[0].Spans
			got := make([]map[string]any, 0, len(spans))
			for _, s := range spans {
				usage := map[string]any{}
				for k, v := range attrs(s) {
					if strings.HasPrefix(k, "gen_ai.usage.") {
						usage[k] = v
					}
				}
				got = append(got, usage)
			}
			assert.Equal(t, tt.want, got)
		})
	}
}
