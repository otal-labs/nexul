package connectors

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// slowRefresh is a provider that takes its time over a refresh: during runs meanwhile, or gets long enough to if it waits.
type slowRefresh struct {
	*fakeOAuthClient
	refreshes int
	during    func()
}

func (f *slowRefresh) Refresh(ctx context.Context, token string) (*TokenSet, error) {
	f.refreshes++
	during := f.during
	if during == nil {
		return f.fakeOAuthClient.Refresh(ctx, token)
	}
	f.during = nil
	done := make(chan struct{})
	go func() { defer close(done); during() }()
	select {
	case <-done:
	case <-time.After(200 * time.Millisecond):
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return f.fakeOAuthClient.Refresh(ctx, token)
}

func expiredGitHub(t *testing.T) (*Service, *memStore, *slowRefresh) {
	t.Helper()
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	oauth := &slowRefresh{fakeOAuthClient: &fakeOAuthClient{configured: true, refreshTS: &TokenSet{AccessToken: "new", RefreshToken: "r-2", ExpiresIn: time.Hour}}}
	svc, store := testService(t, oauth, func() time.Time { return now })
	store.rows["github"] = Credentials{ConnectorID: "github", AccessToken: "old", RefreshToken: "r-1", ExpiresAt: now.Add(-time.Minute)}
	return svc, store, oauth
}

// The refresh saves the whole credential, so a connector disconnected meanwhile used to be connected again.
func TestAccessToken_DisconnectedWhileItRefreshes_StaysDisconnected(t *testing.T) {
	svc, store, oauth := expiredGitHub(t)
	gone := make(chan error, 1)
	oauth.during = func() { gone <- svc.Disconnect(context.WithoutCancel(t.Context()), "github") }
	_, err := svc.AccessToken(t.Context(), "github")
	require.NoError(t, err)
	require.NoError(t, <-gone)
	_, err = store.GetCredentials(t.Context(), "github")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

// The provider has ended the old refresh token by the time it answers, so the new one is kept though nobody waits for it.
func TestAccessToken_CallerGoneWhileItRefreshes_KeepsTheNewToken(t *testing.T) {
	svc, store, oauth := expiredGitHub(t)
	ctx, leave := context.WithCancel(t.Context())
	oauth.during = leave
	_, err := svc.AccessToken(ctx, "github")
	require.NoError(t, err)
	assert.Equal(t, "r-2", store.rows["github"].RefreshToken)
}

// A provider takes a refresh token once, so two requests at the hour's end must share one refresh.
func TestAccessToken_TwoAtOnce_RefreshOnce(t *testing.T) {
	svc, _, oauth := expiredGitHub(t)
	second := make(chan string, 1)
	oauth.during = func() {
		token, err := svc.AccessToken(t.Context(), "github")
		assert.NoError(t, err)
		second <- token
	}
	first, err := svc.AccessToken(t.Context(), "github")
	require.NoError(t, err)
	assert.Equal(t, []string{"new", "new"}, []string{first, <-second})
	assert.Equal(t, 1, oauth.refreshes)
}
