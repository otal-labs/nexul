// Package deadletter persists events that exhausted retries or failed
// permanently, and replays them back onto the bus.
package deadletter

import (
	"context"
	"time"
)

// HeldNote ends the error of an event that carried a hold (eventbus.HeldTo or Narrowed). The hold itself is only in the
// event's outbox row, so Replay refuses such an event when it has none.
const HeldNote = " (set off by a call or run held to fewer tools)"

// DeadLetter is a persisted failed event, listed and replayed by the dead_letter_list and dead_letter_replay MCP tools.
type DeadLetter struct {
	ID        string
	Topic     string
	Payload   []byte
	Error     string
	Attempts  int
	CreatedAt time.Time
}

// Storer persists and queries dead letters.
type Storer interface {
	Put(ctx context.Context, dl DeadLetter) error
	List(ctx context.Context, limit, offset int) ([]DeadLetter, error)
	Get(ctx context.Context, id string) (*DeadLetter, error)
	Delete(ctx context.Context, id string) error
	// Requeue moves a dead letter back to its outbox row in one transaction; false means the event has none.
	Requeue(ctx context.Context, id string) (bool, error)
}
