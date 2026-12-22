package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/calendar"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ calendar.FeedRepo = (*MeetingsRepo)(nil)

func (r *MeetingsRepo) FeedCreatedAt(ctx context.Context, userID string) (time.Time, error) {
	at, err := r.q.CalendarFeedGet(ctx, userID)
	if err != nil {
		return time.Time{}, fmt.Errorf("get calendar feed of %s: %w", userID, notFoundIfNoRows(err))
	}
	return time.Unix(at, 0).UTC(), nil
}

func (r *MeetingsRepo) SaveFeed(ctx context.Context, userID, secretHash string, at time.Time, ev eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).CalendarFeedUpsert(ctx, sqlcgen.CalendarFeedUpsertParams{UserID: userID, SecretHash: secretHash, CreatedAt: at.Unix()})
		if err != nil {
			return fmt.Errorf("save calendar feed of %s: %w", userID, classifyWriteErr(err))
		}
		return insertOutboxRow(ctx, tx, ev.ID, ev.Topic, ev.Payload)
	})
}

func (r *MeetingsRepo) DeleteFeed(ctx context.Context, userID string, ev eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).CalendarFeedDelete(ctx, userID); err != nil {
			return fmt.Errorf("delete calendar feed of %s: %w", userID, err)
		}
		return insertOutboxRow(ctx, tx, ev.ID, ev.Topic, ev.Payload)
	})
}

func (r *MeetingsRepo) FeedOwner(ctx context.Context, secretHash string) (string, error) {
	userID, err := r.q.CalendarFeedOwner(ctx, secretHash)
	if err != nil {
		return "", fmt.Errorf("find calendar feed: %w", notFoundIfNoRows(err))
	}
	return userID, nil
}

func (r *MeetingsRepo) FeedMeetings(ctx context.Context, userID string, workspaceIDs []string, f calendar.RangeFilter, limit int) ([]*calendar.Meeting, error) {
	rows, err := r.q.MeetingListFeed(ctx, sqlcgen.MeetingListFeedParams{
		WorkspaceIds: idsJSON(workspaceIDs), UserID: userID, FromAt: f.From.Unix(), ToAt: f.To.Unix(), PageLimit: int64(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("list feed meetings of %s: %w", userID, err)
	}
	return withInvitees(ctx, r.q, rows)
}

func (r *MeetingsRepo) FeedTickets(ctx context.Context, userID string, projectIDs []string, from, to string, limit int) ([]calendar.FeedTicket, error) {
	rows, err := r.q.MeetingFeedTickets(ctx, sqlcgen.MeetingFeedTicketsParams{
		FromDate: from, ToDate: to, UserID: userID, ProjectIds: idsJSON(projectIDs), PageLimit: int64(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("list feed tickets of %s: %w", userID, err)
	}
	out := make([]calendar.FeedTicket, len(rows))
	for i, row := range rows {
		out[i] = calendar.FeedTicket{ID: row.ID, WorkspaceSlug: row.Slug, Key: fmt.Sprintf("%s-%d", row.Prefix, row.Number), Title: row.Title, DueOn: row.DueOn}
	}
	return out, nil
}
