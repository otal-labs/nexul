package workspace

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

func meetingPayload(extra map[string]any) map[string]any {
	p := map[string]any{
		"meeting":  map[string]any{"id": "m-1", "workspace_id": "ws-1", "organiser_id": "u1", "title": "Standup"},
		"actor_id": "u1", "user_ids": []string{"u1", "u2", "u3"}, "invited_ids": []string{},
	}
	for k, v := range extra {
		p[k] = v
	}
	return p
}

func TestHandleMeetingEvents(t *testing.T) {
	tests := []struct {
		name      string
		topic     string
		handle    func(*testing.T, *NotificationService, map[string]any) error
		payload   map[string]any
		wantKind  Kind
		wantTitle string
		wantTo    []string
	}{
		{"an invite tells only who was just invited", "meeting.updated", func(t *testing.T, s *NotificationService, p map[string]any) error {
			return HandleMeetingChanged(t.Context(), s, notifEvFor(t, "meeting.updated", p))
		}, meetingPayload(map[string]any{"invited_ids": []string{"u3"}}), KindMeetingInvited, "Invited to Standup", []string{"u3"}},
		{"a visitor's booking tells the organiser who booked", "meeting.created", func(t *testing.T, s *NotificationService, p map[string]any) error {
			return HandleMeetingChanged(t.Context(), s, notifEvFor(t, "meeting.created", p))
		}, meetingPayload(map[string]any{"actor_id": "", "user_ids": []string{"u1"}, "booked_by": "Dana Fox"}), KindMeetingBooked, "Dana Fox booked a call", []string{"u1"}},
		{"a visitor moving their call tells the organiser", "meeting.updated", func(t *testing.T, s *NotificationService, p map[string]any) error {
			return HandleMeetingChanged(t.Context(), s, notifEvFor(t, "meeting.updated", p))
		}, meetingPayload(map[string]any{"actor_id": "", "user_ids": []string{"u1"}, "booked_by": "Dana Fox"}), KindMeetingBooked, "Dana Fox moved their call", []string{"u1"}},
		{"a cancellation tells everyone but who cancelled", "meeting.cancelled", func(t *testing.T, s *NotificationService, p map[string]any) error {
			return HandleMeetingCancelled(t.Context(), s, notifEvFor(t, "meeting.cancelled", p))
		}, meetingPayload(nil), KindMeetingCancelled, "Standup was cancelled", []string{"u2", "u3"}},
		{"one date of a series called off is named, as the day it is where the series repeats", "meeting.cancelled", func(t *testing.T, s *NotificationService, p map[string]any) error {
			return HandleMeetingCancelled(t.Context(), s, notifEvFor(t, "meeting.cancelled", p))
		}, meetingPayload(map[string]any{"meeting": map[string]any{
			"id": "m-1", "workspace_id": "ws-1", "organiser_id": "u1", "title": "Standup", "series_id": "m-0", "repeats": "none",
			"timezone": "Australia/Sydney", "starts_at": time.Date(2027, 3, 7, 22, 0, 0, 0, time.UTC),
		}}), KindMeetingCancelled, "Standup on Mon 8 Mar was cancelled", []string{"u2", "u3"}},
		{"a series called off from a date still ahead names it", "meeting.cancelled", func(t *testing.T, s *NotificationService, p map[string]any) error {
			return HandleMeetingCancelled(t.Context(), s, notifEvFor(t, "meeting.cancelled", p))
		}, meetingPayload(map[string]any{"meeting": map[string]any{
			"id": "m-1", "workspace_id": "ws-1", "organiser_id": "u1", "title": "Standup", "repeats": "weekly",
			"timezone": "UTC", "starts_at": time.Date(2027, 3, 8, 10, 0, 0, 0, time.UTC),
		}}), KindMeetingCancelled, "Standup was cancelled from Mon 8 Mar on", []string{"u2", "u3"}},
		{"the middle part of a split series names its end, not the day the next part starts", "meeting.cancelled", func(t *testing.T, s *NotificationService, p map[string]any) error {
			return HandleMeetingCancelled(t.Context(), s, notifEvFor(t, "meeting.cancelled", p))
		}, meetingPayload(map[string]any{"meeting": map[string]any{
			"id": "m-1", "workspace_id": "ws-1", "organiser_id": "u1", "title": "Standup", "repeats": "daily",
			"timezone": "Australia/Sydney", "starts_at": time.Date(2027, 3, 7, 22, 0, 0, 0, time.UTC), "repeat_until": time.Date(2027, 3, 11, 21, 59, 59, 0, time.UTC),
		}}), KindMeetingCancelled, "Standup was cancelled from Mon 8 Mar until Thu 11 Mar", []string{"u2", "u3"}},
		{"a series called off whole with an end of its own names that day", "meeting.cancelled", func(t *testing.T, s *NotificationService, p map[string]any) error {
			return HandleMeetingCancelled(t.Context(), s, notifEvFor(t, "meeting.cancelled", p))
		}, meetingPayload(map[string]any{"meeting": map[string]any{
			"id": "m-1", "workspace_id": "ws-1", "organiser_id": "u1", "title": "Standup", "repeats": "daily",
			"timezone": "UTC", "starts_at": time.Date(2027, 3, 8, 10, 0, 0, 0, time.UTC), "repeat_until": time.Date(2027, 3, 12, 23, 59, 59, 0, time.UTC),
		}}), KindMeetingCancelled, "Standup was cancelled from Mon 8 Mar until Fri 12 Mar", []string{"u2", "u3"}},
		{"a reminder tells every attendee how soon", "meeting.reminder_due", func(t *testing.T, s *NotificationService, p map[string]any) error {
			return HandleMeetingReminder(t.Context(), s, notifEvFor(t, "meeting.reminder_due", p))
		}, meetingPayload(map[string]any{"actor_id": "", "occurrence_starts_at": notifFixedNow.Add(10 * time.Minute)}),
			KindMeetingReminder, "Standup starts in 10 minutes", []string{"u1", "u2", "u3"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeNotifRepo()
			s := newTestNotifService(repo, newFakeNotifUsers(notifUser("u1", "alice"), notifUser("u2", "bob"), notifUser("u3", "carol")))

			require.NoError(t, tt.handle(t, s, tt.payload))

			for _, uid := range []string{"u1", "u2", "u3"} {
				ns := repo.notifsFor(uid)
				if !containsString(tt.wantTo, uid) {
					assert.Empty(t, ns, uid)
					continue
				}
				require.Len(t, ns, 1, uid)
				assert.Equal(t, tt.wantKind, ns[0].Kind)
				assert.Equal(t, SubjectMeeting, ns[0].SubjectType)
				assert.Equal(t, "m-1", ns[0].SubjectID)
				assert.Equal(t, tt.wantTitle, ns[0].SubjectTitle)
				assert.Equal(t, "ws-1", ns[0].WorkspaceID)
			}
		})
	}
}

// TestHandleMeetingChanged_TellsOfAMoveInEachReadersTimezone: u2 reads in Sydney, u3's app never said where it is.
func TestHandleMeetingChanged_TellsOfAMoveInEachReadersTimezone(t *testing.T) {
	at := func(day, hour int) time.Time { return time.Date(2027, 3, day, hour, 0, 0, 0, time.UTC) }
	meeting := func(extra map[string]any) map[string]any {
		m := map[string]any{"id": "m-1", "workspace_id": "ws-1", "organiser_id": "u1", "title": "Standup", "repeats": "none", "timezone": "UTC", "starts_at": at(9, 14)}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	moved := map[string]any{"starts_at": at(9, 14), "ends_at": at(9, 15), "was_starts_at": at(8, 10), "was_ends_at": at(8, 11)}
	longer := map[string]any{"starts_at": at(8, 10), "ends_at": at(8, 12), "was_starts_at": at(8, 10), "was_ends_at": at(8, 11)}
	zoned := map[string]any{"starts_at": at(9, 14), "ends_at": at(9, 15), "was_starts_at": at(9, 13), "was_ends_at": at(9, 14), "new_timezone": true}
	weekly := map[string]any{"repeats": "weekly", "starts_at": at(1, 14)}
	for name, tc := range map[string]struct {
		topic   string
		payload map[string]any
		kind    Kind
		sydney  string
		unknown string
	}{
		"a move":                      {"meeting.updated", map[string]any{"meeting": meeting(nil), "moved": moved}, KindMeetingMoved, "Standup moved to Wed 10 Mar 01:00, was Mon 8 Mar 21:00", "Standup moved to Tue 9 Mar 14:00 UTC, was Mon 8 Mar 10:00 UTC"},
		"a later end":                 {"meeting.updated", map[string]any{"meeting": meeting(nil), "moved": longer}, KindMeetingMoved, "Standup now ends Mon 8 Mar 23:00, was Mon 8 Mar 22:00", "Standup now ends Mon 8 Mar 12:00 UTC, was Mon 8 Mar 11:00 UTC"},
		"a series":                    {"meeting.updated", map[string]any{"meeting": meeting(weekly), "moved": moved}, KindMeetingMoved, "Standup moved to Wed 10 Mar 01:00, was Mon 8 Mar 21:00, and later dates with it", "Standup moved to Tue 9 Mar 14:00 UTC, was Mon 8 Mar 10:00 UTC, and later dates with it"},
		"a series in a new time zone": {"meeting.updated", map[string]any{"meeting": meeting(map[string]any{"repeats": "weekly", "timezone": "Europe/London"}), "moved": zoned}, KindMeetingMoved, "Standup moved to Wed 10 Mar 01:00, was Wed 10 Mar 00:00, and later dates keep to Europe/London time", "Standup moved to Tue 9 Mar 14:00 UTC, was Tue 9 Mar 13:00 UTC, and later dates keep to Europe/London time"},
		"a series that ends":          {"meeting.created", map[string]any{"meeting": meeting(map[string]any{"repeats": "weekly", "repeat_until": at(23, 13)}), "moved": moved}, KindMeetingMoved, "Standup moved to Wed 10 Mar 01:00, was Mon 8 Mar 21:00, and later dates until Tue 23 Mar with it", "Standup moved to Tue 9 Mar 14:00 UTC, was Mon 8 Mar 10:00 UTC, and later dates until Mon 22 Mar with it"},
		"put back on":                 {"meeting.restored", map[string]any{"meeting": meeting(nil)}, KindMeetingRestored, "Standup is back on, Wed 10 Mar 01:00", "Standup is back on, Tue 9 Mar 14:00 UTC"},
		"put back moved":              {"meeting.restored", map[string]any{"meeting": meeting(nil), "moved": moved}, KindMeetingRestored, "Standup is back on and moved to Wed 10 Mar 01:00, was Mon 8 Mar 21:00", "Standup is back on and moved to Tue 9 Mar 14:00 UTC, was Mon 8 Mar 10:00 UTC"},
		"a series put back":           {"meeting.restored", map[string]any{"meeting": meeting(map[string]any{"repeats": "weekly"})}, KindMeetingRestored, "Standup is back on from Wed 10 Mar 01:00", "Standup is back on from Tue 9 Mar 14:00 UTC"},
		"a series under way put back": {"meeting.restored", map[string]any{"meeting": meeting(map[string]any{"repeats": "weekly", "starts_at": at(9, 14).AddDate(-5, 0, 0)})}, KindMeetingRestored, "Standup is back on", "Standup is back on"},
	} {
		t.Run(name, func(t *testing.T) {
			repo, users := newFakeNotifRepo(), newFakeNotifUsers(notifUser("u1", "alice"), notifUser("u2", "bob"), notifUser("u3", "carol"))
			users.zones = map[string]string{"u2": "Australia/Sydney"}
			s := newTestNotifService(repo, users)
			require.NoError(t, HandleMeetingChanged(t.Context(), s, notifEvFor(t, tc.topic, meetingPayload(tc.payload))))
			assert.Empty(t, repo.notifsFor("u1"), "whoever changed it")
			for uid, want := range map[string]string{"u2": tc.sydney, "u3": tc.unknown} {
				require.Len(t, repo.notifsFor(uid), 1)
				assert.Equal(t, want, repo.notifsFor(uid)[0].SubjectTitle)
				assert.Equal(t, tc.kind, repo.notifsFor(uid)[0].Kind)
			}
		})
	}
}

// TestHandleMeetingChanged_AMoveTellsEachPersonOneThing: who it invited is told of the invite, who it took off nothing, and a
// visitor's move tells the organiser who moved it and everyone else that it moved.
func TestHandleMeetingChanged_AMoveTellsEachPersonOneThing(t *testing.T) {
	start := time.Date(2027, 3, 8, 10, 0, 0, 0, time.UTC)
	moved := map[string]any{"starts_at": start, "ends_at": start.Add(time.Hour), "was_starts_at": start.AddDate(0, 0, -1), "was_ends_at": start.AddDate(0, 0, -1).Add(time.Hour)}
	for name, tc := range map[string]struct {
		payload map[string]any
		want    map[string][]Kind
	}{
		"with invites of its own": {map[string]any{"user_ids": []string{"u1", "u2", "u3", "u4"}, "invited_ids": []string{"u2"}, "uninvited_ids": []string{"u3"}}, map[string][]Kind{"u2": {KindMeetingInvited}, "u4": {KindMeetingMoved}}},
		"by the visitor":          {map[string]any{"actor_id": "", "user_ids": []string{"u1", "u2"}, "booked_by": "Dana Fox"}, map[string][]Kind{"u1": {KindMeetingBooked}, "u2": {KindMeetingMoved}}},
	} {
		t.Run(name, func(t *testing.T) {
			repo := newFakeNotifRepo()
			tc.payload["moved"] = moved
			require.NoError(t, HandleMeetingChanged(t.Context(), newTestNotifService(repo, newFakeNotifUsers()), notifEvFor(t, "meeting.updated", meetingPayload(tc.payload))))
			got := map[string][]Kind{}
			for _, uid := range []string{"u1", "u2", "u3", "u4"} {
				for _, n := range repo.notifsFor(uid) {
					got[uid] = append(got[uid], n.Kind)
				}
			}
			assert.Equal(t, tc.want, got)
		})
	}
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func TestHandleMeetingChanged_NobodyNewlyInvitedIsNoNotice(t *testing.T) {
	repo := newFakeNotifRepo()
	s := newTestNotifService(repo, newFakeNotifUsers(notifUser("u2", "bob")))
	require.NoError(t, HandleMeetingChanged(t.Context(), s, notifEvFor(t, "meeting.updated", meetingPayload(nil))))
	assert.Empty(t, repo.notifsFor("u2"))
}

func TestHandleMeetingEvents_ABrokenPayloadIsFatal(t *testing.T) {
	repo := newFakeNotifRepo()
	s := newTestNotifService(repo, newFakeNotifUsers())
	for _, handle := range []func() error{
		func() error {
			return HandleMeetingChanged(t.Context(), s, notifEvFor(t, "meeting.created", map[string]any{"meeting": "nope"}))
		},
		func() error {
			return HandleMeetingCancelled(t.Context(), s, notifEvFor(t, "meeting.cancelled", map[string]any{"meeting": map[string]any{}}))
		},
		func() error {
			return HandleMeetingReminder(t.Context(), s, notifEvFor(t, "meeting.reminder_due", map[string]any{"meeting": 1}))
		},
		func() error {
			return HandleDueDateReminder(t.Context(), s, notifEvFor(t, "due_date.reminder_due", map[string]any{"ticket_id": 1}))
		},
		func() error {
			return HandleDueDateReminder(t.Context(), s, notifEvFor(t, "due_date.reminder_due", map[string]any{}))
		},
	} {
		require.ErrorIs(t, handle(), apperrs.ErrFatal)
	}
}

func TestHandleDueDateReminder_TellsTheDeveloper(t *testing.T) {
	repo := newFakeNotifRepo()
	s := newTestNotifService(repo, newFakeNotifUsers(notifUser("u2", "bob")))
	ev := notifEvFor(t, "due_date.reminder_due", map[string]any{
		"ticket_id": "t-1", "project_id": "p-1", "workspace_id": "ws-1", "key": "REF-7", "title": "Ship it", "due_on": "2026-11-03", "user_ids": []string{"u2"},
	})

	require.NoError(t, HandleDueDateReminder(t.Context(), s, ev))
	require.NoError(t, HandleDueDateReminder(t.Context(), s, ev), "a redelivery adds nothing")

	require.Len(t, repo.notifsFor("u2"), 1)
	n := repo.notifsFor("u2")[0]
	assert.Equal(t, KindTicketDueSoon, n.Kind)
	assert.Equal(t, SubjectTicket, n.SubjectType)
	assert.Equal(t, "REF-7 Ship it is due on Tue 3 Nov", n.SubjectTitle)
}

func TestStartsIn(t *testing.T) {
	for d, want := range map[time.Duration]string{
		-time.Minute:                 "starts now",
		0:                            "starts now",
		30 * time.Second:             "starts in 1 minute",
		10 * time.Minute:             "starts in 10 minutes",
		59*time.Minute + time.Second: "starts in 1 hour",
		61 * time.Minute:             "starts in 1 hour",
		5 * time.Hour:                "starts in 5 hours",
		3 * 24 * time.Hour:           "starts in 3 days",
	} {
		assert.Equal(t, want, startsIn(d), d.String())
	}
}

func TestHandleMeetingReminder_LeavesOutWhoLeftTheWorkspace(t *testing.T) {
	repo := newFakeNotifRepo()
	members := &fakeMemberStore{byWorkspace: map[string][]string{"ws-1": {"u1", "u2"}}}
	s := newTestNotifServiceWith(repo, newFakeNotifUsers(notifUser("u1", "alice"), notifUser("u2", "bob"), notifUser("u3", "carol")), members, &fakeAccessChecker{})

	require.NoError(t, HandleMeetingReminder(t.Context(), s, notifEvFor(t, "meeting.reminder_due", meetingPayload(map[string]any{"actor_id": ""}))))

	assert.Len(t, repo.notifsFor("u1"), 1)
	assert.Len(t, repo.notifsFor("u2"), 1)
	assert.Empty(t, repo.notifsFor("u3"), "carol is no longer in the workspace")

	members.err = errors.New("db down")
	require.Error(t, HandleMeetingReminder(t.Context(), s, notifEvFor(t, "meeting.reminder_due", meetingPayload(map[string]any{"actor_id": ""}))))
}
