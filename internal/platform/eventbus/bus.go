package eventbus

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
)

var (
	ErrClosed       = errors.New("eventbus: closed")
	ErrDrainTimeout = errors.New("eventbus: drain timeout")
)

// SubscriberBuffer is how many events may wait for one subscriber before a publish to it blocks, counted apart for those
// the outbox relay hands over. It has no more rows of a topic than this in flight, so its publishes never do.
const SubscriberBuffer = 256

// LogRetention is how long a published outbox row and a handler's receipt are kept, unless the event has a dead letter.
const LogRetention = 45 * 24 * time.Hour

// ReplayRetention is how long after the event they are kept when it has one, so a handler that keeps failing can't grow
// the log without end.
const ReplayRetention = 180 * 24 * time.Hour

// Event is the envelope every message carries. ID and TraceID
// are time-sortable UUIDv7s so consumers can dedupe and correlate.
type Event struct {
	ID        string          `json:"id"`
	TraceID   string          `json:"trace_id"`
	Topic     string          `json:"topic"`
	Timestamp time.Time       `json:"timestamp"`
	Payload   json.RawMessage `json:"payload"`
	// HeldTo are the ask-first tools of the token whose call wrote the event; work it sets off is held to them (ADR 0236).
	HeldTo []string `json:"held_to,omitempty"`
	// Narrowed marks an event a play run held to a narrowed toolset caused; it starts no auto play (ADR 0250).
	Narrowed bool `json:"narrowed,omitempty"`
	// Audience are the only people the event's live frame may reach, for a payload made with ToPeople; never sent anywhere.
	Audience []string `json:"-"`
	// Logged marks an event delivered from its row in the event log, not published straight on the bus.
	Logged bool `json:"-"`
}

type heldToKey struct{}

// WithHeldTo marks ctx as acting for a token that asks before tools, so every event written under it carries them; a
// list already on ctx is kept, so a chain of work only ever gains asks.
func WithHeldTo(ctx context.Context, tools []string) context.Context {
	if len(tools) == 0 {
		return ctx
	}
	held := slices.Concat(HeldTo(ctx), tools)
	slices.Sort(held)
	return context.WithValue(ctx, heldToKey{}, slices.Compact(held))
}

// HeldProject marks a project in a held-to list, which carries a token's projects down a chain beside its ask-first
// tools (ADR 0249).
const HeldProject = "project:"

// HeldToProjects reports whether ctx acts for a token held to projects.
func HeldToProjects(ctx context.Context) bool {
	return slices.ContainsFunc(HeldTo(ctx), func(e string) bool { return strings.HasPrefix(e, HeldProject) })
}

// HeldDoc marks a doc in a held-to list: work held to one reads and writes that doc over MCP and no other record (ADR 0343).
const HeldDoc = "doc:"

// HeldDocs returns the docs ctx is held to, or none.
func HeldDocs(ctx context.Context) []string {
	var ids []string
	for _, e := range HeldTo(ctx) {
		if id, ok := strings.CutPrefix(e, HeldDoc); ok {
			ids = append(ids, id)
		}
	}
	return ids
}

// HeldTo returns the ask-first tools ctx acts under, or none.
func HeldTo(ctx context.Context) []string {
	t, _ := ctx.Value(heldToKey{}).([]string)
	return t
}

type narrowedKey struct{}

// WithNarrowed marks ctx as acting for a run held to a narrowed toolset, so every event written under it says so; a
// mark already on ctx is kept, so a chain of work set off by such a run never loses it.
func WithNarrowed(ctx context.Context, narrowed bool) context.Context {
	if !narrowed {
		return ctx
	}
	return context.WithValue(ctx, narrowedKey{}, true)
}

// Narrowed reports whether ctx acts for a run held to a narrowed toolset.
func Narrowed(ctx context.Context) bool {
	n, _ := ctx.Value(narrowedKey{}).(bool)
	return n
}

// Handler processes a single event; ErrRetryable/ErrFatal route it, anything else is treated as retryable.
type Handler func(ctx context.Context, ev Event) error

// OutboxEvent is what a domain mutation hands its repo to write to the outbox table in the same transaction.
type OutboxEvent struct {
	ID      string
	Topic   string
	Payload any
}

// Middleware wraps a Handler. The stack is composed with Chain; each
// middleware runs its inner handler and may transform errors or short-circuit.
type Middleware func(Handler) Handler

// Chain composes middleware outermost-first: ms[0] is the first to see the event.
func Chain(h Handler, ms ...Middleware) Handler {
	for i := len(ms) - 1; i >= 0; i-- {
		h = ms[i](h)
	}
	return h
}

// MembersOnly reports a payload marked "members_only": only the people it concerns see it, never an integration or automation.
func MembersOnly(payload []byte) bool {
	var p struct {
		MembersOnly bool `json:"members_only"`
	}
	return json.Unmarshal(payload, &p) == nil && p.MembersOnly
}
