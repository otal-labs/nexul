package main

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

// shippedSeen is what one reader's digest names: ticket titles and deploy ids.
func shippedSeen(t *testing.T, f permFixture, user string, w workspace.ShippedWindow) ([]string, []string, error) {
	t.Helper()
	got, err := f.svc.workspaceSvc.Shipped(as(user), pGeneral, w)
	if err != nil {
		return nil, nil, err
	}
	var titles, deploys []string
	for _, tk := range got.Tickets {
		titles = append(titles, tk.Title)
	}
	for _, d := range got.Deploys {
		deploys = append(deploys, d.ID)
	}
	assert.Equal(t, []int{len(titles), len(deploys)}, []int{got.TicketsTotal, got.DeploysTotal}, "the totals count what the rows hold")
	return titles, deploys, nil
}

// shipLastWeek finishes one ticket by a merged pull request and moves another to done, both at, beside the fixture's
// open ticket, and dates the fixture's healthy deploy at too. A third ticket is only started at and reaches done later,
// so it shipped after the window.
func shipLastWeek(t *testing.T, f permFixture, at time.Time) {
	t.Helper()
	ctx := as(uOwner)
	started, err := f.svc.ticketsSvc.Create(ctx, pGeneral, "Start the billing page", "", "", "")
	require.NoError(t, err)
	_, err = f.svc.ticketsSvc.UpdateStatus(ctx, started.ID, "in_progress")
	require.NoError(t, err)
	_, err = f.svc.ticketsSvc.UpdateStatus(ctx, started.ID, "done")
	require.NoError(t, err)
	_, err = f.db.Exec(`UPDATE ticket_changes SET created_at = CASE to_value WHEN 'In progress' THEN ? ELSE ? END
		WHERE ticket_id = ? AND field = 'status'`, at.Unix(), time.Now().Add(time.Hour).Unix(), started.ID)
	require.NoError(t, err)
	merged, err := f.svc.ticketsSvc.Create(ctx, pGeneral, "Export to CSV", "", "", "")
	require.NoError(t, err)
	require.NoError(t, f.store.Tickets.LinkPR(ctx, merged.ID, tickets.PRRef{Owner: "acme", Repo: "app", Number: 12}, tickets.PRStateMerged))
	moved, err := f.svc.ticketsSvc.Create(ctx, pGeneral, "Fix typo on the landing page", "", "", "")
	require.NoError(t, err)
	_, err = f.svc.ticketsSvc.UpdateStatus(ctx, moved.ID, "done")
	require.NoError(t, err)
	_, err = f.db.Exec(`UPDATE tickets SET finished_at = ? WHERE id = ?`, at.Unix(), merged.ID)
	require.NoError(t, err)
	_, err = f.db.Exec(`UPDATE ticket_changes SET created_at = ? WHERE ticket_id = ? AND field = 'status'`, at.Unix(), moved.ID)
	require.NoError(t, err)
	_, err = f.db.Exec(`UPDATE deploys SET created_at = ?, updated_at = ? WHERE id = ?`, at.Unix(), at.Unix(), f.deploy)
	require.NoError(t, err)
}

// TestShipped_EachReaderSeesOnlyWhatTheyMayRead: tickets need tickets:read, deploys deploys:read, an open ticket or one
// outside the window never counts, and someone outside the workspace reads nothing at all.
func TestShipped_EachReaderSeesOnlyWhatTheyMayRead(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	at := time.Now().Add(-2 * 24 * time.Hour)
	shipLastWeek(t, f, at)
	week := workspace.ShippedWindow{Since: at.Add(-24 * time.Hour), Until: time.Now()}

	_, _, err := shippedSeen(t, f, uOutsider, week)
	require.ErrorIs(t, err, apperrs.ErrNotFound, "someone outside the workspace reads no digest")

	titles, deploys, err := shippedSeen(t, f, uReader, week)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"Export to CSV", "Fix typo on the landing page"}, titles, "a merged ticket and a done one ship; the open one and one only started in the window do not")
	assert.Equal(t, []string{f.deploy}, deploys)

	titles, deploys, err = shippedSeen(t, f, uWriter, week)
	require.NoError(t, err)
	assert.Len(t, titles, 2)
	assert.Empty(t, deploys, "without deploys:read the deploys stay out")

	titles, deploys, err = shippedSeen(t, f, uPlain, week)
	require.NoError(t, err)
	assert.Empty(t, append(titles, deploys...), "a member holding neither read sees an empty digest")

	titles, deploys, err = shippedSeen(t, f, uReader, workspace.ShippedWindow{Since: at.Add(-48 * time.Hour), Until: at.Add(-24 * time.Hour)})
	require.NoError(t, err)
	assert.Empty(t, append(titles, deploys...), "nothing from outside the window")
}

// Finding what shipped walks every done ticket of the project, so a digest does it once: the total comes with the rows,
// also when there are more than it shows.
func TestShipped_FindsTheTicketsOnce(t *testing.T) {
	parallel(t)
	f, st := newCountedFixture(t)
	at := time.Now().Add(-2 * 24 * time.Hour)
	shipLastWeek(t, f, at)
	week := workspace.ShippedWindow{Since: at.Add(-24 * time.Hour), Until: time.Now()}

	st.Reset()
	got, err := f.svc.workspaceSvc.Shipped(as(uReader), pGeneral, week)
	require.NoError(t, err)
	assert.Equal(t, 2, got.TicketsTotal)
	walks := slices.DeleteFunc(st.Texts(), func(q string) bool { return !strings.Contains(q, "WITH shipped AS") })
	assert.Len(t, walks, 1)

	rows, total, err := f.store.Shipped.ShippedTickets(t.Context(), []string{pGeneral}, week, 1)
	require.NoError(t, err)
	assert.Len(t, rows, 1)
	assert.Equal(t, 2, total)
}

func shippedNotices(t *testing.T, f permFixture, user string) []string {
	t.Helper()
	rows, err := f.db.Query(`SELECT subject_title FROM notifications WHERE user_id = ? AND kind = 'shipped.digest'`, user)
	require.NoError(t, err)
	defer func() { _ = rows.Close() }() //nolint:errcheck // a close error says nothing about what the test checks
	var titles []string
	for rows.Next() {
		var title string
		require.NoError(t, rows.Scan(&title))
		titles = append(titles, title)
	}
	require.NoError(t, rows.Err())
	return titles
}

// TestShippedDigest_FilesEachWeekOnceAcrossARestart: a reader who turned it on gets last week once, counted as them,
// even with the week before's notice still unread; passes run again, a restarted server and a pass that died before
// marking the week, after the notice was read, file nothing more; a reader with nothing to read gets nothing; a
// timezone moved west files no second notice; and turning it off stops it.
func TestShippedDigest_FilesEachWeekOnceAcrossARestart(t *testing.T) {
	parallel(t)
	// The bubble's clock stands still, so no week turns between its days and the digest's.
	synctest.Test(t, func(t *testing.T) {
		f := newPermFixture(t)
		today := time.Now().UTC().Truncate(24 * time.Hour)
		lastWeek := today.AddDate(0, 0, -(int(today.Weekday())+6)%7-3)
		shipLastWeek(t, f, lastWeek)
		notices := f.svc.notifSvc
		for _, user := range []string{uReader, uWriter, uPlain} {
			require.NoError(t, notices.SetShippedDigest(t.Context(), user, true))
		}
		// The reader still has the week before's notice unread.
		weekBefore := today.AddDate(0, 0, -(int(today.Weekday())+6)%7-7)
		_, err := f.db.Exec(`INSERT INTO notifications (id, user_id, workspace_id, kind, subject_type, subject_id, subject_title, read, created_at)
			VALUES (?, ?, ?, 'shipped.digest', 'shipped', ?, 'Shipped in General last week: 9 tickets', 0, ?)`,
			"shipped:"+strconv.FormatInt(weekBefore.Unix(), 10)+":"+pGeneral+":"+uReader, uReader, wsDefault, pGeneral, weekBefore.Unix())
		require.NoError(t, err)
		_, err = f.db.Exec(`UPDATE shipped_digests SET sent_through = ? WHERE user_id = ?`, weekBefore.Unix(), uReader)
		require.NoError(t, err)
		assert.Empty(t, shippedNotices(t, f, uOwner), "nobody gets it before turning it on")

		_, err = notices.FileShippedDigests(t.Context())
		require.NoError(t, err)
		_, err = notices.FileShippedDigests(t.Context())
		require.NoError(t, err)
		restarted, _ := wiredOver(t, f.db)
		_, err = restarted.notifSvc.FileShippedDigests(t.Context())
		require.NoError(t, err)
		require.NoError(t, notices.MarkAllRead(t.Context(), uReader, ""))
		_, err = f.db.Exec(`UPDATE shipped_digests SET sent_through = 0`)
		require.NoError(t, err)
		_, err = restarted.notifSvc.FileShippedDigests(t.Context())
		require.NoError(t, err)

		assert.Equal(t, []string{"Shipped in General last week: 2 tickets, 1 deploy"}, shippedNotices(t, f, uReader),
			"a new week takes over the week before's unread notice, never skipped behind it")
		assert.Equal(t, []string{"Shipped in General last week: 2 tickets"}, shippedNotices(t, f, uWriter), "counted as the reader")
		assert.Empty(t, shippedNotices(t, f, uPlain), "an empty week files nothing")

		require.NoError(t, notices.MarkAllRead(t.Context(), uWriter, ""))
		_, err = f.db.Exec(`UPDATE users SET timezone = 'America/New_York' WHERE id = ?`, uWriter)
		require.NoError(t, err)
		_, err = notices.FileShippedDigests(t.Context())
		require.NoError(t, err)
		assert.Len(t, shippedNotices(t, f, uWriter), 1, "moving west a few hours files no second notice for the same week")

		require.NoError(t, notices.SetShippedDigest(t.Context(), uReader, false))
		on, err := notices.ShippedDigestOn(t.Context(), uReader)
		require.NoError(t, err)
		assert.False(t, on)
	})
}

// A digest counts, says and opens the same days: past a week after a move west, the latest week alone after the server
// was off, and the new days when it takes over an unread notice filed before notices kept their start.
func TestShippedDigest_CountsSaysAndOpensTheSameDays(t *testing.T) {
	parallel(t)
	monday := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	tokyo, losAngeles := monday.AddDate(0, 0, -7).Add(-9*time.Hour), monday.Add(8*time.Hour)
	for name, tt := range map[string]struct {
		timezone           string
		sentThrough, since time.Time
		until              time.Time
		oldUnread          bool
		title              string
	}{
		"moved west":                       {"America/Los_Angeles", tokyo, tokyo, losAngeles, false, "Shipped in General since your last digest: 2 tickets, 1 deploy"},
		"the server was off":               {"UTC", monday.AddDate(0, 0, -21), monday.AddDate(0, 0, -7), monday, false, "Shipped in General last week: 2 tickets, 1 deploy"},
		"over an unread one with no start": {"America/Los_Angeles", tokyo, tokyo, losAngeles, true, "Shipped in General since your last digest: 2 tickets, 1 deploy"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				time.Sleep(time.Until(monday.Add(12 * time.Hour)))
				f := newPermFixture(t)
				shipLastWeek(t, f, tt.since.Add(time.Hour))
				notices := f.svc.notifSvc
				require.NoError(t, notices.SetShippedDigest(t.Context(), uReader, true))
				_, err := f.db.Exec(`UPDATE users SET timezone = ? WHERE id = ?`, tt.timezone, uReader)
				require.NoError(t, err)
				_, err = f.db.Exec(`UPDATE shipped_digests SET sent_through = ? WHERE user_id = ?`, tt.sentThrough.Unix(), uReader)
				require.NoError(t, err)
				if tt.oldUnread {
					_, err = f.db.Exec(`INSERT INTO notifications (id, user_id, workspace_id, kind, subject_type, subject_id, subject_title, read, created_at)
						VALUES ('shipped:old', ?, ?, 'shipped.digest', 'shipped', ?, 'Shipped in General last week: 9 tickets', 0, ?)`, uReader, wsDefault, pGeneral, tt.sentThrough.Unix())
					require.NoError(t, err)
				}

				_, err = notices.FileShippedDigests(t.Context())
				require.NoError(t, err)

				got, _, err := notices.Page(t.Context(), uReader, workspace.InboxFilter{}, paging.Window{Limit: 10})
				require.NoError(t, err)
				require.Len(t, got, 1)
				assert.Equal(t, tt.title, got[0].SubjectTitle)
				require.NotNil(t, got[0].CoversSince)
				assert.Equal(t, []time.Time{tt.since, tt.until}, []time.Time{*got[0].CoversSince, got[0].CreatedAt})
				titles, deploys, err := shippedSeen(t, f, uReader, workspace.ShippedWindow{Since: *got[0].CoversSince, Until: got[0].CreatedAt})
				require.NoError(t, err)
				assert.Len(t, titles, 2)
				assert.Len(t, deploys, 1)
			})
		})
	}
}
