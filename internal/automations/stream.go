package automations

import (
	"context"
	"errors"
	"time"
)

// LogEvent is one durable event read from the outbox/event log for delivery
// to a dialed-in automation (ADR 0046).
type LogEvent struct {
	ID        string
	Topic     string
	Payload   []byte
	CreatedAt time.Time
	// Audience are the only people the event is about something they could read, for one that names them; never sent.
	Audience []string
	// HeldTo are the ask-first tools of the call that wrote the event; the automation's calls about it are held to them.
	HeldTo []string
	// Replay is one the automation skipped before and someone replayed to it: it runs, or is a failed event again.
	Replay bool
}

// LogHead is what the log's tail is followed by.
type LogHead struct {
	Cursor
	Topic string
}

// Cursor is a log position, the event it stands on; zero means "from the beginning". Only the log orders two of them, by
// commit: an id is minted before its write waits its turn, so neither id nor time says which came first.
type Cursor struct {
	CreatedAt time.Time
	ID        string
}

// EventLogReader is automations' view onto the durable outbox log, so a disconnect catches up on what it missed.
type EventLogReader interface {
	// After returns up to limit events on any of topics, strictly after cursor, in commit order.
	After(ctx context.Context, topics []string, cursor Cursor, limit int) ([]LogEvent, error)
	// Replays returns up to limit events the automation skipped and someone replayed to it, in commit order.
	Replays(ctx context.Context, automationID string, limit int) ([]LogEvent, error)
	// HeadsFrom returns up to limit events in commit order from the one with id on, that one first; none when it is gone.
	HeadsFrom(ctx context.Context, id string, limit int) ([]LogHead, error)
	// Latest returns the newest event's position, or ok=false if empty; starts a new automation's cursor at "now" (ADR 0046).
	Latest(ctx context.Context) (cursor Cursor, ok bool, err error)
	// Settled returns the last position before the newest row's second when it is past cursor, else ok=false; a read that finds nothing may move its cursor there.
	Settled(ctx context.Context, cursor Cursor) (settled Cursor, ok bool, err error)
}

// CursorRepo persists the per-automation delivery cursor (ADR 0046): reconnect
// resumes from here so downtime loses nothing.
type CursorRepo interface {
	Get(ctx context.Context, automationID string) (cursor Cursor, ok bool, err error)
	// Set moves the cursor to an event the automation is done with, which ends that event's replay when it was one.
	Set(ctx context.Context, automationID string, cursor Cursor) error
	// Move moves the cursor alone, over events the automation was never to be handed; a replay of one still waits.
	Move(ctx context.Context, automationID string, cursor Cursor) error
}

// EventAudience holds an event to what the automation's creator may read of its subject: it returns the payload as they
// would be shown it, false when they may not read it at all (ADR 0095), and an error when that could not be found out.
type EventAudience interface {
	// Shown is asked with the automation's scopes, which hold what it hears as they hold what its token does (ADR 0599).
	Shown(ctx context.Context, creatorID string, scopes []string, ev LogEvent) (shown []byte, ok bool, err error)
}

// ErrUnreadable is an event whose own content can't be read, as no later try will change: never a read of anything else
// that failed, or a server that is stopping. An automation skips one after readTries (ADR 0586).
var ErrUnreadable = errors.New("the event can't be read")

// errReplayUnheard is a replayed event the automation does not hear now, which would otherwise be passed over in silence.
var errReplayUnheard = errors.New("replayed, and the automation does not hear it")

// readTries is how often an event is read before it is skipped.
const readTries = 3

// EventScope names the workspaces an event happened in; every marks an instance-level event, reaching all of them. An
// event it can't make out is ErrUnreadable.
type EventScope interface {
	Workspaces(ctx context.Context, topic string, payload []byte) (workspaceIDs []string, every bool, err error)
}
