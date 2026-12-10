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
	// MissedDue is every active person mailing missed items who has unread items newer than their last mail.
	MissedDue(ctx context.Context) ([]Due, error)
	MissedItems(ctx context.Context, p StoredPreference, limit int) ([]Item, error)
	// MarkMailed moves mailed_through forward to through, never back.
	MarkMailed(ctx context.Context, userID string, through time.Time) error
	Record(ctx context.Context, ev eventbus.OutboxEvent) error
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
