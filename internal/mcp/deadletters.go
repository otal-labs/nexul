package mcp

import (
	"context"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/eventbus/deadletter"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// anywhereGate is the instance-level permission check (ADR 0087): the caller holds the action in any workspace.
type anywhereGate interface {
	RequireAnywhere(ctx context.Context, action permissions.Action) error
}

// DeadLetterStore is the failed events' store.
type DeadLetterStore = deadletter.Store

type deadLetterListIn struct {
	mcptool.PageArgs
}

type deadLetterReplayIn struct {
	ID string `json:"id" jsonschema:"The dead letter's id, from dead_letter_list."`
}

// deadLetterTools read and replay every domain's failed events. No tool deletes them: that is the Owner's own act.
func deadLetterTools(store DeadLetterStore, pub deadletter.Publisher, gate anywhereGate, reads eventbus.PayloadReader) []mcptool.Tool {
	svc := deadletter.NewService(store, pub, gate, nil, reads)
	return []mcptool.Tool{
		mcptool.New("dead_letter_list", "List dead letters",
			"Lists events that exhausted their retries or failed permanently, newest first, with each one's error "+
				"and payload, cut to its ids when you cannot read what it is about. Use it to diagnose a failure, then "+
				"dead_letter_replay to retry one once the cause is fixed. Needs instance:read in any workspace.",
			mcptool.Hints{ReadOnly: true, Local: true},
			func(ctx context.Context, in deadLetterListIn) (any, error) {
				w := in.Window()
				entries, total, err := svc.List(ctx, w)
				if err != nil {
					return nil, err
				}
				return mcptool.PageOf(entries, total, w), nil
			}),
		mcptool.New("dead_letter_replay", "Replay dead letter",
			"Sends a dead letter's event again and removes it from the store: to every handler that did not finish it, "+
				"or only the automation in automation_id. Use it only after fixing what made the event fail; dead_letter_list shows the "+
				"error. Needs instance:write in any workspace.",
			mcptool.Hints{},
			func(ctx context.Context, in deadLetterReplayIn) (any, error) {
				if err := svc.Replay(ctx, in.ID); err != nil {
					return nil, err
				}
				return map[string]any{"id": in.ID, "replayed": true}, nil
			}),
	}
}
