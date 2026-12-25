package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/calendar"
	"github.com/otal-labs/nexul/internal/workspace"
)

// TestMeetingMoved_TellsThePeopleInItTheOldAndNewTimeInTheirOwnTimezone: a move heard before the last one was read replaces its
// notice, whoever moved it hears nothing, and a new title is no news.
func TestMeetingMoved_TellsThePeopleInItTheOldAndNewTimeInTheirOwnTimezone(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	owner := signedIn(uOwner)
	require.NoError(t, f.store.Users.SetTimezone(t.Context(), uReader, "America/New_York"))
	change := func(id string, c calendar.Change) {
		t.Helper()
		_, err := f.svc.calendarSvc.Update(owner, id, c)
		require.NoError(t, err)
		deliverNotifications(t, f.svc, f.store)
	}
	times := func(hour int) calendar.Details {
		starts := time.Date(2099, 3, 9, hour, 0, 0, 0, time.UTC)
		return calendar.Details{StartsAt: &starts, EndsAt: new(starts.Add(time.Hour))}
	}
	plan := times(15)
	plan.Title, plan.InviteeIDs = new("Standup"), &[]string{uReader, uWriter}
	m, err := f.svc.calendarSvc.Create(owner, wsDefault, plan)
	require.NoError(t, err)
	_, err = f.svc.calendarSvc.Reply(signedIn(uWriter), m.ID, calendar.ReplyDeclined)
	require.NoError(t, err)

	change(m.ID, calendar.Change{Details: calendar.Details{Title: new("Sync"), Link: new("https://meet.example.com/sync")}})
	assert.Empty(t, inbox(t, f.svc, uReader, workspace.KindMeetingMoved), "a new title and link are no news")

	change(m.ID, calendar.Change{Details: times(16)})
	change(m.ID, calendar.Change{Details: times(20)})
	assert.Equal(t, []string{"Sync moved to Mon 9 Mar 16:00, was Mon 9 Mar 12:00"}, inbox(t, f.svc, uReader, workspace.KindMeetingMoved))
	assert.Equal(t, []string{"Sync moved to Mon 9 Mar 20:00 UTC, was Mon 9 Mar 16:00 UTC"}, inbox(t, f.svc, uWriter, workspace.KindMeetingMoved), "whoever declined hears of it, as of a cancel")
	assert.Empty(t, inbox(t, f.svc, uOwner, workspace.KindMeetingMoved))

	change(m.ID, calendar.Change{Cancelled: new(true)})
	change(m.ID, calendar.Change{Cancelled: new(false)})
	assert.Equal(t, []string{"Sync is back on, Mon 9 Mar 16:00"}, inbox(t, f.svc, uReader, workspace.KindMeetingRestored))
	assert.Empty(t, inbox(t, f.svc, uOwner, workspace.KindMeetingRestored))
}
