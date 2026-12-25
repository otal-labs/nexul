package storage

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/calendar"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

func meetingAt(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

func newTestMeeting(id string, start string, opts ...func(*calendar.Meeting)) *calendar.Meeting {
	st := meetingAt(start)
	m := &calendar.Meeting{
		ID: id, WorkspaceID: "workspace-default", OrganiserID: "u-alice", Title: "Standup", Timezone: "UTC",
		StartsAt: st, EndsAt: st.Add(30 * time.Minute), Repeats: calendar.RepeatNone, RemindMinutes: 10,
		Invitees: []calendar.Invitee{{UserID: "u-bob", Reply: calendar.ReplyPending}}, CreatedAt: st, UpdatedAt: st,
	}
	for _, o := range opts {
		o(m)
	}
	return m
}

// saveReply stores bob's answer to a meeting.
func saveReply(t *testing.T, s *Store, id string, reply calendar.Reply, at time.Time) {
	t.Helper()
	require.NoError(t, s.Meetings.Change(t.Context(), id, func(*calendar.Meeting, []*calendar.Meeting) (calendar.Changed, error) {
		return calendar.Changed{Reply: &calendar.ReplyWrite{MeetingIDs: []string{id}, UserID: "u-bob", Reply: reply, At: at}}, nil
	}))
}

// TestMeetingsRepo_SaveKeepsRepliesAndReadsInvitees saves a meeting, records a reply, saves it again with another
// invitee: the reply survives, the event lands in the outbox, and every field reads back as written.
func TestMeetingsRepo_SaveKeepsRepliesAndReadsInvitees(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	remind := meetingAt("2026-11-02T09:50:00Z")
	m := newTestMeeting("m-1", "2026-11-02T10:00:00Z", func(m *calendar.Meeting) {
		m.Repeats, m.Link, m.Notes, m.NextRemindAt, m.NextOccurrence = calendar.RepeatWeekly, "https://meet.example.com/x", "Notes", &remind, &m.StartsAt
	})
	require.NoError(t, s.Meetings.Save(ctx, []*calendar.Meeting{m}, eventbus.OutboxEvent{ID: "evt-1", Topic: calendar.TopicMeetingCreated, Payload: calendar.MeetingEvent{}}))
	assert.Equal(t, 1, count(t, s.db, `SELECT COUNT(*) FROM outbox WHERE id = 'evt-1'`))

	repliedAt := meetingAt("2026-11-01T12:00:00Z")
	saveReply(t, s, "m-1", calendar.ReplyAccepted, repliedAt)

	m.Title = "Sync"
	m.Invitees = []calendar.Invitee{{UserID: "u-bob", Reply: calendar.ReplyPending}, {UserID: "u-carol", Reply: calendar.ReplyPending}}
	require.NoError(t, s.Meetings.Save(ctx, []*calendar.Meeting{m}))

	got, err := s.Meetings.Get(ctx, "m-1")
	require.NoError(t, err)
	assert.Equal(t, "Sync", got.Title)
	assert.Equal(t, "https://meet.example.com/x", got.Link)
	assert.Equal(t, calendar.RepeatWeekly, got.Repeats)
	assert.Equal(t, remind, *got.NextRemindAt)
	require.Len(t, got.Invitees, 2)
	assert.Equal(t, calendar.ReplyAccepted, got.Invitees[0].Reply, "a stored reply outlives the save")
	assert.Equal(t, repliedAt, *got.Invitees[0].RepliedAt)

	m.Invitees = m.Invitees[1:]
	require.NoError(t, s.Meetings.Save(ctx, []*calendar.Meeting{m}))
	got, err = s.Meetings.Get(ctx, "m-1")
	require.NoError(t, err)
	assert.Equal(t, []string{"u-carol"}, got.InviteeIDs(), "an uninvited person goes")

	_, err = s.Meetings.Get(ctx, "m-gone")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestMeetingsRepo_ListsWhatAPersonSeesInARange(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	until := meetingAt("2026-10-20T10:00:00Z")
	require.NoError(t, s.Meetings.Save(ctx, []*calendar.Meeting{
		newTestMeeting("m-in", "2026-11-03T10:00:00Z"),
		newTestMeeting("m-before", "2026-10-20T10:00:00Z"),
		newTestMeeting("m-after", "2026-12-03T10:00:00Z"),
		newTestMeeting("m-series", "2026-09-01T10:00:00Z", func(m *calendar.Meeting) { m.Repeats = calendar.RepeatWeekly }),
		newTestMeeting("m-ended", "2026-09-01T10:00:00Z", func(m *calendar.Meeting) { m.Repeats, m.RepeatUntil = calendar.RepeatWeekly, &until }),
		newTestMeeting("m-other", "2026-11-04T10:00:00Z", func(m *calendar.Meeting) { m.Invitees = nil }),
		newTestMeeting("m-dave", "2026-11-04T11:00:00Z", func(m *calendar.Meeting) { m.OrganiserID = "u-dave"; m.Invitees = nil }),
	}))
	from, to := meetingAt("2026-11-01T00:00:00Z"), meetingAt("2026-11-30T00:00:00Z")

	ids := func(ms []*calendar.Meeting) []string {
		out := make([]string, len(ms))
		for i, m := range ms {
			out[i] = m.ID
		}
		return out
	}
	bob, err := s.Meetings.ListVisible(ctx, "workspace-default", "u-bob", calendar.RangeFilter{From: from, To: to})
	require.NoError(t, err)
	assert.Equal(t, []string{"m-series", "m-in"}, ids(bob), "invited, in the range, or a series still going")
	alice, err := s.Meetings.ListVisible(ctx, "workspace-default", "u-alice", calendar.RangeFilter{From: from, To: to})
	require.NoError(t, err)
	assert.Equal(t, []string{"m-series", "m-in", "m-other"}, ids(alice), "the organiser sees what they invited nobody to")

	page, total, err := s.Meetings.PageVisible(ctx, "workspace-default", "u-bob", calendar.RangeFilter{}, paging.Window{Limit: 2, Offset: 1})
	require.NoError(t, err)
	assert.Equal(t, 5, total)
	assert.Equal(t, []string{"m-series", "m-before"}, ids(page), "by start, then id")
	page, total, err = s.Meetings.PageVisible(ctx, "workspace-default", "u-bob", calendar.RangeFilter{From: from}, paging.Window{Limit: 10})
	require.NoError(t, err)
	assert.Equal(t, 3, total)
	assert.Equal(t, []string{"m-series", "m-in", "m-after"}, ids(page))
	page, total, err = s.Meetings.PageVisible(ctx, "workspace-default", "u-bob", calendar.RangeFilter{To: from}, paging.Window{Limit: 10, Offset: 10})
	require.NoError(t, err)
	assert.Equal(t, 3, total)
	assert.Empty(t, page)
}

func TestMeetingsRepo_ReplacementsAndReminders(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	slot := meetingAt("2026-11-09T10:00:00Z")
	early, late := meetingAt("2026-11-02T09:50:00Z"), meetingAt("2026-11-09T09:50:00Z")
	require.NoError(t, s.Meetings.Save(ctx, []*calendar.Meeting{
		newTestMeeting("m-series", "2026-11-02T10:00:00Z", func(m *calendar.Meeting) {
			m.Repeats, m.NextRemindAt, m.NextOccurrence = calendar.RepeatWeekly, &early, &m.StartsAt
		}),
		newTestMeeting("m-one", "2026-11-09T12:00:00Z", func(m *calendar.Meeting) { m.SeriesID, m.ReplacesAt, m.NextRemindAt = "m-series", &slot, &late }),
	}))

	rs, err := s.Meetings.Replacements(ctx, []string{"m-series"})
	require.NoError(t, err)
	require.Len(t, rs, 1)
	assert.Equal(t, slot, *rs[0].ReplacesAt)
	none, err := s.Meetings.Replacements(ctx, nil)
	require.NoError(t, err)
	assert.Empty(t, none)

	next, ok, err := s.Meetings.NextReminder(ctx)
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, early, next)

	due, err := s.Meetings.RemindersDue(ctx, early)
	require.NoError(t, err)
	require.Len(t, due, 1)
	series := due[0]
	series.NextRemindAt = &late
	ev := eventbus.OutboxEvent{ID: "evt-remind", Topic: calendar.TopicReminderDue, Payload: calendar.ReminderEvent{}}
	require.NoError(t, s.Meetings.MarkReminded(ctx, series, early, ev))
	assert.Equal(t, 1, count(t, s.db, `SELECT COUNT(*) FROM outbox WHERE id = 'evt-remind'`))

	again := eventbus.OutboxEvent{ID: "evt-again", Topic: calendar.TopicReminderDue, Payload: calendar.ReminderEvent{}}
	require.NoError(t, s.Meetings.MarkReminded(ctx, series, early, again))
	assert.Zero(t, count(t, s.db, `SELECT COUNT(*) FROM outbox WHERE id = 'evt-again'`), "a plan already moved on sends nothing")

	series.NextRemindAt, series.NextOccurrence = nil, nil
	require.NoError(t, s.Meetings.MarkReminded(ctx, series, late))
	require.NoError(t, s.Meetings.MarkReminded(ctx, due[0], late))
	_, ok, err = s.Meetings.NextReminder(ctx)
	require.NoError(t, err)
	assert.True(t, ok, "the one occurrence still has its own")
}

func TestMeetingsRepo_DueTickets(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	_, err := s.db.Exec(`
INSERT INTO users (id, login, created_at, updated_at, timezone) VALUES ('u-dev', 'dev', 1, 1, 'Europe/London');
INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES ('p-due', 'Due', 'DUE', 1, 'workspace-default', 1, 1);
INSERT INTO statuses (id, project_id, name, position, kind, created_at, updated_at) VALUES
    ('s-open', 'p-due', 'Open', 1, 'backlog', 1, 1), ('s-done', 'p-due', 'Done', 2, 'done', 1, 1);
INSERT INTO tickets (id, project_id, title, status, number, developer, due_on, created_at, updated_at) VALUES
    ('t-due', 'p-due', 'Ship it', 's-open', 7, 'u-dev', '2026-11-03', 1, 1),
    ('t-done', 'p-due', 'Shipped', 's-done', 8, 'u-dev', '2026-11-03', 1, 1),
    ('t-nobody', 'p-due', 'Unowned', 's-open', 9, '', '2026-11-03', 1, 1),
    ('t-later', 'p-due', 'Later', 's-open', 10, 'u-dev', '2026-12-03', 1, 1),
    ('t-none', 'p-due', 'Whenever', 's-open', 11, 'u-dev', '', 1, 1);`)
	require.NoError(t, err)

	due, err := s.Meetings.DueTickets(ctx, "2026-11-01", "2026-11-04")
	require.NoError(t, err)
	assert.Equal(t, []calendar.DueTicket{{
		TicketID: "t-due", ProjectID: "p-due", WorkspaceID: "workspace-default", Key: "DUE-7", Title: "Ship it", DueOn: "2026-11-03",
		DeveloperID: "u-dev", Timezone: "Europe/London",
	}}, due, "not done, has a developer, due in the range")

	ev := eventbus.OutboxEvent{ID: "evt-due", Topic: calendar.TopicDueDateReminder, Payload: calendar.DueDateReminderEvent{}}
	require.NoError(t, s.Meetings.MarkTicketReminded(ctx, "t-due", "2026-11-03", meetingAt("2026-11-02T09:00:00Z"), ev))
	due, err = s.Meetings.DueTickets(ctx, "2026-11-01", "2026-11-04")
	require.NoError(t, err)
	assert.Empty(t, due, "reminded of that date")

	_, err = s.db.Exec(`UPDATE tickets SET due_on = '2026-11-04' WHERE id = 't-due'`)
	require.NoError(t, err)
	due, err = s.Meetings.DueTickets(ctx, "2026-11-01", "2026-11-04")
	require.NoError(t, err)
	assert.Len(t, due, 1, "a new date is a new reminder")
}

func TestUsersRepo_SetTimezone(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	_, err := s.db.Exec(`INSERT INTO users (id, login, created_at, updated_at) VALUES ('u-tz', 'tz', 1, 1)`)
	require.NoError(t, err)

	require.NoError(t, s.Users.SetTimezone(t.Context(), "u-tz", "Asia/Tokyo"))
	got, err := s.Users.GetUserByID(t.Context(), "u-tz")
	require.NoError(t, err)
	assert.Equal(t, "Asia/Tokyo", got.Timezone)
	require.ErrorIs(t, s.Users.SetTimezone(t.Context(), "u-gone", "Asia/Tokyo"), apperrs.ErrNotFound)
}

// TestMeetingsRepo_CallNotes_OutliveAnOrganisersSaveAndRefuseAStaleSave saves call notes, then the meeting again as an
// organiser's edit read before them: the notes and links survive. A save based on notes saved since is refused, as is
// splitting an occurrence twice, and a gone meeting is not found.
func TestMeetingsRepo_CallNotes_OutliveAnOrganisersSaveAndRefuseAStaleSave(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	m := newTestMeeting("m-1", "2026-11-02T10:00:00Z")
	require.NoError(t, s.Meetings.Save(ctx, []*calendar.Meeting{m}))
	stale := *m

	at := meetingAt("2026-11-02T10:40:00Z")
	noted := *m
	noted.CallNotes, noted.CallNoteLinks, noted.CallNotesBy, noted.CallNotesAt = "Ship the Acme release", []calendar.NoteLink{{Type: "ticket", ID: "REF-7"}}, "u-bob", &at
	write := []calendar.NotesWrite{{Meeting: &noted, Checked: true}}
	require.NoError(t, saveNotesOn(ctx, s, nil, write, eventbus.OutboxEvent{ID: "evt-notes", Topic: calendar.TopicCallNotesSaved, Payload: calendar.CallNotesEvent{}}))
	assert.Equal(t, 1, count(t, s.db, `SELECT COUNT(*) FROM outbox WHERE id = 'evt-notes'`))

	stale.Title = "Sync"
	require.NoError(t, s.Meetings.Save(ctx, []*calendar.Meeting{&stale}))
	got, err := s.Meetings.Get(ctx, "m-1")
	require.NoError(t, err)
	assert.Equal(t, "Sync", got.Title)
	assert.Equal(t, "Ship the Acme release", got.CallNotes, "an edit of the meeting never overwrites its call notes")
	assert.Equal(t, []calendar.NoteLink{{Type: "ticket", ID: "REF-7"}}, got.CallNoteLinks)
	assert.Equal(t, "u-bob", got.CallNotesBy)
	assert.Equal(t, at, *got.CallNotesAt)

	over := noted
	over.CallNotes = "Bob owns the release"
	require.ErrorIs(t, saveNotesOn(ctx, s, nil, []calendar.NotesWrite{{Meeting: &over, Checked: true}}, eventbus.OutboxEvent{ID: "evt-stale", Topic: calendar.TopicCallNotesSaved, Payload: calendar.CallNotesEvent{}}),
		apperrs.ErrConflict, "the save read no notes, but some were saved")
	assert.Zero(t, count(t, s.db, `SELECT COUNT(*) FROM outbox WHERE id = 'evt-stale'`), "a refused save sends nothing")
	got, err = s.Meetings.Get(ctx, "m-1")
	require.NoError(t, err)
	assert.Equal(t, "Ship the Acme release", got.CallNotes)

	slot := meetingAt("2026-11-09T10:00:00Z")
	split := func(id string) *calendar.Meeting {
		return newTestMeeting(id, "2026-11-09T10:00:00Z", func(o *calendar.Meeting) { o.SeriesID, o.ReplacesAt = "m-1", &slot })
	}
	first := split("m-first")
	require.NoError(t, saveNotesOn(ctx, s, []*calendar.Meeting{first}, []calendar.NotesWrite{{Meeting: first, Checked: true}}))
	second := split("m-second")
	require.ErrorIs(t, saveNotesOn(ctx, s, []*calendar.Meeting{second}, []calendar.NotesWrite{{Meeting: second, Checked: true}}), apperrs.ErrConflict)
	_, err = s.Meetings.Get(ctx, "m-second")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "an occurrence splits off once")

	gone := *m
	gone.ID = "m-gone"
	require.ErrorIs(t, saveNotesOn(ctx, s, nil, []calendar.NotesWrite{{Meeting: &gone, Checked: true}}), apperrs.ErrNotFound)
}

// TestMeetingsRepo_Save_OneMeetingPerOccurrence: a second new stand-in is refused, while the ones stored still move.
func TestMeetingsRepo_Save_OneMeetingPerOccurrence(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	standIn := func(id, slot string) *calendar.Meeting {
		at := meetingAt(slot)
		return newTestMeeting(id, slot, func(m *calendar.Meeting) { m.SeriesID, m.ReplacesAt = "m-1", &at })
	}
	series := newTestMeeting("m-1", "2026-11-02T10:00:00Z", func(m *calendar.Meeting) { m.Repeats = calendar.RepeatWeekly })
	ninth, sixteenth := standIn("m-9", "2026-11-09T10:00:00Z"), standIn("m-16", "2026-11-16T10:00:00Z")
	require.NoError(t, s.Meetings.Save(ctx, []*calendar.Meeting{series, ninth, sixteenth}))

	series.Title = "Renamed"
	again := standIn("m-9-again", "2026-11-09T10:00:00Z")
	require.ErrorIs(t, s.Meetings.Save(ctx, []*calendar.Meeting{series, again}, eventbus.OutboxEvent{ID: "evt-again", Topic: calendar.TopicMeetingUpdated, Payload: calendar.MeetingEvent{}}), apperrs.ErrConflict)
	assert.Zero(t, count(t, s.db, `SELECT COUNT(*) FROM meetings WHERE id = 'm-9-again' OR title = 'Renamed'`), "a refused save stores nothing")
	assert.Zero(t, count(t, s.db, `SELECT COUNT(*) FROM outbox WHERE id = 'evt-again'`), "nor sends anything")

	ninth.ReplacesAt, sixteenth.ReplacesAt = sixteenth.ReplacesAt, new(meetingAt("2026-11-23T10:00:00Z"))
	require.NoError(t, s.Meetings.Save(ctx, []*calendar.Meeting{series, ninth, sixteenth}), "each passes over the other's old slot")
}

// TestMeetingsRepo_FindVisible_ReadsOnlyThePersonsOwnMeetings: in a workspace of 300 meetings, all holding the word,
// a person in 3 of them gets those 3 back, every word matched in SQL, and the query starts from their organiser and
// invitee rows instead of scanning the workspace's meetings and notes.
func TestMeetingsRepo_FindVisible_ReadsOnlyThePersonsOwnMeetings(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	var all []*calendar.Meeting
	for i := range 300 {
		all = append(all, newTestMeeting(fmt.Sprintf("m-%03d", i), "2026-11-02T10:00:00Z", func(m *calendar.Meeting) {
			m.OrganiserID, m.Invitees = "u-zed", []calendar.Invitee{}
		}))
	}
	all[7].OrganiserID = "u-alice"
	all[8].Invitees = []calendar.Invitee{{UserID: "u-alice", Reply: calendar.ReplyPending}}
	all[9].Invitees = []calendar.Invitee{{UserID: "u-alice", Reply: calendar.ReplyPending}}
	all[9].Title = "Acme pricing"
	require.NoError(t, s.Meetings.Save(ctx, all))
	notes := make([]calendar.NotesWrite, len(all))
	for i, m := range all {
		m.CallNotes = "Decided: ship the release on Friday"
		notes[i] = calendar.NotesWrite{Meeting: m}
	}
	require.NoError(t, saveNotesOn(ctx, s, nil, notes))

	found, err := s.Meetings.FindVisible(ctx, "workspace-default", "u-alice", []string{"friday"}, 200)
	require.NoError(t, err)
	assert.Len(t, found, 3)
	found, err = s.Meetings.FindVisible(ctx, "workspace-default", "u-alice", []string{"friday", "acme"}, 200)
	require.NoError(t, err)
	require.Len(t, found, 1, "every word is matched in SQL, a later one in the title")
	assert.Equal(t, "m-009", found[0].ID)
	page := []string{"friday", "acme"}
	for i := range 1000 {
		page = append(page, fmt.Sprintf("word%d", i))
	}
	found, err = s.Meetings.FindVisible(ctx, "workspace-default", "u-alice", page, 200)
	require.NoError(t, err, "a pasted page of text was more conditions than SQLite takes, and failed the whole search")
	assert.Empty(t, found)

	stmt, args := meetingFindQuery("workspace-default", "u-alice", []string{"friday"}, 200)
	rows, err := s.db.QueryContext(ctx, "EXPLAIN QUERY PLAN "+stmt, args...)
	require.NoError(t, err)
	var plan []string
	for rows.Next() {
		var id, parent, notused int
		var detail string
		require.NoError(t, rows.Scan(&id, &parent, &notused, &detail))
		plan = append(plan, detail)
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	joined := strings.Join(plan, "\n")
	assert.Contains(t, joined, "idx_meetings_organiser_start")
	assert.Contains(t, joined, "idx_meeting_invitees_user")
	assert.NotContains(t, joined, "SCAN m", "no pass over the workspace's meetings: %s", joined)
}

// TestMeetingsRepo_Feed: a secret finds its person by hash only while they can sign in and until it is replaced or
// deleted, and the feed's reads keep to the person's own meetings and open due tickets in the sets they are given.
func TestMeetingsRepo_Feed(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	_, err := s.db.Exec(`
INSERT OR IGNORE INTO users (id, login, created_at, updated_at) VALUES ('u-alice', 'alice', 1, 1), ('u-bob', 'bob', 1, 1);
INSERT INTO workspaces (id, name, slug, created_at, updated_at) VALUES ('workspace-other', 'Other', 'other', 1, 1);
INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES
    ('p-web', 'Web', 'WEB', 1, 'workspace-default', 1, 1), ('p-ops', 'Ops', 'OPS', 2, 'workspace-default', 1, 1);
INSERT INTO statuses (id, project_id, name, position, kind, created_at, updated_at) VALUES
    ('s-open', 'p-web', 'Open', 1, 'backlog', 1, 1), ('s-done', 'p-web', 'Done', 2, 'done', 1, 1);
INSERT INTO tickets (id, project_id, title, status, number, developer, due_on, created_at, updated_at) VALUES
    ('t-mine', 'p-web', 'Ship it', 's-open', 7, 'u-bob', '2026-11-03', 1, 1),
    ('t-done', 'p-web', 'Shipped', 's-done', 8, 'u-bob', '2026-11-03', 1, 1),
    ('t-theirs', 'p-web', 'Not mine', 's-open', 9, 'u-alice', '2026-11-03', 1, 1),
    ('t-unread', 'p-ops', 'Elsewhere', '', 10, 'u-bob', '2026-11-03', 1, 1),
    ('t-later', 'p-web', 'Later', 's-open', 11, 'u-bob', '2027-01-03', 1, 1);`)
	require.NoError(t, err)

	_, err = s.Meetings.FeedOwner(ctx, "h1")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	_, err = s.Meetings.FeedCreatedAt(ctx, "u-bob")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "nobody has a feed until they make one")
	require.NoError(t, s.Meetings.SaveFeed(ctx, "u-bob", "h1", meetingAt("2026-11-01T09:00:00Z"), eventbus.OutboxEvent{ID: "ev-feed-1", Topic: calendar.TopicFeedChanged}))
	owner, err := s.Meetings.FeedOwner(ctx, "h1")
	require.NoError(t, err)
	assert.Equal(t, "u-bob", owner)
	require.NoError(t, s.Meetings.SaveFeed(ctx, "u-bob", "h2", meetingAt("2026-11-02T09:00:00Z"), eventbus.OutboxEvent{ID: "ev-feed-2", Topic: calendar.TopicFeedChanged}))
	_, err = s.Meetings.FeedOwner(ctx, "h1")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a reset secret no longer finds anyone")
	at, err := s.Meetings.FeedCreatedAt(ctx, "u-bob")
	require.NoError(t, err)
	assert.Equal(t, meetingAt("2026-11-02T09:00:00Z"), at)
	_, err = s.db.Exec(`UPDATE users SET account_status = 'disabled' WHERE id = 'u-bob'`)
	require.NoError(t, err)
	_, err = s.Meetings.FeedOwner(ctx, "h2")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a disabled person's feed answers as missing")
	require.NoError(t, s.Meetings.DeleteFeed(ctx, "u-bob", eventbus.OutboxEvent{ID: "ev-feed-3", Topic: calendar.TopicFeedChanged}))
	_, err = s.Meetings.FeedCreatedAt(ctx, "u-bob")
	require.ErrorIs(t, err, apperrs.ErrNotFound)

	ts, err := s.Meetings.FeedTickets(ctx, "u-bob", []string{"p-web"}, "2026-11-01", "2026-12-31", 10)
	require.NoError(t, err)
	assert.Equal(t, []calendar.FeedTicket{{ID: "t-mine", WorkspaceSlug: "default", Key: "WEB-7", Title: "Ship it", DueOn: "2026-11-03"}}, ts,
		"theirs to develop, open, in a readable project and in the window")
	ts, err = s.Meetings.FeedTickets(ctx, "u-bob", nil, "2026-11-01", "2026-12-31", 10)
	require.NoError(t, err)
	assert.Empty(t, ts, "no readable project, no tickets")

	cancelled := meetingAt("2026-11-01T00:00:00Z")
	require.NoError(t, s.Meetings.Save(ctx, []*calendar.Meeting{
		newTestMeeting("m-invited", "2026-11-03T10:00:00Z"),
		newTestMeeting("m-organised", "2026-11-04T10:00:00Z", func(m *calendar.Meeting) { m.OrganiserID, m.Invitees = "u-bob", nil }),
		newTestMeeting("m-cancelled", "2026-11-05T10:00:00Z", func(m *calendar.Meeting) { m.CancelledAt = &cancelled }),
		newTestMeeting("m-declined", "2026-11-06T10:00:00Z"),
		newTestMeeting("m-elsewhere", "2026-11-07T10:00:00Z", func(m *calendar.Meeting) { m.WorkspaceID = "workspace-other" }),
	}))
	saveReply(t, s, "m-declined", calendar.ReplyDeclined, cancelled)
	window := calendar.RangeFilter{From: meetingAt("2026-11-01T00:00:00Z"), To: meetingAt("2026-12-01T00:00:00Z")}
	ms, err := s.Meetings.FeedMeetings(ctx, "u-bob", []string{"workspace-default"}, window, 10)
	require.NoError(t, err)
	var ids []string
	for _, m := range ms {
		ids = append(ids, m.ID)
	}
	assert.Equal(t, []string{"m-invited", "m-organised"}, ids, "not cancelled, not declined, in their workspaces")
	ms, err = s.Meetings.FeedMeetings(ctx, "u-bob", []string{"workspace-default"}, window, 1)
	require.NoError(t, err)
	assert.Len(t, ms, 1, "the limit holds in SQL")
}

// saveNotesOn stores meetings and call notes in one change of the first of them that is stored.
func saveNotesOn(ctx context.Context, s *Store, meetings []*calendar.Meeting, notes []calendar.NotesWrite, evts ...eventbus.OutboxEvent) error {
	id := notes[0].Meeting.ID
	if len(meetings) > 0 && meetings[0].SeriesID != "" {
		id = meetings[0].SeriesID
	}
	return s.Meetings.Change(ctx, id, func(*calendar.Meeting, []*calendar.Meeting) (calendar.Changed, error) {
		return calendar.Changed{Meetings: meetings, Notes: notes, Events: evts}, nil
	})
}
