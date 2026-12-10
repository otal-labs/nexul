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
	// Inbound is empty until someone sets it; the secret comes back unsealed.
	Inbound(ctx context.Context) (Inbound, error)
	SetInbound(ctx context.Context, in Inbound, by string, at time.Time) error
	// ProjectToken is apperrs.ErrNotFound while the project's address is off.
	ProjectToken(ctx context.Context, projectID string) (string, error)
	ProjectByToken(ctx context.Context, token string) (string, error)
	// SetProjectToken replaces the project's address; an empty token turns it off.
	SetProjectToken(ctx context.Context, projectID, token, by string, at time.Time) error
	// Claim is apperrs.ErrConflict, with the ticket filed, for a Message-ID received before, and
	// apperrs.ErrRateLimited past a cap, checked and claimed in one transaction.
	Claim(ctx context.Context, c Claim, caps Caps) (string, error)
	Filed(ctx context.Context, messageID, ticketID string) error
	Release(ctx context.Context, messageID string) error
	// Dropped counts a dropped mail for the project and writes ev with the first one in an hour.
	Dropped(ctx context.Context, projectID string, at time.Time, ev eventbus.OutboxEvent) error
	DroppedSince(ctx context.Context, projectID string, since time.Time) (int, error)
	// MintReplyToken stores t and clears every token expired by its time.
	MintReplyToken(ctx context.Context, t ReplyToken, now time.Time) error
	// ReplyTarget is apperrs.ErrNotFound for a hash that names no token holding at now.
	ReplyTarget(ctx context.Context, hash string, now time.Time) (ReplyTarget, error)
}

// Desk files a received mail as a ticket, or posts a reply as a comment, without email importing tickets or chat
// (ADR 0017); FileMail returns the ticket's id even when a file failed after the ticket was made.
type Desk interface {
	FileMail(ctx context.Context, f Filing) (string, error)
	// PostReply posts r on its ticket's thread as its person, with what they may do; a refusal is a permissions error.
	PostReply(ctx context.Context, r Reply) error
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
	RequireProject(ctx context.Context, projectID string, action permissions.Action) error
}
