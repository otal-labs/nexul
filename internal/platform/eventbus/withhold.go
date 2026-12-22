package eventbus

import (
	"context"
	"encoding/json"
	"maps"
	"reflect"
)

// PayloadRead is what one caller may see of a stored event's payload: false when nothing, and an error when their
// access could not be read.
type PayloadRead func(topic string, payload json.RawMessage) (json.RawMessage, bool, error)

// PayloadReader prepares, for one list, the PayloadRead of the caller on its ctx; nil shows nobody anything.
type PayloadReader func(ctx context.Context) PayloadRead

// For is r for the caller on ctx.
func (r PayloadReader) For(ctx context.Context) PayloadRead {
	if r == nil {
		return func(string, json.RawMessage) (json.RawMessage, bool, error) { return nil, false, nil }
	}
	return r(ctx)
}

// What a list says in place of the rest of an event's payload.
const (
	withheldNote = "only ids and the error, which may name things, are shown: what the event is about is gone, private to its members, or not yours to read"
	cutNote      = "part of the payload is left out: it is gone, private to its members, or not yours to read"
	unreadNote   = "only ids and the error, which may name things, are shown: your access to what the event is about could not be read just now; list it again"
)

// Withhold is payload as a caller reads it in a list of stored events, with why when that is not the whole of it: one
// they may not read is cut to its ids. The error is why their access could not be read, for the log.
func Withhold(read PayloadRead, topic string, payload json.RawMessage) (seen json.RawMessage, withheld string, err error) {
	seen, ok, err := read(topic, payload)
	if err != nil {
		return idsOf(payload), unreadNote, err
	}
	if !ok {
		return idsOf(payload), withheldNote, nil
	}
	if !sameJSON(seen, payload) {
		return withIDs(seen, payload), cutNote, nil
	}
	return payload, "", nil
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
