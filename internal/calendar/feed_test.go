package calendar

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// fakeFeeds keeps feed rows by person and reads meetings from the harness's repo; tickets carry their project so a
// reach without it leaves them out, as the SQL does.
type fakeFeeds struct {
	repo    *fakeRepo
	hashes  map[string]string
	at      map[string]time.Time
	tickets map[string][]FeedTicket
	readErr error
}

func (f *fakeFeeds) FeedCreatedAt(_ context.Context, userID string) (time.Time, error) {
	at, ok := f.at[userID]
	if !ok {
		return time.Time{}, apperrs.ErrNotFound
	}
	return at, nil
}

func (f *fakeFeeds) SaveFeed(_ context.Context, userID, hash string, at time.Time) error {
	f.hashes[userID], f.at[userID] = hash, at
	return nil
}

func (f *fakeFeeds) DeleteFeed(_ context.Context, userID string) error {
	delete(f.hashes, userID)
	delete(f.at, userID)
	return nil
}

func (f *fakeFeeds) FeedOwner(_ context.Context, hash string) (string, error) {
	if f.readErr != nil {
		return "", f.readErr
	}
	for user, h := range f.hashes {
		if h == hash {
			return user, nil
		}
	}
	return "", apperrs.ErrNotFound
}

func (f *fakeFeeds) FeedMeetings(_ context.Context, userID string, workspaceIDs []string, _ RangeFilter, _ int) ([]*Meeting, error) {
	return f.repo.sorted(func(m *Meeting) bool { return slices.Contains(workspaceIDs, m.WorkspaceID) && m.Sees(userID) }), nil
}

func (f *fakeFeeds) FeedTickets(_ context.Context, _ string, projectIDs []string, _, _ string, _ int) ([]FeedTicket, error) {
	var out []FeedTicket
	for _, p := range projectIDs {
		out = append(out, f.tickets[p]...)
	}
	return out, nil
}

type fakeReach map[string][]string

func (r fakeReach) ProjectsAnywhere(_ context.Context, userID string, action permissions.Action) ([]string, []string, error) {
	if action != permissions.TicketsRead {
		return nil, nil, errors.New("the feed reads tickets as tickets:read")
	}
	if _, ok := r[userID]; !ok {
		return []string{}, []string{}, nil
	}
	return []string{"ws-1"}, r[userID], nil
}

func feedHarness(t *testing.T) (*harness, *fakeFeeds, fakeReach, http.Handler) {
	t.Helper()
	h := newHarness()
	feeds := &fakeFeeds{repo: h.repo, hashes: map[string]string{}, at: map[string]time.Time{}, tickets: map[string][]FeedTicket{
		"p-web": {{ID: "t-1", WorkspaceSlug: "acme", Key: "WEB-1", Title: "Fix login, again", DueOn: "2026-11-05"}},
	}}
	reach := fakeReach{"bob": {"p-web"}}
	h.svc.feeds, h.svc.reach = feeds, reach
	mux := http.NewServeMux()
	mux.Handle("GET "+FeedPath+"{file}", NewFeedHandler(h.svc))
	return h, feeds, reach, mux
}

func session(t *testing.T, a identity.Actor) context.Context {
	a.Session = true
	return identity.WithActor(t.Context(), a)
}

func fetchFeed(h http.Handler, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

// TestMakeFeed_OnlyAPersonsOwnSessionMakesIt: a standing read credential is never handed to a token, a grant, a
// project-held token, an automation or someone viewing as the person; their session gets it once and only its hash is kept.
func TestMakeFeed_OnlyAPersonsOwnSessionMakesIt(t *testing.T) {
	h, feeds, _, _ := feedHarness(t)
	for name, ctx := range map[string]context.Context{
		"nobody":             t.Context(),
		"a token":            as(t, "bob"),
		"a sign-in grant":    session(t, identity.Actor{ID: "bob", Grant: "acme-client"}),
		"a project token":    session(t, identity.Actor{ID: "bob", Projects: []string{"p-web"}}),
		"an automation":      session(t, identity.Actor{ID: "bob", Automation: &identity.AutomationRef{ID: "auto-1"}}),
		"someone viewing as": session(t, identity.Actor{ID: "bob", Viewer: &identity.ViewerRef{ID: "alice"}}),
	} {
		_, err := h.svc.MakeFeed(identitytest.OwnDevice(ctx))
		require.ErrorIs(t, err, apperrs.ErrForbidden, name)
	}
	assert.Empty(t, feeds.hashes)
	_, err := h.svc.Feed(identitytest.OwnDevice(as(t, "")))
	require.ErrorIs(t, err, apperrs.ErrForbidden)

	made, err := h.svc.MakeFeed(identitytest.OwnDevice(session(t, identity.Actor{ID: "bob"})))
	require.NoError(t, err)
	secret := strings.TrimSuffix(strings.TrimPrefix(made.URL, "https://nexul.example.com"+FeedPath), ".ics")
	assert.Len(t, secret, 43, "32 random bytes")
	assert.Equal(t, hashFeedSecret(secret), feeds.hashes["bob"])
	assert.NotContains(t, feeds.hashes["bob"], secret, "only the hash is kept")

	bob := session(t, identity.Actor{ID: "bob"})
	status, err := h.svc.Feed(identitytest.OwnDevice(bob))
	require.NoError(t, err)
	assert.True(t, status.On)
	assert.Empty(t, status.URL, "the address is shown only when made")
	require.NoError(t, h.svc.DeleteFeed(identitytest.OwnDevice(bob)))
	status, err = h.svc.Feed(identitytest.OwnDevice(bob))
	require.NoError(t, err)
	assert.False(t, status.On)
}

// TestFeedHandler_AnswersAsItsOwnerAndTellsAMissingAddressNothing: the owner's meetings and readable due tickets as
// iCalendar, private and without an ETag; losing a project drops its tickets; a made-up, malformed, reset or deleted
// address gets one identical 404, a failing read a 503, and a flood a 429.
func TestFeedHandler_AnswersAsItsOwnerAndTellsAMissingAddressNothing(t *testing.T) {
	h, feeds, _, mux := feedHarness(t)
	_, err := h.svc.Create(as(t, "alice"), "ws-1", standup())
	require.NoError(t, err)
	made, err := h.svc.MakeFeed(identitytest.OwnDevice(session(t, identity.Actor{ID: "bob"})))
	require.NoError(t, err)
	path := strings.TrimPrefix(made.URL, "https://nexul.example.com")

	feed := fetchFeed(mux, path)
	require.Equal(t, http.StatusOK, feed.Code)
	assert.Equal(t, "text/calendar; charset=utf-8", feed.Header().Get("Content-Type"))
	assert.Contains(t, feed.Header().Get("Cache-Control"), "private")
	assert.Empty(t, feed.Header().Get("ETag"))
	assert.Contains(t, feed.Body.String(), "SUMMARY:Standup\r\n")
	assert.Contains(t, feed.Body.String(), `SUMMARY:Due: WEB-1 Fix login\, again`)
	assert.Contains(t, feed.Body.String(), "URL:https://nexul.example.com/acme/tickets/t-1\r\n", "the web opens a ticket under its workspace")

	missing := fetchFeed(mux, FeedPath+"made-up.ics")
	require.Equal(t, http.StatusNotFound, missing.Code)
	_, err = h.svc.MakeFeed(identitytest.OwnDevice(session(t, identity.Actor{ID: "bob"})))
	require.NoError(t, err)
	for name, p := range map[string]string{
		"reset":     path,
		"no .ics":   strings.TrimSuffix(path, ".ics"),
		"too long":  FeedPath + strings.Repeat("a", maxFeedSecret+1) + ".ics",
		"empty":     FeedPath + ".ics",
		"made up 2": FeedPath + "another.ics",
	} {
		got := fetchFeed(mux, p)
		assert.Equal(t, missing.Code, got.Code, name)
		assert.Equal(t, missing.Body.String(), got.Body.String(), name)
		assert.Equal(t, missing.Header(), got.Header(), name)
	}

	feeds.readErr = errors.New("disk gone")
	assert.Equal(t, http.StatusServiceUnavailable, fetchFeed(mux, FeedPath+"any.ics").Code)
	codes := map[int]int{}
	for range feedAddressBurst + 1 {
		codes[fetchFeed(mux, FeedPath+"any.ics").Code]++
	}
	assert.Positive(t, codes[http.StatusTooManyRequests], "one address runs out of its burst")
}

// TestFeedRoutes_MakeReadAndSwitchOff: the browser's routes make the address once (never cached), report the feed's
// state without it, and switch it off, refusing a token throughout.
func TestFeedRoutes_MakeReadAndSwitchOff(t *testing.T) {
	h, _, _, _ := feedHarness(t)
	routes := NewHandler(h.svc).FeedRoutes()
	call := func(ctx context.Context, method string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, httptest.NewRequest(method, "/api/calendar-feed", nil).WithContext(ctx))
		return rec
	}

	assert.Equal(t, http.StatusForbidden, call(as(t, "bob"), http.MethodPut).Code, "a token")
	made := call(session(t, identity.Actor{ID: "bob"}), http.MethodPut)
	require.Equal(t, http.StatusOK, made.Code)
	assert.Contains(t, made.Body.String(), `"url":"https://nexul.example.com`+FeedPath)
	assert.Equal(t, "no-store", made.Header().Get("Cache-Control"))
	bob := session(t, identity.Actor{ID: "bob"})
	status := call(bob, http.MethodGet)
	assert.Contains(t, status.Body.String(), `"on":true`)
	assert.NotContains(t, status.Body.String(), "url")
	assert.Equal(t, http.StatusForbidden, call(as(t, "bob"), http.MethodDelete).Code, "a token")
	assert.Equal(t, http.StatusNoContent, call(bob, http.MethodDelete).Code)
	assert.JSONEq(t, `{"on":false}`, call(bob, http.MethodGet).Body.String())
}
