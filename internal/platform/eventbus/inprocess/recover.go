// Package inprocess implements the Day-1 EventBus over in-process channels.
package inprocess

import (
	"context"
	"fmt"
	"runtime/debug"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/logging"
)

// Recover converts panics in the inner handler into retryable errors so the
// retry and dead-letter layers can route them instead of crashing the bus; the
// stack goes to the log, since the dead letter keeps only the panic's value.
func Recover() eventbus.Middleware {
	return func(h eventbus.Handler) eventbus.Handler {
		return func(ctx context.Context, ev eventbus.Event) (err error) {
			defer func() {
				if r := recover(); r != nil {
					logging.FromCtx(ctx).Error("event handler panicked", "topic", ev.Topic, "id", ev.ID,
						"trace_id", ev.TraceID, "panic", fmt.Sprint(r), "stack", string(debug.Stack()))
					err = apperrs.Retryable(fmt.Errorf("panic: %v", r))
				}
			}()
			return h(ctx, ev)
		}
	}
}
