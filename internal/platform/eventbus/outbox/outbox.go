// Package outbox implements the transactional outbox.
package outbox

import (
	"context"
	"time"
)

// Entry is one row of the outbox table awaiting relay.
type Entry struct {
	ID    string
	Topic string
	// Payload is as stored; the bus takes an audience off it before any subscriber sees the event.
	Payload   []byte
	CreatedAt time.Time
	// HeldTo are the ask-first tools the row was written under; its event carries them.
	HeldTo []string
	// Narrowed marks a row a run held to a narrowed toolset wrote; its event carries it.
	Narrowed bool
}

// Storer exposes the unpublished rows and the publish mark.
type Storer interface {
	// Unpublished returns up to limit rows with published = 0, oldest first, leaving out the topics in except.
	Unpublished(ctx context.Context, limit int, except ...string) ([]Entry, error)
	// MarkPublished flags the row as relayed. Idempotent.
	MarkPublished(ctx context.Context, id string) error
}
