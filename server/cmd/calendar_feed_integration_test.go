package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/calendar"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
)

// TestCalendarFeed_ReadsAsItsOwnerAtEachFetch: only a person's own web session makes the address; the feed lists their
// meetings and the open tickets they develop that they may read, losing a read empties it at the next fetch, and a reset,
// switched-off or made-up address answers exactly as a missing one.
func TestCalendarFeed_ReadsAsItsOwnerAtEachFetch(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	svc := f.svc.calendarSvc
	mux := http.NewServeMux()
	mux.Handle("GET /api/calendar-feeds/{file}", calendar.NewFeedHandler(svc))
	fetch := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}
	pathOf := func(url string) string { return url[strings.Index(url, calendar.FeedPath):] }

	for name, ctx := range map[string]context.Context{
		"a token":            as(uWriter),
		"a sign-in grant":    withTestMemo(identity.WithActor(t.Context(), identity.Actor{ID: uWriter, Session: true, Grant: "acme-client"})),
		"someone viewing as": withTestMemo(identity.WithActor(t.Context(), identity.Actor{ID: uWriter, Session: true, Viewer: &identity.ViewerRef{ID: uOwner}})),
	} {
		_, err := svc.MakeFeed(ctx)
		require.ErrorIs(t, err, apperrs.ErrForbidden, name)
	}
	status, err := svc.Feed(signedIn(uWriter))
	require.NoError(t, err)
	assert.False(t, status.On, "nobody has a feed until they make one")

	soon := time.Now().UTC().Add(48 * time.Hour).Truncate(time.Hour)
	title, starts, ends, invitees := "Sprint review", soon, soon.Add(time.Hour), []string{uWriter}
	_, err = svc.Create(signedIn(uOwner), wsDefault, calendar.Details{Title: &title, StartsAt: &starts, EndsAt: &ends, InviteeIDs: &invitees})
	require.NoError(t, err)
	done, err := f.svc.ticketsSvc.Create(as(uOwner), pGeneral, "Ship the old importer", "", "", "")
	require.NoError(t, err)
	_, err = f.svc.ticketsSvc.UpdateStatus(as(uOwner), done.ID, "done")
	require.NoError(t, err)
	_, err = f.db.Exec(`UPDATE tickets SET developer = ?, due_on = ? WHERE id IN (?, ?)`, uWriter, soon.Format(time.DateOnly), f.ticket.ID, done.ID)
	require.NoError(t, err)

	made, err := svc.MakeFeed(signedIn(uWriter))
	require.NoError(t, err)
	require.Contains(t, made.URL, calendar.FeedPath)
	feed := fetch(pathOf(made.URL))
	require.Equal(t, http.StatusOK, feed.Code)
	assert.Equal(t, "text/calendar; charset=utf-8", feed.Header().Get("Content-Type"))
	assert.Contains(t, feed.Header().Get("Cache-Control"), "private")
	assert.Empty(t, feed.Header().Get("ETag"))
	body := feed.Body.String()
	assert.Contains(t, body, "SUMMARY:Sprint review\r\n")
	assert.Contains(t, body, "Login times out")
	assert.NotContains(t, body, "Ship the old importer", "a done ticket is off the feed")
	status, err = svc.Feed(signedIn(uWriter))
	require.NoError(t, err)
	assert.True(t, status.On)
	assert.Empty(t, status.URL, "the address is shown only when made")

	_, err = f.db.Exec(`UPDATE member_roles SET role_id = 'role-plain' WHERE user_id = ?`, uWriter)
	require.NoError(t, err)
	body = fetch(pathOf(made.URL)).Body.String()
	assert.NotContains(t, body, "Login times out", "without tickets:read the ticket leaves the feed at the next fetch")
	assert.Contains(t, body, "Sprint review", "still a member, so still their meeting")

	missing := fetch(calendar.FeedPath + "made-up.ics")
	require.Equal(t, http.StatusNotFound, missing.Code)
	reset, err := svc.MakeFeed(signedIn(uWriter))
	require.NoError(t, err)
	require.NotEqual(t, made.URL, reset.URL)
	old := fetch(pathOf(made.URL))
	assert.Equal(t, missing.Code, old.Code)
	assert.Equal(t, missing.Body.String(), old.Body.String(), "a reset address answers as a missing one")
	assert.Equal(t, missing.Header(), old.Header())
	assert.Equal(t, http.StatusOK, fetch(pathOf(reset.URL)).Code)

	require.NoError(t, svc.DeleteFeed(signedIn(uWriter)))
	off := fetch(pathOf(reset.URL))
	assert.Equal(t, missing.Body.String(), off.Body.String(), "a switched-off address answers as a missing one")
	assert.Equal(t, missing.Code, off.Code)
}
