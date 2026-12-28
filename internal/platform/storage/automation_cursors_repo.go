package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/automations"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ automations.CursorRepo = (*AutomationCursorsRepo)(nil)

// AutomationCursorsRepo persists each automation's last-acked log position, so a reconnect resumes without loss.
type AutomationCursorsRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *AutomationCursorsRepo) Get(ctx context.Context, automationID string) (automations.Cursor, bool, error) {
	row, err := r.q.GetAutomationCursor(ctx, automationID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return automations.Cursor{}, false, nil
		}
		return automations.Cursor{}, false, fmt.Errorf("get automation cursor %s: %w", automationID, err)
	}
	return automations.Cursor{CreatedAt: timeOrZero(row.LastCreatedAt), ID: row.LastEventID}, true, nil
}

// Set moves the automation past the event cursor stands on, and ends its replay when it was one.
func (r *AutomationCursorsRepo) Set(ctx context.Context, automationID string, cursor automations.Cursor) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		return passEvent(ctx, r.q.WithTx(tx), automationID, cursor)
	})
}

// Move moves the cursor alone.
func (r *AutomationCursorsRepo) Move(ctx context.Context, automationID string, cursor automations.Cursor) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		return moveCursor(ctx, r.q.WithTx(tx), automationID, cursor)
	})
}

func moveCursor(ctx context.Context, q *sqlcgen.Queries, automationID string, cursor automations.Cursor) error {
	err := q.SetAutomationCursor(ctx, sqlcgen.SetAutomationCursorParams{
		AutomationID: automationID, LastCreatedAt: secondsOrZero(cursor.CreatedAt), LastEventID: cursor.ID, UpdatedAt: time.Now().Unix(),
	})
	if err != nil {
		return fmt.Errorf("set automation cursor %s: %w", automationID, err)
	}
	return nil
}

// passEvent moves the automation past the event cursor stands on, and ends its replay when it was one.
func passEvent(ctx context.Context, q *sqlcgen.Queries, automationID string, cursor automations.Cursor) error {
	if err := moveCursor(ctx, q, automationID, cursor); err != nil {
		return err
	}
	if err := q.DeleteAutomationReplay(ctx, sqlcgen.DeleteAutomationReplayParams{AutomationID: automationID, EventID: cursor.ID}); err != nil {
		return fmt.Errorf("end the replay of event %s: %w", cursor.ID, err)
	}
	return nil
}

// skipBacklogs moves each automation past every event so far. It runs in the transaction that lets them run again, so
// one that connects at once is never handed what it missed.
func skipBacklogs(ctx context.Context, q *sqlcgen.Queries, automationIDs []string, now time.Time) error {
	if len(automationIDs) == 0 {
		return nil
	}
	newest, err := q.LatestOutboxPosition(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read the newest event: %w", err)
	}
	for _, id := range automationIDs {
		err := q.SetAutomationCursor(ctx, sqlcgen.SetAutomationCursorParams{
			AutomationID: id, LastCreatedAt: newest.CreatedAt, LastEventID: newest.ID, UpdatedAt: now.Unix(),
		})
		if err != nil {
			return fmt.Errorf("skip automation %s backlog: %w", id, err)
		}
	}
	return nil
}
