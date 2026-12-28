package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/automations"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var (
	_ automations.EventLogReader = (*AutomationEventLogRepo)(nil)
	_ automations.PastEvents     = (*AutomationEventLogRepo)(nil)
)

// AutomationEventLogRepo lets automations replay the outbox, filtered by topic and in commit order past a durable cursor.
type AutomationEventLogRepo struct {
	q *sqlcgen.Queries
}

// After returns up to limit rows on any topic, strictly after cursor, ignoring the relay's own published flag.
func (r *AutomationEventLogRepo) After(ctx context.Context, topics []string, cursor automations.Cursor, limit int) ([]automations.LogEvent, error) {
	if len(topics) == 0 {
		return nil, nil
	}
	rows, err := r.q.ListOutboxAfterCursor(ctx, sqlcgen.ListOutboxAfterCursorParams{
		Topics:          idsJSON(topics),
		CursorCreatedAt: secondsOrZero(cursor.CreatedAt),
		CursorID:        cursor.ID,
		Limit:           int64(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("read automation event log: %w", err)
	}
	var out []automations.LogEvent
	for _, row := range rows {
		out = append(out, toLogEvent(sqlcgen.ListNewestOutboxRow(row)))
	}
	return out, nil
}

// Replays returns up to limit skipped events replayed to the automation, in commit order.
func (r *AutomationEventLogRepo) Replays(ctx context.Context, automationID string, limit int) ([]automations.LogEvent, error) {
	rows, err := r.q.ListAutomationReplays(ctx, sqlcgen.ListAutomationReplaysParams{AutomationID: automationID, Limit: int64(limit)})
	if err != nil {
		return nil, fmt.Errorf("read replays of automation %s: %w", automationID, err)
	}
	var out []automations.LogEvent
	for _, row := range rows {
		ev := toLogEvent(sqlcgen.ListNewestOutboxRow(row))
		ev.Replay = true
		out = append(out, ev)
	}
	return out, nil
}

func toLogEvent(row sqlcgen.ListNewestOutboxRow) automations.LogEvent {
	payload, audience := eventbus.SplitAudience(row.Payload)
	return automations.LogEvent{
		ID: row.ID, Topic: row.Topic, Payload: payload,
		CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), Audience: audience, HeldTo: splitHeldTo(row.HeldTo),
	}
}

// Newest returns up to limit of the newest rows on any of topics, newest first.
func (r *AutomationEventLogRepo) Newest(ctx context.Context, topics []string, limit int) ([]automations.LogEvent, error) {
	rows, err := r.q.ListNewestOutbox(ctx, sqlcgen.ListNewestOutboxParams{Topics: idsJSON(topics), Limit: int64(limit)})
	if err != nil {
		return nil, fmt.Errorf("read newest events: %w", err)
	}
	return toAll(rows, toLogEvent), nil
}

// Event returns the row with id, or apperrs.ErrNotFound.
func (r *AutomationEventLogRepo) Event(ctx context.Context, id string) (*automations.LogEvent, error) {
	row, err := r.q.GetLoggedEvent(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperrs.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read event %s: %w", id, err)
	}
	ev := toLogEvent(sqlcgen.ListNewestOutboxRow(row))
	return &ev, nil
}

// HeadsFrom returns up to limit rows in commit order from the one with id on, that one first; none when it is gone.
func (r *AutomationEventLogRepo) HeadsFrom(ctx context.Context, id string, limit int) ([]automations.LogHead, error) {
	rows, err := r.q.ListOutboxHeadsFrom(ctx, sqlcgen.ListOutboxHeadsFromParams{ID: id, Limit: int64(limit)})
	if err != nil {
		return nil, fmt.Errorf("read the end of the event log: %w", err)
	}
	return toAll(rows, func(row sqlcgen.ListOutboxHeadsFromRow) automations.LogHead {
		return automations.LogHead{Cursor: automations.Cursor{ID: row.ID, CreatedAt: time.Unix(row.CreatedAt, 0).UTC()}, Topic: row.Topic}
	}), nil
}

// Latest returns the newest event's position, or ok=false when the log is
// empty.
func (r *AutomationEventLogRepo) Latest(ctx context.Context) (automations.Cursor, bool, error) {
	row, err := r.q.LatestOutboxPosition(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return automations.Cursor{}, false, nil
		}
		return automations.Cursor{}, false, fmt.Errorf("latest outbox position: %w", err)
	}
	return automations.Cursor{CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), ID: row.ID}, true, nil
}

// Settled returns the last position before the newest row's second when it is past cursor, else ok=false.
func (r *AutomationEventLogRepo) Settled(ctx context.Context, cursor automations.Cursor) (automations.Cursor, bool, error) {
	row, err := r.q.SettledOutboxPositionAfter(ctx, sqlcgen.SettledOutboxPositionAfterParams{CursorID: cursor.ID, CursorCreatedAt: secondsOrZero(cursor.CreatedAt)})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return automations.Cursor{}, false, nil
		}
		return automations.Cursor{}, false, fmt.Errorf("settled outbox position: %w", err)
	}
	return automations.Cursor{CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), ID: row.ID}, true, nil
}
