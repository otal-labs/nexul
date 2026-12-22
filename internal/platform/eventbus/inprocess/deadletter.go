package inprocess

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/eventbus/deadletter"
)

// NewDeadLetter persists an escaping error and acks the event; one that escapes while the bus shuts down is nacked for
// redelivery instead. Only the bus's own context says so: a handler's client that ran out of time returns the same errors.
func NewDeadLetter(store deadletter.Storer, log *slog.Logger) eventbus.Middleware {
	return func(h eventbus.Handler) eventbus.Handler {
		return func(ctx context.Context, ev eventbus.Event) error {
			err := h(ctx, ev)
			if err == nil {
				return nil
			}
			if ctx.Err() != nil {
				return err
			}
			attempts := 1
			var exhausted *RetryExhausted
			if errors.As(err, &exhausted) {
				attempts = exhausted.Attempts
			}
			note := ""
			if !ev.Logged && len(ev.HeldTo) == 0 && !ev.Narrowed {
				note = deadletter.UnloggedNote
			}
			dl := deadletter.DeadLetter{
				ID:        ev.ID,
				Topic:     ev.Topic,
				Payload:   ev.Payload,
				Error:     err.Error() + note,
				Attempts:  attempts,
				CreatedAt: time.Now().UTC(),
			}
			if perr := store.Put(ctx, dl); perr != nil {
				log.Error("dead letter persist", "id", ev.ID, "topic", ev.Topic, "err", perr)
				return fmt.Errorf("dead letter %s: %w", ev.ID, perr)
			}
			log.Warn("event dead-lettered", "id", ev.ID, "topic", ev.Topic, "attempts", attempts, "err", err)
			return nil
		}
	}
}
