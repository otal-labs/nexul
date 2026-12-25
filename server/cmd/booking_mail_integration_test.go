package main

import (
	"bytes"
	"log/slog"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/calendar"
	"github.com/otal-labs/nexul/internal/connectors"
	"github.com/otal-labs/nexul/internal/email"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/mail/mailtest"
)

// The error of a consumer is kept with the failed event, which whoever reads the instance's settings lists, and a mail
// server quotes the address it refuses: a visitor's, or the one a member keeps for their own bookings.
func TestIntegration_ARefusedBookingMailNamesNobody(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	sink := mailtest.Start(t)
	require.NoError(t, f.store.Connectors.SaveCredentials(t.Context(), connectors.Credentials{ConnectorID: "email", ManualFields: sink.Fields("team@example.com")}))
	_, err := f.svc.emailSvc.Update(identitytest.OwnDevice(signedIn(uOwner)), email.Patch{Enabled: new(true)})
	require.NoError(t, err)
	_, err = f.store.Settings.Set(t.Context(), "https://nexul.example.com")
	require.NoError(t, err)
	s, on, slug, home, own := f.svc.calendarSvc, true, "alice", wsDefault, "alice.private@example.com"
	_, err = s.UpdateBookingPage(signedIn(uOwner), calendar.BookingPatch{Enabled: &on, Slug: &slug, WorkspaceID: &home, Email: &own})
	require.NoError(t, err)
	page, err := s.PublicBookingPage(t.Context(), slug)
	require.NoError(t, err)
	require.Greater(t, len(page.Slots), 1)
	nonce := 0
	for !calendar.Solves(page.Challenge.Token, strconv.Itoa(nonce), page.Challenge.Bits) {
		nonce++
	}
	_, err = s.Book(t.Context(), slug, "192.0.2.1", calendar.BookingRequest{StartsAt: page.Slots[1], Name: "Sam", Email: "sam.visitor@example.com",
		Timezone: "UTC", Challenge: page.Challenge.Token, Nonce: strconv.Itoa(nonce)})
	require.NoError(t, err)
	var payload []byte
	require.NoError(t, f.db.QueryRow(`SELECT payload FROM outbox WHERE topic = ? ORDER BY rowid DESC LIMIT 1`, calendar.TopicMeetingCreated).Scan(&payload))
	var logged bytes.Buffer
	ctx := logging.CtxWithLogger(t.Context(), slog.New(slog.NewTextHandler(&logged, nil)))
	created := eventbus.Event{ID: "evt-booked", Topic: calendar.TopicMeetingCreated, Payload: payload}

	sink.Answer("sam.visitor@example.com", "451 4.7.1 <sam.visitor@example.com>: greylisted")
	err = s.HandleBookingMail(ctx, created)
	require.ErrorIs(t, err, apperrs.ErrRetryable)
	assert.NotContains(t, err.Error(), "sam.visitor")

	for _, final := range []string{"550 5.1.1 <sam.visitor@example.com>: sam.visitor unknown", mailtest.HangUp} {
		sink.Answer("sam.visitor@example.com", final)
		require.NoError(t, s.HandleBookingMail(ctx, created), "refused for good, or taken with no answer, it is not sent again")
	}
	assert.Len(t, sink.Mails(), 1, "the one it took")
	require.NoError(t, s.HandleBookingMemberMail(ctx, created))
	assert.Len(t, sink.Mails(), 2, "the member hears of it all the same")

	sink.Answer(own, "451 4.7.1 <"+own+">: greylisted")
	err = s.HandleBookingMemberMail(ctx, created)
	require.ErrorIs(t, err, apperrs.ErrRetryable)
	assert.NotContains(t, err.Error(), "alice.private")
	sink.Answer(own, "550 5.1.1 <"+own+">: unknown")
	require.NoError(t, s.HandleBookingMemberMail(ctx, created))
	assert.Contains(t, logged.String(), "booking email to its member failed")
	assert.NotContains(t, logged.String(), "alice.private")
	assert.NotContains(t, logged.String(), "sam.visitor")
}
