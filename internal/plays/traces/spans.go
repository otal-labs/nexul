package traces

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"time"

	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/platform/limits"
	"github.com/otal-labs/nexul/internal/platform/redact"
	"github.com/otal-labs/nexul/internal/platform/version"
	"github.com/otal-labs/nexul/internal/plays"
)

// maxAttr caps every string attribute, so one long label never makes a span the collector refuses.
const maxAttr = 128

// toolName is what a tool's name may look like to be sent; any other reads as other, so no text shapes someone's dashboards.
var toolName = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,64}$`)

// failedSuffix is how a harness marks a failed step's summary (harness.Activity.Summary).
const failedSuffix = " · failed"

type turn struct {
	start, end time.Time
	steps      []plays.ActivityEntry
}

// runSpans renders one ended trail as one trace: the run, a span per turn, and a span per tool call under its turn. It
// reads ids, kinds, tool names and times only, never a step's summary or detail, the run's error text or who started it.
func runSpans(t *plays.Trail) *tracepb.ResourceSpans {
	end := t.StartedAt
	if t.EndedAt != nil && t.EndedAt.After(end) {
		end = *t.EndedAt
	}
	turns := splitTurns(t.Activity, t.StartedAt, end)
	traceID := traceIDOf(t.ID)
	root := &tracepb.Span{
		TraceId: traceID, SpanId: spanID(t.ID, "run"), Name: "invoke_agent", Kind: tracepb.Span_SPAN_KIND_CLIENT,
		StartTimeUnixNano: nanos(t.StartedAt), EndTimeUnixNano: nanos(end), Status: runStatus(t),
	}
	spans := []*tracepb.Span{root}
	tools, questions := 0, 0
	for i, tn := range turns {
		ts := &tracepb.Span{
			TraceId: traceID, SpanId: spanID(t.ID, fmt.Sprintf("turn/%d", i)), ParentSpanId: root.SpanId, Name: "turn",
			Kind: tracepb.Span_SPAN_KIND_INTERNAL, StartTimeUnixNano: nanos(tn.start), EndTimeUnixNano: nanos(tn.end),
		}
		turnTools := 0
		prev := tn.start
		for j, a := range tn.steps {
			at := clamp(a.At, tn.start, tn.end)
			switch a.Kind {
			case harness.ActivityToolCall, harness.ActivityToolResult:
				spans = append(spans, toolSpan(traceID, spanID(t.ID, fmt.Sprintf("turn/%d/step/%d", i, j)), ts.SpanId, a, clamp(prev, tn.start, at), at))
				turnTools++
			case harness.ActivityQuestion:
				ts.Events = append(ts.Events, &tracepb.Span_Event{TimeUnixNano: nanos(at), Name: "question"})
				questions++
			}
			if at.After(prev) {
				prev = at
			}
		}
		tools += turnTools
		until := time.Time{}
		if i+1 < len(turns) {
			until = turns[i+1].start
		}
		ts.Attributes = append([]*commonpb.KeyValue{intAttr("nexul.turn.index", i), intAttr("nexul.turn.tool_calls", turnTools)},
			usageAttrs(turnUsage(t.Turns, tn.start, until))...)
		spans = append(spans, ts)
	}
	root.Attributes = append(runAttrs(t, len(turns), tools, questions), usageAttrs(t.Usage)...)
	return &tracepb.ResourceSpans{
		Resource: &resourcepb.Resource{Attributes: []*commonpb.KeyValue{
			strAttr("service.name", "nexul-plays"), strAttr("service.version", version.Version),
		}},
		ScopeSpans: []*tracepb.ScopeSpans{{Scope: &commonpb.InstrumentationScope{Name: "nexul/plays"}, Spans: spans}},
	}
}

// splitTurns cuts a run's steps into turns: a message the person sent opens the next one, unless the turn has no steps yet.
func splitTurns(steps []plays.ActivityEntry, start, end time.Time) []turn {
	turns := []turn{{start: start}}
	for _, a := range steps {
		cur := &turns[len(turns)-1]
		if a.Kind == harness.ActivityUserMessage && len(cur.steps) > 0 {
			at := clamp(a.At, cur.start, end)
			cur.end = at
			turns = append(turns, turn{start: at})
			cur = &turns[len(turns)-1]
		}
		cur.steps = append(cur.steps, a)
	}
	turns[len(turns)-1].end = end
	return turns
}

// turnUsage is what the harness turns between from and until used (until zero for the run's last turn), nil when one of
// them has no complete count of its own or runs past either end: one that carries on from a turn before holds some of that
// turn's tokens, and a steer or a message typed in the harness splits a harness turn.
func turnUsage(kept []plays.TurnUsage, from, until time.Time) *harness.TokenUsage {
	var counts []*harness.TokenUsage
	for _, k := range kept {
		if !until.IsZero() && !k.StartedAt.Before(until) || k.EndedAt != nil && !k.EndedAt.After(from) {
			continue
		}
		if k.After != "" || k.StartedAt.Before(from) || k.EndedAt == nil || !until.IsZero() && k.EndedAt.After(until) {
			return nil
		}
		counts = append(counts, k.Usage)
	}
	return harness.SumUsage(counts)
}

// usageAttrs is none for an unknown count, so a missing number never reads as zero.
func usageAttrs(u *harness.TokenUsage) []*commonpb.KeyValue {
	if u == nil {
		return nil
	}
	attrs := []*commonpb.KeyValue{int64Attr("gen_ai.usage.input_tokens", u.InputTokens), int64Attr("gen_ai.usage.output_tokens", u.OutputTokens)}
	if u.CachedInputTokens != nil {
		attrs = append(attrs, int64Attr("gen_ai.usage.cache_read.input_tokens", *u.CachedInputTokens))
	}
	return attrs
}

// toolSpan times a call from the step before it to its own last update, since a trail keeps only when each step last
// changed; a result is written over its call, so one that came before an earlier call's starts at its own time.
func toolSpan(traceID, id, parent []byte, a plays.ActivityEntry, start, end time.Time) *tracepb.Span {
	name, tool := "execute_tool", "other"
	if toolName.MatchString(a.Tool) && !secret(a.Tool) {
		name, tool = name+" "+a.Tool, a.Tool
	}
	attrs := []*commonpb.KeyValue{strAttr("gen_ai.operation.name", "execute_tool"), strAttr("gen_ai.tool.name", tool)}
	if a.CallID != "" {
		attrs = append(attrs, strAttr("gen_ai.tool.call.id", a.CallID))
	}
	s := &tracepb.Span{
		TraceId: traceID, SpanId: id, ParentSpanId: parent, Name: name, Kind: tracepb.Span_SPAN_KIND_INTERNAL,
		StartTimeUnixNano: nanos(start), EndTimeUnixNano: nanos(end), Attributes: attrs,
	}
	if strings.HasSuffix(a.Summary, failedSuffix) {
		s.Attributes = append(s.Attributes, strAttr("error.type", "tool_error"))
		s.Status = &tracepb.Status{Code: tracepb.Status_STATUS_CODE_ERROR}
	}
	return s
}

// secret reports a name the trail masker would hide, since a span leaves without passing it.
func secret(s string) bool {
	_, n := redact.Secrets(s)
	return n > 0
}

func clean(s string) string {
	if secret(s) {
		return ""
	}
	return s
}

func runAttrs(t *plays.Trail, turns, tools, questions int) []*commonpb.KeyValue {
	attrs := []*commonpb.KeyValue{
		strAttr("gen_ai.operation.name", "invoke_agent"),
		strAttr("gen_ai.agent.id", t.PlayID),
		strAttr("gen_ai.agent.name", cmp.Or(clean(t.PlayLabel), "other")),
		strAttr("nexul.run.id", t.ID),
		strAttr("nexul.run.outcome", string(t.State)),
		strAttr("nexul.run.via", string(t.Via)),
		strAttr("nexul.run.target.type", string(t.TargetType)),
		strAttr("nexul.run.target.id", t.TargetID),
		strAttr("nexul.workspace.id", t.WorkspaceID),
		strAttr("nexul.project.id", t.ProjectID),
		intAttr("nexul.run.turns", turns),
		intAttr("nexul.run.tool_calls", tools),
		intAttr("nexul.run.questions", questions),
		{Key: "nexul.run.stalled", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_BoolValue{BoolValue: t.Stalled()}}},
	}
	if t.ConversationID != "" {
		attrs = append(attrs, strAttr("gen_ai.conversation.id", t.ConversationID))
	}
	if t.Model != "" {
		attrs = append(attrs, strAttr("gen_ai.request.model", t.Model))
	}
	if t.Provider != "" {
		attrs = append(attrs, strAttr("nexul.run.provider", t.Provider))
	}
	if e := errorType(t); e != "" {
		attrs = append(attrs, strAttr("error.type", e))
	}
	return attrs
}

// errorType names why a failed run failed by a code, never its error text, which can name a person or quote a tool.
func errorType(t *plays.Trail) string {
	switch {
	case t.State != plays.TrailFailed:
		return ""
	case t.Stalled():
		return "stalled"
	case t.FailureReason != "":
		return t.FailureReason
	}
	return "failed"
}

func runStatus(t *plays.Trail) *tracepb.Status {
	switch t.State {
	case plays.TrailDone:
		return &tracepb.Status{Code: tracepb.Status_STATUS_CODE_OK}
	case plays.TrailFailed:
		return &tracepb.Status{Code: tracepb.Status_STATUS_CODE_ERROR}
	}
	return &tracepb.Status{}
}

// traceIDOf is the trail id's own 16 bytes, so a run's trace is found by its id; any other id is hashed.
func traceIDOf(trailID string) []byte {
	if b, err := hex.DecodeString(strings.ReplaceAll(trailID, "-", "")); err == nil && len(b) == 16 {
		return b
	}
	sum := sha256.Sum256([]byte(trailID))
	return sum[:16]
}

// spanID is fixed by the run and the span's place in it, so a run sent twice repeats its spans instead of adding new ones.
func spanID(trailID, key string) []byte {
	sum := sha256.Sum256([]byte(trailID + "\x00" + key))
	return sum[:8]
}

func clamp(at, lo, hi time.Time) time.Time {
	if at.Before(lo) {
		return lo
	}
	if at.After(hi) {
		return hi
	}
	return at
}

func nanos(t time.Time) uint64 {
	if t.IsZero() {
		return 0
	}
	return uint64(t.UnixNano()) //nolint:gosec // a run's times are after 1970
}

func strAttr(k, v string) *commonpb.KeyValue {
	return &commonpb.KeyValue{Key: k, Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: limits.CutBytes(v, maxAttr)}}}
}

func intAttr(k string, v int) *commonpb.KeyValue { return int64Attr(k, int64(v)) }

func int64Attr(k string, v int64) *commonpb.KeyValue {
	return &commonpb.KeyValue{Key: k, Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_IntValue{IntValue: v}}}
}
