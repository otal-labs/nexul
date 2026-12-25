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
	SetEnabled(ctx context.Context, on bool, by string, at time.Time, evts ...eventbus.OutboxEvent) error
	// Preference is apperrs.ErrNotFound for someone who never set one.
	Preference(ctx context.Context, userID string) (StoredPreference, error)
	PreferenceByToken(ctx context.Context, token string) (StoredPreference, error)
	// SavePreference saves p and writes ev, which names the change, in one transaction.
	SavePreference(ctx context.Context, p StoredPreference, at time.Time, ev eventbus.OutboxEvent) error
	// Unsubscribe turns p's mail off, adds its address to those never set or mailed again and writes ev, in one transaction.
	Unsubscribe(ctx context.Context, p StoredPreference, at time.Time, ev eventbus.OutboxEvent) error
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
	SetInbound(ctx context.Context, in Inbound, by string, at time.Time, evts ...eventbus.OutboxEvent) error
	// ProjectToken is apperrs.ErrNotFound while the project's address is off.
	ProjectToken(ctx context.Context, projectID string) (string, error)
	ProjectByToken(ctx context.Context, token string) (string, error)
	// SetProjectToken replaces the project's address, an empty token turning it off, and writes ev in the same transaction.
	SetProjectToken(ctx context.Context, projectID, token, by string, at time.Time, ev eventbus.OutboxEvent) error
	// Claim is apperrs.ErrConflict, with the ticket filed, for a Message-ID received before, and
	// apperrs.ErrRateLimited past a cap, or ErrTriesSpent when only tries that filed nothing reach it, checked and claimed in one transaction.
	Claim(ctx context.Context, c Claim, caps Caps) (string, error)
	Filed(ctx context.Context, messageID, ticketID string) error
	// Failed ends the claim of a mail whose filing failed: the ticket's id when it was written after all, "" when the mail
	// may be sent again. The caps count the try.
	Failed(ctx context.Context, c Claim) (ticketID string, err error)
	// Release drops the claim of a mail that was refused.
	Release(ctx context.Context, messageID string) error
	// Dropped counts a dropped mail for the project and writes ev with the first one in an hour.
	Dropped(ctx context.Context, projectID string, at time.Time, ev eventbus.OutboxEvent) error
	DroppedSince(ctx context.Context, projectID string, since time.Time) (int, error)
	// ClaimChannel is Claim for a channel's email bot, apart from ticket mail: apperrs.ErrConflict with the message
	// posted for a Message-ID this bot received before, a CapError past a cap, and ErrTriesSpent as Claim has it.
	ClaimChannel(ctx context.Context, c ChannelClaim, caps Caps) (string, error)
	PostedChannel(ctx context.Context, messageID, botID, postedID string) error
	FailedChannel(ctx context.Context, c ChannelClaim) error
	ReleaseChannel(ctx context.Context, messageID, botID string) error
	// ChannelDropped counts a dropped mail on the bot's address, in the hour from the first drop.
	ChannelDropped(ctx context.Context, botID string, at time.Time) error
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

// Channels posts mail into a channel as its email bot, without email importing bots or chat (ADR 0017).
type Channels interface {
	// ChannelByToken is the live email bot whose address carries token; apperrs.ErrNotFound for none.
	ChannelByToken(ctx context.Context, token string) (Channel, error)
	// PostMail posts p with its files and returns the message's id, also when a file failed after it posted; a post the
	// bot's maker may no longer make is a permissions error.
	PostMail(ctx context.Context, p ChannelPost) (string, error)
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
