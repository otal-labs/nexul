package mcp

import (
	"context"
	"encoding/json"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/eventbus/deadletter"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// anywhereGate is the instance-level permission check (ADR 0087): the caller holds the action in any workspace.
type anywhereGate interface {
	RequireAnywhere(ctx context.Context, action permissions.Action) error
}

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
func deadLetterTools(store DeadLetterStore, pub deadletter.Publisher, gate anywhereGate, reads eventbus.PayloadReader) []mcptool.Tool {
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
				return mcptool.PageOf(shapeDeadLetters(ctx, letters, reads.For(ctx)), total, w), nil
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
func shapeDeadLetters(ctx context.Context, letters []deadletter.DeadLetter, reads eventbus.PayloadRead) []deadLetterResult {
	out := make([]deadLetterResult, 0, len(letters))
	for _, dl := range letters {
		payload := json.RawMessage(dl.Payload)
		if !json.Valid(payload) {
			payload, _ = json.Marshal(string(dl.Payload)) //nolint:errcheck // marshalling a string cannot fail
		}
		seen, withheld, err := eventbus.Withhold(reads, dl.Topic, payload)
		if err != nil {
			logging.FromCtx(ctx).Warn("a dead letter's payload is withheld: the caller's access could not be read", "id", dl.ID, "topic", dl.Topic, "error", err)
		}
		out = append(out, deadLetterResult{
			ID: dl.ID, Topic: dl.Topic, Payload: seen, Withheld: withheld, Error: dl.Error, Attempts: dl.Attempts, CreatedAt: dl.CreatedAt,
		})
	}
	return out
}
