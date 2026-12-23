// Package deadletter persists events that exhausted retries or failed
// permanently, and replays them back onto the bus.
package deadletter

import (
	"context"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// UnloggedNote ends the error of an event that was published straight on the bus with no hold on it (eventbus.HeldTo or
// Narrowed), the only one Replay takes without an outbox row. Any other event's row says what it was held to, so without
// this note a missing row is a lost one, whatever became of it.
const UnloggedNote = " (published without the event log)"

// DeadLetter is a persisted failed event, listed and replayed by the dead_letter_list and dead_letter_replay MCP tools.
type DeadLetter struct {
	ID        string
	Topic     string
	Payload   []byte
	Error     string
	Attempts  int
	CreatedAt time.Time
	// AutomationID is the one automation that could not read the event EventID and went on without it; both are empty for
	// an event the bus gave up on, whose ID is the event's.
	AutomationID, EventID string
}

// Selection names the entries to delete: the ones in IDs, or with Through that entry and every one listed after it.
type Selection struct {
	IDs     []string
	Through string
}

// Storer persists and queries dead letters.
type Storer interface {
	Put(ctx context.Context, dl DeadLetter) error
	List(ctx context.Context, limit, offset int) ([]DeadLetter, error)
	Get(ctx context.Context, id string) (*DeadLetter, error)
	// Delete and Requeue write evts with what they change.
	Delete(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error
	// Requeue moves a dead letter back to its outbox row, or to the automation that skipped it, in one transaction; false
	// means the event has no row.
	Requeue(ctx context.Context, id string, evts ...eventbus.OutboxEvent) (bool, error)
}
