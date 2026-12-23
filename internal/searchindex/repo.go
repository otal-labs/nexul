package searchindex

import (
	"context"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// Repo stores the setting, the vectors and what waits to be sent. A write that changes a ticket's or doc's text drops its
// vectors in the same transaction, by trigger.
type Repo interface {
	// Settings returns the zero Settings while search by meaning is off.
	Settings(ctx context.Context) (Settings, error)
	// Save stores the setting. With remake it also drops every vector and queues every ticket and doc; without, it queues
	// again only what the address refused.
	Save(ctx context.Context, s Settings, remake bool, evts ...eventbus.OutboxEvent) error
	// Remove deletes the setting, the vectors and the queue.
	Remove(ctx context.Context, evts ...eventbus.OutboxEvent) error
	Counts(ctx context.Context) (Counts, error)
	// Due returns the next items to send with their texts, those due longest first and the newest of those first; with
	// full, only items that held a place in the index when their text changed.
	Due(ctx context.Context, now time.Time, full bool, limit int) ([]Item, error)
	// NextDue is when the next item Due would return may be sent; ok is false when none waits.
	NextDue(ctx context.Context, full bool) (at time.Time, ok bool, err error)
	// Store keeps the vectors of the items whose text is still what was sent, while generation is still the setting's.
	Store(ctx context.Context, generation string, items []Item) error
	// Refuse sets an item aside until its text or the setting changes, and gives up the room kept for it; one whose text changed already stays queued.
	Refuse(ctx context.Context, generation string, item Item, why string) error
	// SetProblem records why the address failed, or with an empty problem that it answers; false when it said so already.
	SetProblem(ctx context.Context, generation, problem string) (bool, error)
	// Emit writes events that belong to no row.
	Emit(ctx context.Context, evts ...eventbus.OutboxEvent) error
}
