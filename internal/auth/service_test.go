package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
)

func TestCreateSession_RoundTrip(t *testing.T) {
	s, users, _, _ := newTestHarness(&fakeGitHub{user: ghUser("1", "oscar")})
	seedOwner(t, users, "user-1", "1", "oscar")
	token, err := sign(s, "user-1")
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(token, sessionPrefix))

	userID, err := verify(s, token)
	require.NoError(t, err)
	assert.Equal(t, "user-1", userID)
}

func TestAuthenticateSession_RejectsTampered(t *testing.T) {
	s, users, _, _ := newTestHarness(&fakeGitHub{user: ghUser("1", "oscar")})
	seedOwner(t, users, "user-1", "1", "oscar")
	token, err := sign(s, "user-1")
	require.NoError(t, err)

	userID, err := verify(s, token+"x")
	require.ErrorIs(t, err, apperrs.ErrUnauthorized)
	assert.Empty(t, userID)
}

func TestAuthenticateSession_RejectsExpired(t *testing.T) {
	s, users, _, _ := newTestHarness(&fakeGitHub{user: ghUser("1", "oscar")})
	seedOwner(t, users, "user-1", "1", "oscar")
	now := time.Unix(1_700_000_000, 0)
	token, err := sign(s, "user-1")
	require.NoError(t, err)

	s.cfg.Now = func() time.Time { return now.Add(browserSessionTTL) }
	userID, err := verify(s, token)
	require.ErrorIs(t, err, apperrs.ErrUnauthorized)
	assert.Empty(t, userID)
}

func TestAuthenticateSession_MalformedToken(t *testing.T) {
	s, _, _, _ := newTestHarness(&fakeGitHub{user: ghUser("1", "oscar")})
	for _, tok := range []string{"", "no-prefix", sessionPrefix, sessionPrefix + "garbage!!", "a.b"} {
		userID, err := verify(s, tok)
		assert.ErrorIs(t, err, apperrs.ErrUnauthorized, "token %q", tok)
		assert.Empty(t, userID)
	}
}

func TestLogin_ExchangesCodeAndPersistsUser(t *testing.T) {
	s, users, _, _ := newTestHarness(&fakeGitHub{token: "at", user: ghUser("42", "oscar")})
	token, err := s.Login(context.Background(), "good-code")
	require.NoError(t, err)
	userID, err := verify(s, token)
	require.NoError(t, err)

	user, err := users.GetUserByProvider(context.Background(), ProviderGitHub, "42")
	require.NoError(t, err)
	assert.Equal(t, userID, user.ID)
	assert.Equal(t, "oscar", user.Login)
	assert.Equal(t, "Name oscar", user.Name)
	assert.Equal(t, "https://avatar/oscar", user.AvatarURL)
}

func TestLogin_RejectsBadCode(t *testing.T) {
	s, _, _, _ := newTestHarness(&fakeGitHub{token: "at", user: ghUser("42", "oscar")})
	_, err := s.Login(context.Background(), "bad-code")
	require.Error(t, err)
	assert.True(t, errors.Is(err, apperrs.ErrUnauthorized) || errors.Is(err, apperrs.ErrRetryable))
}

func TestLogin_SyncsProviderFieldsOnResignIn(t *testing.T) {
	s, users, _, _ := newTestHarness(&fakeGitHub{token: "at", user: ghUser("42", "renamed")})
	token, err := s.Login(context.Background(), "good-code")
	require.NoError(t, err)
	userID, err := verify(s, token)
	require.NoError(t, err)
	user, err := users.GetUserByID(context.Background(), userID)
	require.NoError(t, err)
	assert.Equal(t, "renamed", user.Login)

	s.cfg.GitHub = &fakeGitHub{token: "at", user: ghUser("42", "oscar")}
	token, err = s.Login(context.Background(), "good-code")
	require.NoError(t, err)
	userID, err = verify(s, token)
	require.NoError(t, err)
	user, err = users.GetUserByID(context.Background(), userID)
	require.NoError(t, err)
	assert.Equal(t, "oscar", user.Login)
}

func TestLogin_FreshInstanceFirstSignInUnrestricted(t *testing.T) {
	s, _, allowlist, _ := newTestHarness(&fakeGitHub{user: ghUser("1", "first-user")})
	token, err := s.Login(context.Background(), "good-code")
	require.NoError(t, err)
	assert.NotEmpty(t, token)
	assert.Empty(t, allowlist.set)

	st, err := s.Me(context.Background(), mustVerify(t, s, token))
	require.NoError(t, err)
	assert.True(t, st.NeedsOwnerWizard)
	assert.False(t, st.NeedsFirstLoginWizard)
}

func TestLogin_FirstUserRace_AllowsOneUser(t *testing.T) {
	ctx := t.Context()
	s, users, _, _ := newTestHarness(&fakeGitHub{user: ghUser("1", "first-user")})
	other := NewService(Config{Secret: []byte("test-secret"), Users: users, GitHub: &fakeGitHub{user: ghUser("2", "second-user")}, Settings: newFakeSettings(), Allowlist: newFakeAllowlist(), Now: time.Now, Sessions: newFakeSessionStore()})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	wg.Go(func() {
		_, err := s.Login(ctx, "good-code")
		results <- err
	})
	wg.Go(func() {
		_, err := other.Login(ctx, "good-code")
		results <- err
	})
	wg.Wait()
	var successes int
	for range 2 {
		if err := <-results; err == nil {
			successes++
		}
	}
	assert.Equal(t, 1, successes)
	accounts, err := users.ListUsers(ctx)
	require.NoError(t, err)
	assert.Len(t, accounts, 1)
}

func TestLogin_RejectsNonAllowlistedUser(t *testing.T) {
	s, users, _, _ := newTestHarness(&fakeGitHub{user: ghUser("1", "owner")})
	ownerToken, err := s.Login(context.Background(), "good-code")
	require.NoError(t, err)
	ownerID := mustVerify(t, s, ownerToken)
	require.NoError(t, s.CompleteOwnerWizard(context.Background(), ownerID, "https://deploy.example.com"))

	s.cfg.GitHub = &fakeGitHub{user: ghUser("2", "bob")}
	_, err = s.Login(context.Background(), "good-code")
	require.ErrorIs(t, err, apperrs.ErrUnauthorized)
	_, err = users.GetUserByProvider(context.Background(), ProviderGitHub, "2")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestLogin_AllowlistedUserPasses(t *testing.T) {
	s, users, _, _ := newTestHarness(&fakeGitHub{user: ghUser("1", "owner")})
	ownerToken, err := s.Login(context.Background(), "good-code")
	require.NoError(t, err)
	require.NoError(t, s.CompleteOwnerWizard(context.Background(), mustVerify(t, s, ownerToken), "https://deploy.example.com"))
	_, _, err = users.UpsertUser(context.Background(), &Identity{UserID: "bob-id", Provider: ProviderGitHub, ProviderUserID: "2", Login: "bob"})
	require.NoError(t, err)

	s.cfg.GitHub = &fakeGitHub{user: ghUser("2", "bob")}
	token, err := s.Login(context.Background(), "good-code")
	require.NoError(t, err)
	assert.NotEmpty(t, token)
	st, err := s.Me(context.Background(), mustVerify(t, s, token))
	require.NoError(t, err)
	assert.False(t, st.NeedsOwnerWizard)
	assert.True(t, st.NeedsFirstLoginWizard)
}

func TestLogin_OwnerBypassesAllowlist(t *testing.T) {
	s, _, allowlist, _ := newTestHarness(&fakeGitHub{user: ghUser("1", "owner")})
	token, err := s.Login(context.Background(), "good-code")
	require.NoError(t, err)
	ownerID := mustVerify(t, s, token)
	require.NoError(t, s.CompleteOwnerWizard(context.Background(), ownerID, "https://deploy.example.com"))

	token2, err := s.Login(context.Background(), "good-code")
	require.NoError(t, err)
	require.NotEmpty(t, token2)
	assert.Empty(t, allowlist.set)
}

func TestIsLoginAllowlisted(t *testing.T) {
	s, users, _, _ := newTestHarness(&fakeGitHub{user: ghUser("1", "owner")})
	ownerToken, err := s.Login(context.Background(), "good-code")
	require.NoError(t, err)
	require.NoError(t, s.CompleteOwnerWizard(context.Background(), mustVerify(t, s, ownerToken), "https://deploy.example.com"))
	signedIn(t, users, "bob")
	require.NoError(t, s.AddMember(context.Background(), mustVerify(t, s, ownerToken), "Bob"))

	allowed, err := s.IsLoginAllowlisted(context.Background(), "bob")
	require.NoError(t, err)
	assert.True(t, allowed, "allowlist check should be case-insensitive, matching AddMember's own normalization")

	allowed, err = s.IsLoginAllowlisted(context.Background(), "nobody")
	require.NoError(t, err)
	assert.False(t, allowed)
}

func TestUserIDForLogin(t *testing.T) {
	s, _, _, _ := newTestHarness(&fakeGitHub{user: ghUser("1", "owner")})
	ownerToken, err := s.Login(context.Background(), "good-code")
	require.NoError(t, err)
	ownerID := mustVerify(t, s, ownerToken)
	require.NoError(t, s.CompleteOwnerWizard(context.Background(), ownerID, "https://deploy.example.com"))

	id, found, err := s.UserIDForLogin(context.Background(), "owner")
	require.NoError(t, err)
	assert.True(t, found)
	assert.Equal(t, ownerID, id)

	_, found, err = s.UserIDForLogin(context.Background(), "never-signed-in")
	require.NoError(t, err)
	assert.False(t, found)
}

func TestLogin_DisabledUserCannotResignIn(t *testing.T) {
	s, users, _, _ := newTestHarness(&fakeGitHub{user: ghUser("1", "owner")})
	token, err := s.Login(context.Background(), "good-code")
	require.NoError(t, err)
	userID := mustVerify(t, s, token)
	require.NoError(t, users.SetAccountStatus(context.Background(), userID, AccountDisabled))
	_, err = s.Login(context.Background(), "good-code")
	require.ErrorIs(t, err, apperrs.ErrUnauthorized)
}

func TestInvitationOAuthCallback_DoesNotCreateUser(t *testing.T) {
	ctx := t.Context()
	s, users, _, settings := newTestHarness(&fakeGitHub{token: "at", user: ghUser("provider-1", "new-user")})
	settings.st.InstanceURL = "https://nexul.example"
	settings.st.GitHubOAuthClientID = "client"
	settings.st.GitHubOAuthClientSecret = "secret"
	gate := &fakeInvitationGate{token: "raw-invitation", invitation: &InvitationAcceptance{InvitationID: "inv-1"}}
	handoffs := &fakeOAuthHandoffStore{}
	s.SetInvitationGate(gate)
	s.cfg.OAuthHandoffs = handoffs
	start, err := s.StartInvitationOAuth(ctx, ProviderGitHub, "raw-invitation")
	require.NoError(t, err)
	acceptance, err := s.CompleteInvitationOAuth(ctx, ProviderGitHub, start.State, "good-code")
	require.NoError(t, err)
	assert.NotEmpty(t, acceptance)
	registered, err := users.ListUsers(ctx)
	require.NoError(t, err)
	assert.Empty(t, registered)
}

func TestConfigured(t *testing.T) {
	s, _, _, settings := newTestHarness(&fakeGitHub{user: ghUser("1", "x")})
	settings.st.GitHubOAuthClientID = "client"
	settings.st.GitHubOAuthClientSecret = "secret"
	configured, err := s.ProviderConfigured(context.Background(), ProviderGitHub)
	require.NoError(t, err)
	assert.True(t, configured)

	notCfg := NewService(Config{Secret: []byte("x")})
	configured, err = notCfg.ProviderConfigured(context.Background(), ProviderGitHub)
	require.NoError(t, err)
	assert.False(t, configured)
}

func TestAuthorizeURL(t *testing.T) {
	s, _, _, settings := newTestHarness(&fakeGitHub{user: ghUser("1", "x")})
	settings.st.GitHubOAuthClientID = "client"
	settings.st.GitHubOAuthClientSecret = "secret"
	u, err := s.AuthorizeURLFor(context.Background(), ProviderGitHub, "st8")
	require.NoError(t, err)
	assert.Contains(t, u, "client_id=client")
	assert.Contains(t, u, "redirect_uri=")
	assert.Contains(t, u, "state=st8")
	assert.Contains(t, u, "scope=read%3Auser")
}

func TestAuthorizeURL_NotConfigured(t *testing.T) {
	s := NewService(Config{Secret: []byte("x")})
	_, err := s.AuthorizeURLFor(context.Background(), ProviderGitHub, "st8")
	assert.ErrorIs(t, err, apperrs.ErrInvalid)
}

// TestGithubClient_BuildsFromCurrentSettings proves the GitHub API client itself is built fresh per request from whatever Settings currently holds (T3), not from a client constructed once at Service startup: changing the stored credentials between two calls changes what the very next call builds.
func TestGithubClient_BuildsFromCurrentSettings(t *testing.T) {
	settings := newFakeSettings()
	s := NewService(Config{Secret: []byte("x"), Settings: settings})

	_, err := s.providerClient(context.Background(), ProviderGitHub)
	assert.ErrorIs(t, err, apperrs.ErrInvalid, "no credentials stored yet")

	_, err = settings.SetProviderOAuth(context.Background(), ProviderGitHub, "id-1", "secret-1")
	require.NoError(t, err)
	client1, err := s.providerClient(context.Background(), ProviderGitHub)
	require.NoError(t, err)
	hc1, ok := client1.(*HTTPGitHubClient)
	require.True(t, ok)
	assert.Equal(t, "id-1", hc1.clientID)
	assert.Equal(t, "secret-1", hc1.clientSecret)

	_, err = settings.SetProviderOAuth(context.Background(), ProviderGitHub, "id-2", "secret-2")
	require.NoError(t, err)
	client2, err := s.providerClient(context.Background(), ProviderGitHub)
	require.NoError(t, err)
	hc2, ok := client2.(*HTTPGitHubClient)
	require.True(t, ok)
	assert.Equal(t, "id-2", hc2.clientID, "second call must use the rotated credentials")
	assert.Equal(t, "secret-2", hc2.clientSecret)
	assert.NotSame(t, hc1, hc2, "client must be built fresh per request, not cached from startup")
}

// TestGithubClient_ExplicitOverrideBypassesSettings proves cfg.GitHub, when set (tests, local dev seams), always wins over Settings: this is the seam tests use to swap in a fake without touching the DB-backed credentials.
func TestGithubClient_ExplicitOverrideBypassesSettings(t *testing.T) {
	override := &fakeGitHub{user: ghUser("1", "oscar")}
	s := NewService(Config{Secret: []byte("x"), GitHub: override, Settings: newFakeSettings()})
	client, err := s.providerClient(context.Background(), ProviderGitHub)
	require.NoError(t, err)
	assert.Same(t, ProviderClient(override), client)
}

func TestRequireAuth_SignedTokenOfUnknownUser_IsRefused(t *testing.T) {
	s, _, _, _ := newTestHarness(&fakeGitHub{user: ghUser("1", "oscar")})
	ghost, err := sign(s, "ghost")
	require.NoError(t, err)
	inner := &captureHandler{}
	rec := doRequest(s.RequireAuth(inner), "GET", "/api/docs", "Bearer "+ghost, "")
	assert.Equal(t, 401, rec.Code)
	assert.Nil(t, inner.user)
}

func TestRequireAuth_NilUserStoreRejects(t *testing.T) {
	s := NewService(Config{Secret: []byte("x")})
	inner := &captureHandler{}
	rec := doRequest(s.RequireAuth(inner), "GET", "/api/docs", "Bearer x", "")
	assert.Equal(t, 401, rec.Code)
}

func TestRequireWS(t *testing.T) {
	s, users, _, _ := newTestHarness(&fakeGitHub{user: ghUser("1", "oscar")})
	_, _, err := users.UpsertUser(context.Background(), &Identity{UserID: "u1", Provider: ProviderGitHub, ProviderUserID: "1", Login: "oscar"})
	require.NoError(t, err)

	token, err := sign(s, "u1")
	require.NoError(t, err)

	t.Run("missing", func(t *testing.T) {
		inner := &captureHandler{}
		rec := doRequest(s.RequireWS(inner), "GET", "/ws/events", "", "")
		assert.Equal(t, 401, rec.Code)
		assert.Nil(t, inner.user)
	})

	t.Run("invalid", func(t *testing.T) {
		inner := &captureHandler{}
		rec := doRequest(s.RequireWS(inner), "GET", "/ws/events?token=garbage", "", "")
		assert.Equal(t, 401, rec.Code)
		assert.Nil(t, inner.user)
	})

	t.Run("valid query token", func(t *testing.T) {
		inner := &captureHandler{}
		rec := doRequest(s.RequireWS(inner), "GET", "/ws/events?token="+token, "", "")
		assert.Equal(t, 200, rec.Code)
		require.NotNil(t, inner.user)
		assert.Equal(t, "u1", inner.user.ID)
		assert.Equal(t, "oscar", inner.user.Login)
	})

	// A ticket stands in for the credential in the socket's address: it opens one socket, once, within its life.
	t.Run("ticket opens one socket, once", func(t *testing.T) {
		ticket, err := s.MintSocketTicket(token)
		require.NoError(t, err)
		assert.NotContains(t, ticket, token)
		inner := &captureHandler{}
		rec := doRequest(s.RequireWS(inner), "GET", "/ws/events?ticket="+ticket, "", "")
		assert.Equal(t, 200, rec.Code)
		require.NotNil(t, inner.user)
		assert.Equal(t, "u1", inner.user.ID)

		again := &captureHandler{}
		assert.Equal(t, 401, doRequest(s.RequireWS(again), "GET", "/ws/events?ticket="+ticket, "", "").Code, "a spent ticket opens nothing")
		assert.Nil(t, again.user)
	})

	t.Run("ticket past its life or unknown", func(t *testing.T) {
		ticket, err := s.MintSocketTicket(token)
		require.NoError(t, err)
		now := s.cfg.Now
		t.Cleanup(func() { s.cfg.Now = now })
		s.cfg.Now = func() time.Time { return now().Add(SocketTicketTTL) }
		assert.Equal(t, 401, doRequest(s.RequireWS(&captureHandler{}), "GET", "/ws/events?ticket="+ticket, "", "").Code)
		assert.Equal(t, 401, doRequest(s.RequireWS(&captureHandler{}), "GET", "/ws/events?ticket=wst_unknown", "", "").Code)
	})

	t.Run("ticket of a credential no longer valid", func(t *testing.T) {
		ghost, err := sign(s, "ghost")
		require.NoError(t, err)
		ticket, err := s.MintSocketTicket(ghost)
		require.NoError(t, err)
		assert.Equal(t, 401, doRequest(s.RequireWS(&captureHandler{}), "GET", "/ws/events?ticket="+ticket, "", "").Code)
	})

	t.Run("unknown user", func(t *testing.T) {
		ghost, err := sign(s, "ghost")
		require.NoError(t, err)
		inner := &captureHandler{}
		rec := doRequest(s.RequireWS(inner), "GET", "/ws/events?token="+ghost, "", "")
		assert.Equal(t, 401, rec.Code)
		assert.Nil(t, inner.user)
	})
}

// Tickets minted and never spent (a tab closed before its socket opened) hold the cap only for their life, or every
// socket on the instance is refused until a restart.
func TestMintSocketTicket_AFullCapRefusesUntilItsTicketsExpire(t *testing.T) {
	s := newTestService(&fakeGitHub{}, newFakeUserStore(), nil, nil)
	start := s.cfg.Now()
	for i := range socketTicketCap {
		s.tickets.m[strconv.Itoa(i)] = socketTicket{credential: "cred", expires: start.Add(SocketTicketTTL)}
	}
	_, err := s.MintSocketTicket("cred")
	require.ErrorIs(t, err, apperrs.ErrRateLimited, "the cap holds while every ticket is alive")

	s.cfg.Now = func() time.Time { return start.Add(SocketTicketTTL) }
	_, err = s.MintSocketTicket("cred")
	require.NoError(t, err, "expired tickets free the cap")
}

type captureHandler struct {
	user *User
}

func (c *captureHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	c.user = UserFromCtx(r.Context())
}

func doRequest(h http.Handler, method, path, auth, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func mustVerify(t *testing.T, s *Service, token string) string {
	t.Helper()
	userID, err := verify(s, token)
	require.NoError(t, err)
	return userID
}

// TestLoginWith_Google proves the second provider (ADR 0040) follows the same upsert → allowlist → sign path as GitHub, keyed by provider=google with the email as login so the owner allowlists clients by email.
func TestLoginWith_Google(t *testing.T) {
	s, users, _, _ := newTestHarness(&fakeGitHub{user: ghUser("1", "owner")})
	ownerToken, err := s.Login(context.Background(), "good-code")
	require.NoError(t, err)
	ownerID, err := verify(s, ownerToken)
	require.NoError(t, err)
	users.setOwner(ownerID)

	s.cfg.Google = &fakeGitHub{token: "at", user: &ProviderUser{ID: "sub-9", Login: "client@example.com", Name: "Client"}}

	_, _, err = users.UpsertUser(context.Background(), &Identity{UserID: "google-id", Provider: ProviderGoogle, ProviderUserID: "sub-9", Login: "client@example.com"})
	require.NoError(t, err)
	token, err := s.LoginWith(context.Background(), ProviderGoogle, "good-code")
	require.NoError(t, err)
	id, err := verify(s, token)
	require.NoError(t, err)
	u, err := users.GetUserByProvider(context.Background(), ProviderGoogle, "sub-9")
	require.NoError(t, err)
	assert.Equal(t, id, u.ID)
	assert.Equal(t, "client@example.com", u.Login)
}

func TestLoginWith_UnknownProvider(t *testing.T) {
	s, _, _, _ := newTestHarness(&fakeGitHub{user: ghUser("1", "owner")})
	_, err := s.LoginWith(context.Background(), Provider("gitlab"), "code")
	assert.ErrorIs(t, err, apperrs.ErrInvalid)
}

func TestAuthorizeURLFor_Google(t *testing.T) {
	s, _, _, settings := newTestHarness(&fakeGitHub{user: ghUser("1", "x")})
	_, err := settings.Set(context.Background(), "https://deploy.example.com/")
	require.NoError(t, err)

	_, err = s.AuthorizeURLFor(context.Background(), ProviderGoogle, "st8")
	assert.ErrorIs(t, err, apperrs.ErrInvalid, "google is optional and off until credentials are stored")

	_, err = settings.SetProviderOAuth(context.Background(), ProviderGoogle, "g-id", "g-secret")
	require.NoError(t, err)
	u, err := s.AuthorizeURLFor(context.Background(), ProviderGoogle, "st8")
	require.NoError(t, err)
	assert.Contains(t, u, googleAuthorizeURL)
	assert.Contains(t, u, "client_id=g-id")
	assert.Contains(t, u, "redirect_uri=https%3A%2F%2Fdeploy.example.com%2Fauth%2Fgoogle%2Fcallback")
	assert.Contains(t, u, "scope=openid+email+profile")

	client, err := s.providerClient(context.Background(), ProviderGoogle)
	require.NoError(t, err)
	gc, ok := client.(*HTTPGoogleClient)
	require.True(t, ok)
	assert.Equal(t, "https://deploy.example.com/auth/google/callback", gc.redirectURI)
}

func TestSetProviderOAuth(t *testing.T) {
	s, users, _, settings := newTestHarness(&fakeGitHub{user: ghUser("1", "owner")})
	_, _, err := users.UpsertUser(context.Background(), &Identity{UserID: "u1", Provider: ProviderGitHub, ProviderUserID: "1", Login: "owner"})
	require.NoError(t, err)
	_, _, err = users.UpsertUser(context.Background(), &Identity{UserID: "u2", Provider: ProviderGitHub, ProviderUserID: "2", Login: "bob"})
	require.NoError(t, err)
	users.setOwner("u1")

	_, err = s.SetProviderOAuth(identitytest.OwnDevice(identity.WithActor(context.Background(), identity.Actor{ID: "u2", Session: true})), "u2", ProviderGoogle, "id", "secret")
	assert.ErrorIs(t, err, apperrs.ErrForbidden)

	_, err = s.SetProviderOAuth(identitytest.OwnDevice(identity.WithActor(context.Background(), identity.Actor{ID: "u1", Session: true})), "u1", ProviderGoogle, "id", "")
	assert.ErrorIs(t, err, apperrs.ErrInvalid, "a first setup without a secret is half-configured")

	st, err := s.SetProviderOAuth(identitytest.OwnDevice(identity.WithActor(context.Background(), identity.Actor{ID: "u1", Session: true})), "u1", ProviderGoogle, " id ", " secret ")
	require.NoError(t, err)
	assert.True(t, st.ProviderConfigured(ProviderGoogle))
	assert.Equal(t, "id", st.GoogleOAuthClientID)
	ok, err := s.ProviderConfigured(context.Background(), ProviderGoogle)
	require.NoError(t, err)
	assert.True(t, ok)

	st, err = s.SetProviderOAuth(identitytest.OwnDevice(identity.WithActor(context.Background(), identity.Actor{ID: "u1", Session: true})), "u1", ProviderGoogle, "new-id", "")
	require.NoError(t, err)
	assert.Equal(t, "new-id", st.GoogleOAuthClientID)
	assert.Equal(t, "secret", st.GoogleOAuthClientSecret, "an edit without a secret keeps the stored one")

	_, err = s.SetProviderOAuth(identitytest.OwnDevice(identity.WithActor(context.Background(), identity.Actor{ID: "u1", Session: true})), "u1", ProviderGoogle, "", "")
	require.NoError(t, err)
	assert.False(t, settings.st.ProviderConfigured(ProviderGoogle), "both empty disables google sign-in")
}

func TestLoginWith_Discord(t *testing.T) {
	s, users, _, settings := newTestHarness(&fakeGitHub{user: ghUser("1", "owner")})
	ownerToken, err := s.Login(context.Background(), "good-code")
	require.NoError(t, err)
	ownerID, err := verify(s, ownerToken)
	require.NoError(t, err)
	users.setOwner(ownerID)
	_, err = settings.Set(context.Background(), "https://deploy.example.com")
	require.NoError(t, err)

	_, err = s.AuthorizeURLFor(context.Background(), ProviderDiscord, "st8")
	assert.ErrorIs(t, err, apperrs.ErrInvalid, "discord is off until credentials are stored")
	_, err = settings.SetProviderOAuth(context.Background(), ProviderDiscord, "d-id", "d-secret")
	require.NoError(t, err)
	u, err := s.AuthorizeURLFor(context.Background(), ProviderDiscord, "st8")
	require.NoError(t, err)
	assert.Contains(t, u, discordAuthorizeURL)
	assert.Contains(t, u, "redirect_uri=https%3A%2F%2Fdeploy.example.com%2Fauth%2Fdiscord%2Fcallback")
	assert.Contains(t, u, "scope=identify+email")
	client, err := s.providerClient(context.Background(), ProviderDiscord)
	require.NoError(t, err)
	_, ok := client.(*HTTPDiscordClient)
	assert.True(t, ok)

	s.cfg.Discord = &fakeGitHub{token: "at", user: &ProviderUser{ID: "snowflake", Login: "client@example.com"}}
	_, _, err = users.UpsertUser(context.Background(), &Identity{UserID: "discord-id", Provider: ProviderDiscord, ProviderUserID: "snowflake", Login: "client@example.com"})
	require.NoError(t, err)
	token, err := s.LoginWith(context.Background(), ProviderDiscord, "good-code")
	require.NoError(t, err)
	id, err := verify(s, token)
	require.NoError(t, err)
	got, err := users.GetUserByProvider(context.Background(), ProviderDiscord, "snowflake")
	require.NoError(t, err)
	assert.Equal(t, id, got.ID)
}

func TestSetProviderOAuth_GitHubTakesOnlyItsLostSecretAgain(t *testing.T) {
	s, users, _, settings := newTestHarness(&fakeGitHub{user: ghUser("1", "owner")})
	seedOwner(t, users, "u1", "1", "owner")
	verifier := &fakeGitHubAppVerifier{}
	s.cfg.GitHubApp = verifier
	enter := func(clientID, secret string) error {
		_, err := s.SetProviderOAuth(identitytest.OwnDevice(identity.WithActor(context.Background(), identity.Actor{ID: "u1", Session: true})), "u1", ProviderGitHub, clientID, secret)
		return err
	}
	settings.st.GitHubOAuthClientID, settings.st.GitHubOAuthClientSecret = "acme-app", "acme-secret"
	require.ErrorIs(t, enter("acme-app", "another-secret"), apperrs.ErrInvalid, "one that works is not replaced")

	settings.st.GitHubOAuthClientSecret = "" // as it reads after a restore without the old auth-secret file
	require.ErrorIs(t, enter("other-app", "acme-secret"), apperrs.ErrInvalid, "the App is never swapped")
	require.ErrorIs(t, enter("", ""), apperrs.ErrInvalid, "nor switched off")
	require.Empty(t, verifier.checks)
	verifier.err = fmt.Errorf("%w: GitHub rejected the client secret", apperrs.ErrInvalid)
	require.ErrorContains(t, enter("acme-app", "wrong"), "rejected the client secret")
	require.False(t, settings.st.Configured())

	verifier.err = nil
	require.NoError(t, enter("acme-app", "acme-secret"))
	assert.True(t, settings.st.Configured())
}

// A consumer that checks the event against its schema drops one whose setting the schema does not list.
func TestSettingsChangedEvent_ListsEverySettingThatIsPublished(t *testing.T) {
	field, _ := reflect.TypeFor[SettingsChangedEvent]().FieldByName("Setting")
	published := []string{"address"}
	for provider := range signInProviders {
		published = append(published, string(provider))
	}
	assert.ElementsMatch(t, published, strings.Split(field.Tag.Get("enum"), ","))
}

func TestSetProviderOAuth_RefusesAnUnknownProvider(t *testing.T) {
	s, users, _, _ := newTestHarness(&fakeGitHub{user: ghUser("1", "owner")})
	seedOwner(t, users, "u1", "1", "owner")
	_, err := s.SetProviderOAuth(identitytest.OwnDevice(identity.WithActor(context.Background(), identity.Actor{ID: "u1", Session: true})), "u1", Provider("gitlab"), "id", "secret")
	assert.ErrorIs(t, err, apperrs.ErrInvalid)
}

func TestLookupMembers_RequiresPermission(t *testing.T) {
	s, users, _, _ := newTestHarness(&fakeGitHub{user: ghUser("1", "bob")})
	_, _, err := users.UpsertUser(context.Background(), &Identity{UserID: "u1", Provider: ProviderGitHub, ProviderUserID: "1", Login: "bob"})
	require.NoError(t, err)
	_, err = s.LookupMembers(context.Background(), "u1", "octo")
	assert.ErrorIs(t, err, apperrs.ErrForbidden)
}

func TestLookupMembers_TransportError(t *testing.T) {
	s, users, _, _ := newTestHarness(&fakeGitHub{user: ghUser("1", "owner")})
	seedOwner(t, users, "u1", "1", "owner")
	s.searchURL = "http://127.0.0.1:1/search"
	_, err := s.LookupMembers(context.Background(), "u1", "octo")
	assert.ErrorIs(t, err, apperrs.ErrRetryable)
}

func TestLookupMembers_InvalidJSON(t *testing.T) {
	s, users, _, _ := newTestHarness(&fakeGitHub{user: ghUser("1", "owner")})
	seedOwner(t, users, "u1", "1", "owner")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`not json`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	}))
	defer srv.Close()
	s.searchURL = srv.URL
	_, err := s.LookupMembers(context.Background(), "u1", "octo")
	assert.ErrorIs(t, err, apperrs.ErrRetryable)
}

func TestLookupMembers_EmptyMatchesAreNeverNil(t *testing.T) {
	s, users, _, _ := newTestHarness(&fakeGitHub{user: ghUser("1", "owner")})
	seedOwner(t, users, "u1", "1", "owner")
	matches, err := s.LookupMembers(context.Background(), "u1", "")
	require.NoError(t, err)
	assert.NotNil(t, matches)
	assert.Empty(t, matches)
}

func TestUpdateProfileOverride_AnnouncesOnlyARealChange(t *testing.T) {
	s, users, _, _ := newTestHarness(&fakeGitHub{user: ghUser("1", "LeroyWest94")})
	_, _, err := users.UpsertUser(t.Context(), &Identity{UserID: "u1", Provider: ProviderGitHub, ProviderUserID: "1", Login: "LeroyWest94"})
	require.NoError(t, err)
	picture := "data:image/png;base64,aGVsbG8="

	_, err = s.UpdateProfileOverride(t.Context(), "u1", "Leroy", picture)
	require.NoError(t, err)
	require.Len(t, users.profileEvents, 1)
	assert.Equal(t, TopicProfileUpdated, users.profileEvents[0].Topic)
	assert.Equal(t, AccountLifecycleEvent{AccountID: "u1"}, users.profileEvents[0].Payload)

	_, err = s.UpdateProfileOverride(t.Context(), "u1", " Leroy ", picture)
	require.NoError(t, err)
	assert.Len(t, users.profileEvents, 1, "saving the same name and picture again announces nothing")

	_, err = s.UpdateProfileOverride(t.Context(), "u1", "Leroy", "")
	require.NoError(t, err)
	assert.Len(t, users.profileEvents, 2, "removing the picture is a change others must see")
}

type resolvedSecrets map[string]string

func (r resolvedSecrets) Value(_ context.Context, stored string) (string, error) {
	if v, ok := r[stored]; ok {
		return v, nil
	}
	return "", errors.New("unresolved")
}

func (r resolvedSecrets) Read(ctx context.Context, stored string) (string, error) {
	return r.Value(ctx, stored)
}

func (resolvedSecrets) Refresh(context.Context, string) (string, bool) { return "", false }

func TestProviderClient_ASignInSecretThatIsAReferenceIsResolvedAndAnOutageFailsOnlyThatProvider(t *testing.T) {
	ctx := context.Background()
	s, _, _, settings := newTestHarness(&fakeGitHub{user: ghUser("1", "owner")})
	_, err := settings.SetProviderOAuth(ctx, ProviderGoogle, "g-id", "op://Acme/google/secret")
	require.NoError(t, err)
	_, err = settings.SetProviderOAuth(ctx, ProviderDiscord, "d-id", "op://Acme/discord/secret")
	require.NoError(t, err)
	s.cfg.Secrets = resolvedSecrets{"op://Acme/google/secret": "real-google-secret"}

	google, err := s.providerClient(ctx, ProviderGoogle)
	require.NoError(t, err)
	_, err = s.providerClient(ctx, ProviderDiscord)

	assert.Equal(t, "real-google-secret", google.(*HTTPGoogleClient).clientSecret)
	assert.Error(t, err)
}

func TestSetProviderOAuth_MalformedSecretReference_RefusedWithoutEchoingIt(t *testing.T) {
	s, users, _, _ := newTestHarness(&fakeGitHub{user: ghUser("1", "owner")})
	seedOwner(t, users, "u1", "1", "owner")

	_, err := s.SetProviderOAuth(identitytest.OwnDevice(identity.WithActor(context.Background(), identity.Actor{ID: "u1", Session: true})), "u1", ProviderGoogle, "id", "op://Acme/only-two")

	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.NotContains(t, err.Error(), "only-two")
}
