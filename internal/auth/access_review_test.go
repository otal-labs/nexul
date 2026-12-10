package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/paging"
)

// pageStore answers every page with two people of five, and keeps the cutoff it was asked for.
type pageStore struct{ cutoff time.Time }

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
