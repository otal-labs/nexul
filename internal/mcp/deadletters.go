package mcp

import (
	"context"
	"errors"
	"fmt"

	"github.com/otal-labs/nexul/internal/integrations"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/eventbus/deadletter"
	"github.com/otal-labs/nexul/internal/platform/identity"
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
	ID            string `json:"id,omitempty" jsonschema:"From dead_letter_list."`
	IntegrationID string `json:"integration_id,omitempty" jsonschema:"Instead of id: from integrations."`
}

// IntegrationDeliveries is the slice of the integrations use-cases the dead letter tools call.
type IntegrationDeliveries interface {
	ListInstalls(ctx context.Context, actorID string) ([]*integrations.Install, error)
	RetryFailed(ctx context.Context, actorID, installID string) (int, error)
}

// failedIntegration is an integration whose service did not take some of what it was sent.
type failedIntegration struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Failed int    `json:"failed"`
}

// deadLetterPage is a page of failed events, with the integrations that have failed deliveries.
type deadLetterPage struct {
	mcptool.Page[deadletter.Entry]
	Integrations []failedIntegration `json:"integrations,omitempty"`
}

// failedIntegrations are the working integrations with failed deliveries; none for a caller who may not read integrations.
func failedIntegrations(ctx context.Context, d IntegrationDeliveries) ([]failedIntegration, error) {
	if d == nil {
		return nil, nil
	}
	actor, _ := identity.ActorFromCtx(ctx)
	installs, err := d.ListInstalls(ctx, actor.ID)
	if errors.Is(err, apperrs.ErrForbidden) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []failedIntegration
	for _, i := range installs {
		if i.FailedDeliveries > 0 && i.RevokedAt == nil && !i.InstallerInactive {
			out = append(out, failedIntegration{ID: i.ID, Name: i.Name, Failed: i.FailedDeliveries})
		}
	}
	return out, nil
}

// deadLetterTools read and replay every domain's failed events. No tool deletes them: that is the Owner's own act.
func deadLetterTools(store DeadLetterStore, pub deadletter.Publisher, gate anywhereGate, reads eventbus.PayloadReader, deliveries IntegrationDeliveries) []mcptool.Tool {
	svc := deadletter.NewService(store, pub, gate, nil, reads)
	return []mcptool.Tool{
		mcptool.New("dead_letter_list", "List dead letters",
			"Lists events that failed for good, newest first, with each one's error and payload, cut to its ids when you "+
				"cannot read what it is about, and the integrations with failed webhook deliveries. Use it to diagnose a failure, "+
				"then dead_letter_replay once the cause is fixed. Needs instance:read in any workspace.",
			mcptool.Hints{ReadOnly: true, Local: true},
			func(ctx context.Context, in deadLetterListIn) (any, error) {
				w := in.Window()
				entries, total, err := svc.List(ctx, w)
				if err != nil {
					return nil, err
				}
				failed, err := failedIntegrations(ctx, deliveries)
				if err != nil {
					return nil, err
				}
				return deadLetterPage{Page: mcptool.PageOf(entries, total, w), Integrations: failed}, nil
			}),
		mcptool.New("dead_letter_replay", "Replay dead letter",
			"Sends a dead letter's event again and removes it: to every handler that did not finish it, or only the "+
				"automation in automation_id. With integration_id it sends that integration's failed deliveries again. Fix what "+
				"failed first. Needs instance:write, or integrations:write, in any workspace.",
			mcptool.Hints{},
			func(ctx context.Context, in deadLetterReplayIn) (any, error) {
				if in.IntegrationID != "" {
					return retryDeliveries(ctx, deliveries, in)
				}
				if in.ID == "" {
					return nil, fmt.Errorf("%w: pass id or integration_id", apperrs.ErrInvalid)
				}
				if err := svc.Replay(ctx, in.ID); err != nil {
					return nil, err
				}
				return map[string]any{"id": in.ID, "replayed": true}, nil
			}).With(mcptool.Only("integration_id")),
	}
}

func retryDeliveries(ctx context.Context, d IntegrationDeliveries, in deadLetterReplayIn) (any, error) {
	actor, _ := identity.ActorFromCtx(ctx)
	n, err := d.RetryFailed(ctx, actor.ID, in.IntegrationID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"integration_id": in.IntegrationID, "queued": n}, nil
}
