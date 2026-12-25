package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/calendar"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

func (r *MeetingsRepo) BookingPage(ctx context.Context, userID string) (*calendar.BookingPage, error) {
	row, err := r.q.BookingPageGet(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get booking page of %s: %w", userID, notFoundIfNoRows(err))
	}
	return toBookingPage(row)
}

func (r *MeetingsRepo) BookingPageBySlug(ctx context.Context, slug string) (*calendar.BookingPage, error) {
	row, err := r.q.BookingPageBySlug(ctx, slug)
	if err != nil {
		return nil, fmt.Errorf("get booking page %s: %w", slug, notFoundIfNoRows(err))
	}
	return toBookingPage(row)
}

func (r *MeetingsRepo) SaveBookingPage(ctx context.Context, p *calendar.BookingPage, evts ...eventbus.OutboxEvent) error {
	hours, err := json.Marshal(p.Hours)
	if err != nil {
		return fmt.Errorf("encode booking hours: %w", err)
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).BookingPageUpsert(ctx, sqlcgen.BookingPageUpsertParams{
			UserID: p.UserID, WorkspaceID: p.WorkspaceID, Slug: p.Slug, Enabled: boolToInt(p.Enabled), Timezone: p.Timezone,
			Hours: string(hours), DurationMinutes: int64(p.DurationMinutes), BufferMinutes: int64(p.BufferMinutes),
			NoticeMinutes: int64(p.NoticeMinutes), Link: p.Link, Email: p.Email, CreatedAt: p.CreatedAt.Unix(), UpdatedAt: p.UpdatedAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("save booking page of %s: %w", p.UserID, classifyWriteErr(err))
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *MeetingsRepo) Busy(ctx context.Context, userID string, f calendar.RangeFilter) ([]*calendar.Meeting, error) {
	rows, err := r.q.MeetingListBusy(ctx, sqlcgen.MeetingListBusyParams{UserID: userID, FromAt: f.From.Unix(), ToAt: f.To.Unix()})
	if err != nil {
		return nil, fmt.Errorf("list busy meetings of %s: %w", userID, err)
	}
	return withInvitees(ctx, r.q, rows)
}

func (r *MeetingsRepo) Booking(ctx context.Context, id string) (*calendar.Booking, error) {
	row, err := r.q.BookingGet(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get booking %s: %w", id, notFoundIfNoRows(err))
	}
	return toBooking(row), nil
}

func (r *MeetingsRepo) BookingOfMeeting(ctx context.Context, meetingID string) (*calendar.Booking, error) {
	row, err := r.q.BookingOfMeeting(ctx, meetingID)
	if err != nil {
		return nil, fmt.Errorf("get booking of meeting %s: %w", meetingID, notFoundIfNoRows(err))
	}
	return toBooking(row), nil
}

func (r *MeetingsRepo) SaveBooking(ctx context.Context, m *calendar.Meeting, b *calendar.Booking, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if err := q.MeetingUpsert(ctx, meetingParams(m)); err != nil {
			return fmt.Errorf("save meeting %s: %w", m.ID, classifyWriteErr(err))
		}
		err := q.BookingInsert(ctx, sqlcgen.BookingInsertParams{
			ID: b.ID, MeetingID: b.MeetingID, UserID: b.UserID, Name: b.Name, Company: b.Company, Email: b.Email,
			Note: b.Note, Timezone: b.Timezone, CreatedAt: b.CreatedAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("save booking %s: %w", b.ID, classifyWriteErr(err))
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *MeetingsRepo) CountBookingsSince(ctx context.Context, userID string, since time.Time) (int, error) {
	n, err := r.q.BookingCountSince(ctx, sqlcgen.BookingCountSinceParams{UserID: userID, CreatedAt: since.Unix()})
	if err != nil {
		return 0, fmt.Errorf("count bookings of %s: %w", userID, err)
	}
	return int(n), nil
}

func toBookingPage(row sqlcgen.BookingPage) (*calendar.BookingPage, error) {
	p := &calendar.BookingPage{
		UserID: row.UserID, WorkspaceID: row.WorkspaceID, Slug: row.Slug, Enabled: row.Enabled != 0, Timezone: row.Timezone,
		DurationMinutes: int(row.DurationMinutes), BufferMinutes: int(row.BufferMinutes), NoticeMinutes: int(row.NoticeMinutes),
		Link: row.Link, Email: row.Email, CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC(),
	}
	if err := json.Unmarshal([]byte(row.Hours), &p.Hours); err != nil {
		return nil, fmt.Errorf("decode booking hours of %s: %w", row.UserID, err)
	}
	return p, nil
}

func toBooking(row sqlcgen.Booking) *calendar.Booking {
	return &calendar.Booking{
		ID: row.ID, MeetingID: row.MeetingID, UserID: row.UserID, Name: row.Name, Company: row.Company, Email: row.Email,
		Note: row.Note, Timezone: row.Timezone, CreatedAt: time.Unix(row.CreatedAt, 0).UTC(),
	}
}
