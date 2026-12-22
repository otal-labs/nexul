package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/calendar"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

func TestBookingsRepo_PagesBusyTimeAndBookings(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	_, err := s.db.ExecContext(ctx, `INSERT INTO users (id, login, created_at, updated_at) VALUES ('u-alice', 'alice', 1, 1), ('u-bob', 'bob', 1, 1);
INSERT INTO workspaces (id, name, slug, created_at, updated_at) VALUES ('ws-other', 'Other', 'other', 1, 1), ('ws-left', 'Left', 'left', 1, 1);
INSERT INTO workspaces (id, name, slug, created_at, updated_at, archived_at) VALUES ('ws-archived', 'Archived', 'archived', 1, 1, 1);
INSERT INTO workspace_members (user_id, workspace_id, created_at) VALUES ('u-alice', 'workspace-default', 1), ('u-alice', 'ws-other', 1), ('u-alice', 'ws-archived', 1);`)
	require.NoError(t, err)

	_, err = s.Meetings.BookingPage(ctx, "u-alice")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	now := meetingAt("2026-11-01T08:00:00Z")
	page := &calendar.BookingPage{
		UserID: "u-alice", WorkspaceID: "workspace-default", Slug: "alice", Enabled: true, Timezone: "Europe/London",
		Hours: []calendar.Window{{Day: 1, Start: "09:00", End: "17:00"}}, DurationMinutes: 30, BufferMinutes: 10,
		NoticeMinutes: 60, Link: "https://meet.example.com/alice", Email: "alice@example.com", CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, s.Meetings.SaveBookingPage(ctx, page))
	got, err := s.Meetings.BookingPageBySlug(ctx, "alice")
	require.NoError(t, err)
	assert.Equal(t, page, got, "every field reads back as written")
	err = s.Meetings.SaveBookingPage(ctx, &calendar.BookingPage{UserID: "u-bob", Slug: "alice", Timezone: "UTC", CreatedAt: now, UpdatedAt: now})
	require.ErrorIs(t, err, apperrs.ErrConflict, "two people never share an address")

	organised := newTestMeeting("m-own", "2026-11-02T10:00:00Z", func(m *calendar.Meeting) { m.WorkspaceID = "ws-other" })
	invited := newTestMeeting("m-invited", "2026-11-02T11:00:00Z", func(m *calendar.Meeting) {
		m.OrganiserID, m.Invitees = "u-bob", []calendar.Invitee{{UserID: "u-alice", Reply: calendar.ReplyAccepted}}
	})
	declined := newTestMeeting("m-declined", "2026-11-02T12:00:00Z", func(m *calendar.Meeting) {
		m.OrganiserID, m.Invitees = "u-bob", []calendar.Invitee{{UserID: "u-alice", Reply: calendar.ReplyDeclined}}
	})
	cancelled := newTestMeeting("m-cancelled", "2026-11-02T13:00:00Z", func(m *calendar.Meeting) { m.CancelledAt = &now })
	others := newTestMeeting("m-others", "2026-11-02T14:00:00Z", func(m *calendar.Meeting) { m.OrganiserID = "u-bob" })
	left := newTestMeeting("m-left", "2026-11-02T15:00:00Z", func(m *calendar.Meeting) { m.WorkspaceID = "ws-left" })
	archived := newTestMeeting("m-archived", "2026-11-02T16:00:00Z", func(m *calendar.Meeting) { m.WorkspaceID = "ws-archived" })
	require.NoError(t, s.Meetings.Save(ctx, []*calendar.Meeting{organised, invited, declined, cancelled, others, left, archived}))
	busy, err := s.Meetings.Busy(ctx, "u-alice", calendar.RangeFilter{From: now, To: now.Add(48 * time.Hour)})
	require.NoError(t, err)
	var ids []string
	for _, m := range busy {
		ids = append(ids, m.ID)
	}
	assert.Equal(t, []string{"m-own", "m-invited"}, ids, "busy is every workspace's meetings alice keeps, not declined, cancelled or others', nor where she can't open them")

	call := newTestMeeting("m-call", "2026-11-02T15:00:00Z", func(m *calendar.Meeting) { m.Invitees = []calendar.Invitee{} })
	b := &calendar.Booking{ID: "b-1", MeetingID: "m-call", UserID: "u-alice", Name: "Bob Jones", Company: "Acme", Email: "bob@example.com", Note: "Hi", Timezone: "America/New_York", CreatedAt: now}
	require.NoError(t, s.Meetings.SaveBooking(ctx, call, b, eventbus.OutboxEvent{ID: "evt-b", Topic: calendar.TopicMeetingCreated, Payload: calendar.MeetingEvent{}}))
	assert.Equal(t, 1, count(t, s.db, `SELECT COUNT(*) FROM outbox WHERE id = 'evt-b'`))
	gotBooking, err := s.Meetings.BookingOfMeeting(ctx, "m-call")
	require.NoError(t, err)
	assert.Equal(t, b, gotBooking)
	_, err = s.Meetings.Booking(ctx, "b-none")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	_, err = s.Meetings.BookingOfMeeting(ctx, "m-own")
	require.ErrorIs(t, err, apperrs.ErrNotFound)

	n, err := s.Meetings.CountBookingsSince(ctx, "u-alice", now)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	n, err = s.Meetings.CountBookingsSince(ctx, "u-alice", now.Add(time.Second))
	require.NoError(t, err)
	assert.Zero(t, n)
}
