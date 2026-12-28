package stacksync

import (
	"context"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// Repo keeps each project's sync, one row a project; a write stores its event in the same transaction.
type Repo interface {
	// Get is the project's sync, ErrNotFound when it has none.
	Get(ctx context.Context, projectID string) (Sync, error)
	// Put saves the settings and, when enabled, asks for a comparison.
	Put(ctx context.Context, s Sync, ev eventbus.OutboxEvent) error
	Delete(ctx context.Context, projectID string, ev eventbus.OutboxEvent) error
	// Pushed notes a push to the repository's default branch on the syncs that read it, and asks for a comparison.
	Pushed(ctx context.Context, owner, repo, commit string) error
	// Waiting lists the enabled syncs something asked a comparison of since their last one.
	Waiting(ctx context.Context) ([]Sync, error)
	// Compared stores what comparing s found, and nothing when its settings changed since; an ask that landed since stays waiting.
	Compared(ctx context.Context, s Sync, at time.Time, differences int, failure string, ev eventbus.OutboxEvent) error
	// Applied stores what is left after s's file was applied, and always its event.
	Applied(ctx context.Context, s Sync, at time.Time, differences int, ev eventbus.OutboxEvent) error
	// Stop switches the sync off with why, unless someone else saved it since s was read.
	Stop(ctx context.Context, s Sync, why string, ev eventbus.OutboxEvent) error
}
