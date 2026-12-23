package main

import (
	"io"
	"log/slog"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/calendar"
	"github.com/otal-labs/nexul/internal/chat"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// A disabled person's scheduled messages stay unsent, and their return sends none of them late: the repeat goes on from
// its next time, and the one meant for a time that passed waits for them.
func TestClosedAccount_ScheduledMessagesWaitAndAreNeverSentLate(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	s, ctx := f.svc.chatSvc, as(uWriter)
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	schedule := func(body string, repeats chat.Repeat) *chat.ScheduledMessage {
		m, err := s.ScheduleMessage(ctx, f.channel.ID, uWriter, chat.ScheduleInput{Body: body, SendAt: time.Now().Add(time.Hour), Repeats: repeats, Timezone: "UTC"})
		require.NoError(t, err)
		return m
	}
	once, daily := schedule("Release at noon", chat.RepeatNone), schedule("Standup", chat.RepeatDaily)
	posted := func() (n int) {
		_, err := s.SendDueScheduledMessages(t.Context(), quiet)
		require.NoError(t, err)
		require.NoError(t, f.db.QueryRow(`SELECT COUNT(*) FROM messages WHERE conversation_id = ? AND author_id = ?`, f.channel.ID, uWriter).Scan(&n))
		return n
	}

	require.NoError(t, f.svc.authSvc.DisableAccount(as(uOwner), uOwner, uWriter))
	due := time.Now().Add(-time.Hour).Unix()
	_, err := f.db.Exec(`UPDATE scheduled_messages SET starts_at = ?, send_at = ?`, due, due)
	require.NoError(t, err)
	assert.Zero(t, posted(), "while the account is disabled")
	require.NoError(t, f.svc.authSvc.ReactivateAccount(as(uOwner), uOwner, uWriter))
	assert.Zero(t, posted(), "once it is active again")

	missed, err := f.store.Chat.GetScheduledMessage(t.Context(), once.ID)
	require.NoError(t, err)
	assert.True(t, missed.Missed)
	assert.Equal(t, due, missed.SendAt.Unix(), "it still says when it was meant for")
	repeat, err := f.store.Chat.GetScheduledMessage(t.Context(), daily.ID)
	require.NoError(t, err)
	assert.False(t, repeat.Missed)
	assert.Equal(t, due+24*3600, repeat.SendAt.Unix())

	body := "Release at two"
	edited, err := s.UpdateScheduledMessage(ctx, once.ID, uWriter, chat.ScheduleChange{Body: &body})
	require.NoError(t, err)
	assert.True(t, edited.Missed)
	assert.Zero(t, posted(), "changing only its text sends nothing")
	_, err = s.SendScheduledMessageNow(ctx, once.ID, uWriter, time.Time{})
	require.NoError(t, err)
	assert.Equal(t, 1, posted(), "its author sends it")
}

// A disabled person's booking page answers as one that is switched off, and opens again with their account.
func TestClosedAccount_BookingPageTakesNoBookings(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	s, on, slug, home := f.svc.calendarSvc, true, "alice", wsDefault
	_, err := s.UpdateBookingPage(signedIn(uOwner), calendar.BookingPatch{Enabled: &on, Slug: &slug, WorkspaceID: &home})
	require.NoError(t, err)
	page, err := s.PublicBookingPage(t.Context(), slug)
	require.NoError(t, err)
	require.Greater(t, len(page.Slots), 2)
	request := func(c calendar.Challenge, slot time.Time) calendar.BookingRequest {
		nonce := 0
		for !calendar.Solves(c.Token, strconv.Itoa(nonce), c.Bits) {
			nonce++
		}
		return calendar.BookingRequest{StartsAt: slot, Name: "Sam", Email: "sam@example.com", Timezone: "UTC", Challenge: c.Token, Nonce: strconv.Itoa(nonce)}
	}
	// The first slot can pass between the page and the booking, so the next two are used.
	booked, err := s.Book(t.Context(), slug, "192.0.2.1", request(page.Challenge, page.Slots[1]))
	require.NoError(t, err)
	again, err := s.PublicBookingPage(t.Context(), slug)
	require.NoError(t, err)

	_, err = f.db.Exec(`UPDATE users SET account_status = 'disabled' WHERE id = ?`, uOwner)
	require.NoError(t, err)
	_, err = s.PublicBookingPage(t.Context(), slug)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	_, err = s.Book(t.Context(), slug, "192.0.2.1", request(again.Challenge, page.Slots[2]))
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a form opened before the account was disabled books nothing")
	_, err = s.RescheduleBooking(t.Context(), booked.ID, booked.Token, page.Slots[2])
	require.ErrorIs(t, err, apperrs.ErrConflict)
	view, err := s.CancelBooking(t.Context(), booked.ID, booked.Token)
	require.NoError(t, err, "the visitor can still call it off")
	assert.True(t, view.Cancelled)

	_, err = f.db.Exec(`UPDATE users SET account_status = 'active' WHERE id = ?`, uOwner)
	require.NoError(t, err)
	_, err = s.PublicBookingPage(t.Context(), slug)
	require.NoError(t, err)
}

// A disabled account's phone stays signed in for the day it is active again, and hears nothing until then: a push names the
// workspace something happened in.
func TestClosedAccount_ItsPhoneIsSentNoPush(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	now := time.Now()
	phone := &auth.Session{ID: "ses-phone", UserID: uReader, Client: auth.ClientPhone, TokenHash: "h-phone", CreatedAt: now, LastActiveAt: now, ExpiresAt: now.Add(time.Hour)}
	require.NoError(t, f.store.Sessions.CreateSession(t.Context(), phone))
	require.NoError(t, f.svc.authSvc.SetPushToken(t.Context(), phone, "ExponentPushToken[a]"))
	phones := func() int {
		targets, err := f.store.Sessions.ListPushTargets(t.Context(), []string{uReader})
		require.NoError(t, err)
		return len(targets)
	}
	assert.Equal(t, 1, phones())
	require.NoError(t, f.svc.authSvc.DisableAccount(as(uOwner), uOwner, uReader))
	assert.Zero(t, phones())
	require.NoError(t, f.svc.authSvc.ReactivateAccount(as(uOwner), uOwner, uReader))
	assert.Equal(t, 1, phones())
}
