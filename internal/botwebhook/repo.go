package botwebhook

import (
	"context"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// Repo persists bots, their token sealed at rest; a duplicate live name in a conversation is ErrConflict.
type Repo interface {
	Create(ctx context.Context, b *Bot, evts ...eventbus.OutboxEvent) error
	// Get returns a bot deleted or not, with its token; ErrNotFound for none.
	Get(ctx context.Context, id string) (*Bot, error)
	// List returns a conversation's live bots, or its deleted ones, oldest first.
	List(ctx context.Context, conversationID string, deleted bool) ([]*Bot, error)
	// Update writes b's name, avatar, token, and deletion; ErrNotFound for a bot that is gone.
	Update(ctx context.Context, b *Bot, evts ...eventbus.OutboxEvent) error
	// GetByMailToken returns the live email bot whose address carries token; ErrNotFound for none.
	GetByMailToken(ctx context.Context, token string) (*Bot, error)
	// FilesLeftOut counts n mailed files left out on the bot, in the hour from the first.
	FilesLeftOut(ctx context.Context, id string, n int, at time.Time) error
}
