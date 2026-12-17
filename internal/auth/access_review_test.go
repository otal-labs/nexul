package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// pageStore answers every page with two people of five, or two credentials of five, and keeps the cutoff it was asked for.
type pageStore struct{ cutoff time.Time }

func (p *pageStore) AccessReviewCredentials(_ context.Context, _, cutoff time.Time, _ paging.Window) ([]AccessReviewCredential, int, error) {
	p.cutoff = cutoff
	return []AccessReviewCredential{{ID: "a"}, {ID: "b"}}, 5, nil
}

// adminOnly holds every action everywhere without being the instance Owner, as an Administrator does.
type adminOnly struct{ fakePermissions }

func (adminOnly) HoldsArea(context.Context, string, string, permissions.Action) (bool, error) {
	return true, nil
}

func (adminOnly) IsInstanceOwner(context.Context, string) (bool, error) { return false, nil }

func TestHandler_AccessReviewCredentials_IsTheOwnersReadOverAWindowOfDays(t *testing.T) {
	t.Parallel()
	s, users, _, _ := newTestHarness(&fakeGitHub{user: ghUser("1", "owner")})
	seedOwner(t, users, "owner", "1", "owner")
	_, _, err := users.UpsertUser(context.Background(), &Identity{UserID: "member", Provider: ProviderGitHub, ProviderUserID: "2", Login: "member"})
	require.NoError(t, err)
	h := protectedHandler(s, users)
	get := func(userID, path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, protectedRequest(t, s, users, http.MethodGet, path, userID, ""))
		return rec
	}
	const path = "/api/auth/access-review/credentials"

	assert.Equal(t, http.StatusForbidden, get("member", path).Code, "a member sees no credential")
	assert.Equal(t, http.StatusInternalServerError, get("owner", path).Code, "no store wired refuses rather than shows an empty review")

	store := &pageStore{}
	s.cfg.AccessReview = store
	for _, days := range []string{"-1", "366"} {
		assert.Equal(t, http.StatusBadRequest, get("owner", path+"?stale_days="+days).Code, "%s days", days)
	}
	rec := get("owner", path+"?offset=1&limit=2&stale_days=60")
	require.Equal(t, http.StatusOK, rec.Code)
	var page accessReviewCredentialsPage
	require.NoError(t, decodeJSON(rec, &page))
	assert.Equal(t, accessReviewCredentialsPage{Items: page.Items, Total: 5, StaleDays: 60, HasMore: true, NextOffset: 3}, page)
	assert.Equal(t, s.cfg.Now().AddDate(0, 0, -60), store.cutoff)

	s.cfg.Permissions = adminOnly{}
	_, _, err = s.AccessReviewCredentials(context.Background(), "member", 0, paging.Window{})
	require.ErrorIs(t, err, apperrs.ErrForbidden, "an Administrator reads accounts, not every workspace's docs and channels")
}

func (p *pageStore) AccessReview(_ context.Context, _, cutoff, _ time.Time, _ paging.Window) ([]AccessReviewPerson, int, error) {
	p.cutoff = cutoff
	return []AccessReviewPerson{{ID: "a"}, {ID: "b"}}, 5, nil
}

func TestHandler_AccessReview_IsAnAccountsReadersReadOverAWindowOfDays(t *testing.T) {
	t.Parallel()
	s, users, _, _ := newTestHarness(&fakeGitHub{user: ghUser("1", "owner")})
	seedOwner(t, users, "owner", "1", "owner")
	_, _, err := users.UpsertUser(context.Background(), &Identity{UserID: "member", Provider: ProviderGitHub, ProviderUserID: "2", Login: "member"})
	require.NoError(t, err)
	h := protectedHandler(s, users)
	get := func(userID, path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, protectedRequest(t, s, users, http.MethodGet, path, userID, ""))
		return rec
	}

	assert.Equal(t, http.StatusForbidden, get("member", "/api/auth/access-review").Code, "a person without accounts:read sees nobody's grants")
	assert.Equal(t, http.StatusInternalServerError, get("owner", "/api/auth/access-review").Code, "no store wired refuses rather than shows an empty review")

	store := &pageStore{}
	s.cfg.AccessReview = store
	for _, days := range []string{"-1", "366"} {
		assert.Equal(t, http.StatusBadRequest, get("owner", "/api/auth/access-review?stale_days="+days).Code, "%s days", days)
	}

	rec := get("owner", "/api/auth/access-review?offset=1&limit=2")
	require.Equal(t, http.StatusOK, rec.Code)
	var page accessReviewPage
	require.NoError(t, decodeJSON(rec, &page))
	assert.Equal(t, accessReviewPage{Items: page.Items, Total: 5, StaleDays: 30, HasMore: true, NextOffset: 3}, page)
	assert.Equal(t, s.cfg.Now().AddDate(0, 0, -30), store.cutoff, "unset, unused for 30 days counts as stale")
}
