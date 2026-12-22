package main

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/auth"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/workspace"
)

func dueReviews(t *testing.T, f permFixture) []eventbus.Event {
	t.Helper()
	rows, err := f.db.Query(`SELECT id, payload FROM outbox WHERE topic = ? ORDER BY rowid`, auth.TopicAccessReviewDue)
	require.NoError(t, err)
	defer func() { _ = rows.Close() }() //nolint:errcheck // a close error says nothing about what the test checks
	var due []eventbus.Event
	for rows.Next() {
		ev := eventbus.Event{Topic: auth.TopicAccessReviewDue}
		require.NoError(t, rows.Scan(&ev.ID, &ev.Payload))
		due = append(due, ev)
	}
	require.NoError(t, rows.Err())
	return due
}

func inboxOf(t *testing.T, f permFixture, user string) int {
	t.Helper()
	var n int
	require.NoError(t, f.db.QueryRow(`SELECT COUNT(*) FROM notifications WHERE user_id = ? AND kind = ?`, user, workspace.KindAccessReviewDue).Scan(&n))
	return n
}

// TestAccessReviewReminder_TellsOwnersOnceAMonth: off it announces nothing; on, the month it was turned on in is left
// out, and the next is announced once whatever passes run again or restart; months the server missed are one.
func TestAccessReviewReminder_TellsOwnersOnceAMonth(t *testing.T) {
	parallel(t)
	synctest.Test(t, func(t *testing.T) {
		f := newPermFixture(t)
		owner := identitytest.OwnDevice(signedIn(uOwner))
		pass := func(s *coreServices) time.Duration {
			t.Helper()
			wait, err := s.authSvc.RemindAccessReview(t.Context())
			require.NoError(t, err)
			return wait
		}
		time.Sleep(pass(f.svc) + 40*24*time.Hour)
		pass(f.svc)
		assert.Empty(t, dueReviews(t, f), "off until an Owner turns it on")

		require.ErrorIs(t, f.svc.authSvc.SetAccessReviewReminder(identitytest.OwnDevice(signedIn(uSteward)), true), apperrs.ErrForbidden)
		require.NoError(t, f.svc.authSvc.SetAccessReviewReminder(owner, true))
		wait := pass(f.svc)
		assert.Empty(t, dueReviews(t, f), "the first is next month's")

		time.Sleep(wait)
		assert.Equal(t, 1, time.Now().UTC().Day(), "the wait ends as the month starts")
		pass(f.svc)
		pass(f.svc)
		restarted, _ := wiredOver(t, f.db)
		pass(restarted)
		require.NoError(t, f.svc.authSvc.SetAccessReviewReminder(owner, true))
		pass(f.svc)
		due := dueReviews(t, f)
		require.Len(t, due, 1)

		require.NoError(t, workspace.HandleAccessReviewDue(t.Context(), f.svc.notifSvc, due[0]))
		require.NoError(t, workspace.HandleAccessReviewDue(t.Context(), f.svc.notifSvc, due[0]))
		assert.Equal(t, 1, inboxOf(t, f, uOwner), "a redelivery files nothing more")
		assert.Zero(t, inboxOf(t, f, uSteward), "Owners only")

		time.Sleep(100 * 24 * time.Hour)
		pass(restarted)
		assert.Len(t, dueReviews(t, f), 2, "months missed are one reminder")

		require.NoError(t, f.svc.authSvc.SetAccessReviewReminder(owner, false))
		time.Sleep(40 * 24 * time.Hour)
		pass(f.svc)
		assert.Len(t, dueReviews(t, f), 2)
	})
}

func TestAccessReviewSignOff_IsKeptForTheInstanceOwnerAlone(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	s := f.svc.authSvc
	require.ErrorIs(t, s.SignOffAccessReview(identitytest.OwnDevice(signedIn(uSteward))), apperrs.ErrForbidden)
	_, _, err := s.AccessReviewSignOffs(as(uSteward), uSteward, paging.Window{})
	require.ErrorIs(t, err, apperrs.ErrForbidden)

	require.NoError(t, s.SignOffAccessReview(identitytest.OwnDevice(signedIn(uOwner))))
	require.NoError(t, s.SignOffAccessReview(identitytest.OwnDevice(signedIn(uOwner))))
	_, err = f.db.Exec(`UPDATE access_review_sign_offs SET signed_off_at = 1000, user_id = 'u-gone' WHERE id = (SELECT MIN(id) FROM access_review_sign_offs)`)
	require.NoError(t, err)

	got, total, err := s.AccessReviewSignOffs(as(uOwner), uOwner, paging.Window{Limit: 1})
	require.NoError(t, err)
	assert.Equal(t, 2, total)
	require.Len(t, got, 1)
	assert.Equal(t, uOwner, got[0].SignedOffBy.ID, "newest first")
	got, _, err = s.AccessReviewSignOffs(as(uOwner), uOwner, paging.Window{Offset: 1})
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, auth.AccessReviewMaker{ID: "u-gone"}, got[0].SignedOffBy, "a sign-off outlives its account")
	assert.Equal(t, int64(1000), got[0].SignedOffAt.Unix())
}
