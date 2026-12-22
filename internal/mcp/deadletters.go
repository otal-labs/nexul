package mcp

import (
	"context"
	"encoding/json"
	"maps"
	"reflect"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus/deadletter"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// anywhereGate is the instance-level permission check (ADR 0087): the caller holds the action in any workspace.
type anywhereGate interface {
	RequireAnywhere(ctx context.Context, action permissions.Action) error
}

// PayloadReader prepares, for one list, what the caller on its ctx may see of each payload: false when nothing, and an
// error when their access could not be read.
type PayloadReader func(ctx context.Context) func(topic string, payload json.RawMessage) (json.RawMessage, bool, error)

// What a dead letter says in place of the rest of its payload.
const (
	withheldNote = "only ids and the error, which may name things, are shown: what the event is about is gone, private to its members, or not yours to read"
	cutNote      = "part of the payload is left out: it is gone, private to its members, or not yours to read"
	unreadNote   = "only ids and the error, which may name things, are shown: your access to what the event is about could not be read just now; list it again"
)

// deadLetterResult is a dead letter as the model reads it: the payload as JSON, not base64 bytes.
type deadLetterResult struct {
	ID        string          `json:"id"`
	Topic     string          `json:"topic"`
	Payload   json.RawMessage `json:"payload"`
	Withheld  string          `json:"withheld,omitempty"`
	Error     string          `json:"error"`
	Attempts  int             `json:"attempts"`
	CreatedAt time.Time       `json:"created_at"`
}

// DeadLetterStore is the dead-letter store with the count dead_letter_list pages against.
type DeadLetterStore interface {
	deadletter.Storer
	Count(ctx context.Context) (int, error)
}

type deadLetterListIn struct {
	mcptool.PageArgs
}

type deadLetterReplayIn struct {
	ID string `json:"id" jsonschema:"The dead letter's id, from dead_letter_list."`
}

// deadLetterTools read and replay every domain's failed events, so they take instance:read and instance:write. That says
// nothing about what an event holds, a private message for one, so reads decides whose payload is shown.
func deadLetterTools(store DeadLetterStore, pub deadletter.Publisher, gate anywhereGate, reads PayloadReader) []mcptool.Tool {
	return []mcptool.Tool{
		mcptool.New("dead_letter_list", "List dead letters",
			"Lists events that exhausted their retries or failed permanently, newest first, with each one's error "+
				"and payload, cut to its ids when you cannot read what it is about. Use it to diagnose a failure, then "+
				"dead_letter_replay to retry one once the cause is fixed. Needs instance:read in any workspace.",
			mcptool.Hints{ReadOnly: true, Local: true},
			func(ctx context.Context, in deadLetterListIn) (any, error) {
				if err := gate.RequireAnywhere(ctx, permissions.InstanceRead); err != nil {
					return nil, err
				}
				w := in.Window()
				letters, err := store.List(ctx, w.Limit, w.Offset)
				if err != nil {
					return nil, err
				}
				total, err := store.Count(ctx)
				if err != nil {
					return nil, err
				}
				readable := func(string, json.RawMessage) (json.RawMessage, bool, error) { return nil, false, nil }
				if reads != nil {
					readable = reads(ctx)
				}
				return mcptool.PageOf(shapeDeadLetters(ctx, letters, readable), total, w), nil
			}),
		mcptool.New("dead_letter_replay", "Replay dead letter",
			"Republishes a dead letter to its original topic and removes it from the store, so every consumer of "+
				"that topic runs again. Use it only after fixing what made the event fail; dead_letter_list shows the "+
				"error. Needs instance:write in any workspace.",
			mcptool.Hints{},
			func(ctx context.Context, in deadLetterReplayIn) (any, error) {
				if err := gate.RequireAnywhere(ctx, permissions.InstanceWrite); err != nil {
					return nil, err
				}
				if err := deadletter.Replay(ctx, store, pub, in.ID); err != nil {
					return nil, err
				}
				return map[string]any{"id": in.ID, "replayed": true}, nil
			}),
	}
}

// shapeDeadLetters renders payloads as JSON, falling back to a JSON string for a payload that is not JSON, and cuts one
// the caller may not read to its ids.
func shapeDeadLetters(ctx context.Context, letters []deadletter.DeadLetter, reads func(string, json.RawMessage) (json.RawMessage, bool, error)) []deadLetterResult {
	out := make([]deadLetterResult, 0, len(letters))
	for _, dl := range letters {
		payload, withheld := json.RawMessage(dl.Payload), ""
		if !json.Valid(payload) {
			payload, _ = json.Marshal(string(dl.Payload)) //nolint:errcheck // marshalling a string cannot fail
		}
		seen, ok, err := reads(dl.Topic, payload)
		if ok && !sameJSON(seen, payload) {
			seen, withheld = withIDs(seen, payload), cutNote
		}
		if !ok {
			seen, withheld = idsOf(payload), withheldNote
		}
		if err != nil {
			seen, withheld = idsOf(payload), unreadNote
			logging.FromCtx(ctx).Warn("a dead letter's payload is withheld: the caller's access could not be read", "id", dl.ID, "topic", dl.Topic, "error", err)
		}
		out = append(out, deadLetterResult{
			ID: dl.ID, Topic: dl.Topic, Payload: seen, Withheld: withheld, Error: dl.Error, Attempts: dl.Attempts, CreatedAt: dl.CreatedAt,
		})
	}
	return out
}

// shownIDs are the fields a withheld payload keeps, which say what failed and name no person.
var shownIDs = []string{
	"id", "workspace_id", "project_id", "ticket_id", "doc_id", "folder_id", "memory_id", "release_id", "stack_id", "deploy_id", "runner_id",
	"machine_id", "conversation_id", "message_id", "play_id", "trail_id", "automation_id",
}

// idsOf is payload with nothing but shownIDs, its own and those of the objects directly in it.
func idsOf(payload json.RawMessage) json.RawMessage {
	var fields map[string]any
	if json.Unmarshal(payload, &fields) != nil {
		return json.RawMessage(`{}`)
	}
	kept := onlyIDs(fields)
	for name, value := range fields {
		inner, ok := value.(map[string]any)
		if !ok {
			continue
		}
		if ids := onlyIDs(inner); len(ids) > 0 {
			kept[name] = ids
		}
	}
	raw, err := json.Marshal(kept)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return raw
}

func sameJSON(a, b json.RawMessage) bool {
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
}

// withIDs is the version of payload its reader is shown, with the ids of what was cut from it.
func withIDs(seen, payload json.RawMessage) json.RawMessage {
	var shown, ids map[string]any
	if json.Unmarshal(seen, &shown) != nil || shown == nil || json.Unmarshal(idsOf(payload), &ids) != nil {
		return seen
	}
	for name, id := range ids {
		inner, isObject := shown[name].(map[string]any)
		cut, ok := id.(map[string]any)
		if isObject && ok {
			maps.Copy(inner, cut)
			continue
		}
		shown[name] = id
	}
	raw, err := json.Marshal(shown)
	if err != nil {
		return seen
	}
	return raw
}

func onlyIDs(fields map[string]any) map[string]any {
	out := map[string]any{}
	for _, name := range shownIDs {
		if id, ok := fields[name].(string); ok && id != "" {
			out[name] = id
		}
	}
	return out
}
