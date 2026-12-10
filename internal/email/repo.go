package email

import (
	"context"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// Repo stores the switch, each person's preference, and the outbox rows a send writes.
type Repo interface {
	Enabled(ctx context.Context) (bool, error)
	SetEnabled(ctx context.Context, on bool, by string, at time.Time) error
	// Preference is apperrs.ErrNotFound for someone who never set one.
	Preference(ctx context.Context, userID string) (StoredPreference, error)
	PreferenceByToken(ctx context.Context, token string) (StoredPreference, error)
	SavePreference(ctx context.Context, p StoredPreference, at time.Time) error
	// Unsubscribe turns p's mail off and adds its address to those never set or mailed again, in one transaction.
	Unsubscribe(ctx context.Context, p StoredPreference, at time.Time) error
	Unsubscribed(ctx context.Context, address string) (bool, error)
	// MissedOptedIn is every active person mailing missed items to an address nobody unsubscribed.
	MissedOptedIn(ctx context.Context) ([]StoredPreference, error)
	// MissedItems is p's unread items newer than their last mail that scope lets their inbox show, oldest first.
	MissedItems(ctx context.Context, p StoredPreference, scope Scope, limit int) ([]Item, error)
	// MarkMailed moves mailed_through forward to through, never back.
	MarkMailed(ctx context.Context, userID string, through time.Time) error
	// Delivered writes a send's event and keeps its failure, or clears the last one for an empty failure.
	Delivered(ctx context.Context, ev eventbus.OutboxEvent, failure string, at time.Time) error
	Failure(ctx context.Context) (string, time.Time, error)
}

// Access is what a person's inbox may show, without email importing access (ADR 0017).
type Access interface {
	ProjectsAnywhere(ctx context.Context, userID string, action permissions.Action) (workspaceIDs, projectIDs []string, err error)
}

// Connector reads and writes the email connector's fields without email importing connectors (ADR 0017).
type Connector interface {
	// Fields is the stored fields with secret references resolved; apperrs.ErrNotFound when none are stored.
	Fields(ctx context.Context) (map[string]string, error)
	// Save merges fields over the stored ones, checks the server signs in, and stores them.
	Save(ctx context.Context, userID string, fields map[string]string) error
	Remove(ctx context.Context) error
}

// Gate checks the email connector's area.
type Gate interface {
	RequireArea(ctx context.Context, area string, action permissions.Action) error
}
