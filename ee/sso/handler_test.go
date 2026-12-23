package sso

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
)

type fakeBrowser struct{ minted []string }

func (fakeBrowser) SPAOrigin(*http.Request) string  { return "https://nexul.example.com" }
func (fakeBrowser) SecureCookie(*http.Request) bool { return true }
func (b *fakeBrowser) SSOSessionFor(_ *http.Request, userID string) (string, error) {
	b.minted = append(b.minted, userID)
	return "ses_" + userID, nil
}

func serve(t *testing.T, h http.Handler, method, target, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(asActor(t), method, target, strings.NewReader(body))
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHandler_Start_RedirectsToTheProviderWithTheStateInAHttpOnlyCookie(t *testing.T) {
	t.Parallel()
	h := newHarness(t, true)
	rec := serve(t, NewHandler(h.svc, &fakeBrowser{}).PublicRoutes(), http.MethodGet, "/auth/oidc", "")

	require.Equal(t, http.StatusFound, rec.Code)
	cookie := rec.Result().Cookies()[0]
	assert.Equal(t, stateCookie, cookie.Name)
	assert.True(t, cookie.HttpOnly)
	assert.Equal(t, http.SameSiteLaxMode, cookie.SameSite)
	assert.Equal(t, "https://idp.test/authorize?state="+cookie.Value, rec.Header().Get("Location"))
}

func TestHandler_Callback(t *testing.T) {
	t.Parallel()
	state := &http.Cookie{Name: stateCookie, Value: "state-1"}
	tests := []struct {
		name     string
		query    string
		cookies  []*http.Cookie
		licensed bool
		setup    func(*harness)
		want     string
	}{
		{"a signed-in person lands on /login with their session", "state=state-1&code=c", []*http.Cookie{state}, true,
			func(h *harness) { h.accounts.byEmail["alice@example.com"] = Account{UserID: "u-1", Status: "active"} },
			"https://nexul.example.com/login?token=ses_u-1"},
		{"no state cookie", "state=state-1&code=c", nil, true, nil, "/login?error=state_mismatch"},
		{"another browser's state", "state=state-2&code=c", []*http.Cookie{state}, true, nil, "/login?error=state_mismatch"},
		{"the provider's refusal", "state=state-1&error=access_denied", []*http.Cookie{state}, true, nil, "/login?error=access_denied"},
		{"another provider error", "state=state-1&error=server_error", []*http.Cookie{state}, true, nil, "/login?error=provider_error"},
		{"no code", "state=state-1", []*http.Cookie{state}, true, nil, "/login?error=sso_failed"},
		{"an unverified email", "state=state-1&code=c", []*http.Cookie{state}, true,
			func(h *harness) { h.idp.claims.EmailVerified = false }, "/login?error=sso_email_unverified"},
		{"a disabled account", "state=state-1&code=c", []*http.Cookie{state}, true,
			func(h *harness) { h.accounts.byEmail["alice@example.com"] = Account{UserID: "u-1", Status: "disabled"} }, "/login?error=account_disabled"},
		{"a removed account", "state=state-1&code=c", []*http.Cookie{state}, true,
			func(h *harness) { h.accounts.byEmail["alice@example.com"] = Account{UserID: "u-1", Status: "removed"} }, "/login?error=account_removed"},
		{"a role that can no longer be joined", "state=state-1&code=c", []*http.Cookie{state}, true,
			func(h *harness) { h.accounts.roles["member"] = false }, "/login?error=sso_not_ready"},
		{"a lapsed license and nobody linked yet", "state=state-1&code=c", []*http.Cookie{state}, false, nil, "/login?error=sso_lapsed"},
		{"no provider set", "state=state-1&code=c", []*http.Cookie{state}, true, func(h *harness) { h.repo.st = Settings{} }, "/login?error=not_configured"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, tt.licensed)
			if tt.setup != nil {
				tt.setup(h)
			}
			b := &fakeBrowser{}
			rec := serve(t, NewHandler(h.svc, b).PublicRoutes(), http.MethodGet, "/auth/oidc/callback?"+tt.query, "", tt.cookies...)

			require.Equal(t, http.StatusFound, rec.Code)
			loc := rec.Header().Get("Location")
			assert.True(t, strings.HasSuffix(loc, tt.want) || loc == tt.want, "went to %s, want %s", loc, tt.want)
			if !strings.Contains(tt.want, "token=") {
				assert.Empty(t, b.minted, "no session starts on a refused sign-in")
			}
		})
	}
}

func TestHandler_Callback_UsesTheStateCookieOnce(t *testing.T) {
	t.Parallel()
	h := newHarness(t, true)
	h.accounts.byEmail["alice@example.com"] = Account{UserID: "u-1", Status: "active"}
	rec := serve(t, NewHandler(h.svc, &fakeBrowser{}).PublicRoutes(), http.MethodGet, "/auth/oidc/callback?state=s&code=c", "",
		&http.Cookie{Name: stateCookie, Value: "s"})

	cleared := rec.Result().Cookies()
	require.Len(t, cleared, 1)
	assert.Equal(t, stateCookie, cleared[0].Name)
	assert.Negative(t, cleared[0].MaxAge, "the cookie is cleared, so the same callback cannot be replayed")
}

func TestHandler_PublicState_NeedsNoSession(t *testing.T) {
	t.Parallel()
	h := newHarness(t, true)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/auth/sso", nil)
	rec := httptest.NewRecorder()
	NewHandler(h.svc, &fakeBrowser{}).PublicRoutes().ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"active":true,"name":"Acme SSO","only":false,"protocol":"oidc"}`, rec.Body.String())
}

func TestHandler_Settings_NeverReturnTheClientSecret_AndAnswerRefusalsWithTheirStatus(t *testing.T) {
	t.Parallel()
	h := newHarness(t, true)
	routes := NewHandler(h.svc, &fakeBrowser{}).Routes()

	rec := serve(t, routes, http.MethodGet, "/api/instance/sso", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.NotContains(t, rec.Body.String(), verifiedSecret)
	assert.Contains(t, rec.Body.String(), `"client_secret_set":true`)

	rec = serve(t, routes, http.MethodPut, "/api/instance/sso", `{"issuer_url":"http://insecure.example.com"}`)
	assert.Equal(t, http.StatusBadRequest, rec.Code)

	rec = serve(t, routes, http.MethodPut, "/api/instance/sso", `{"display_name":"Acme"}`)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.NotContains(t, rec.Body.String(), verifiedSecret)

	rec = serve(t, routes, http.MethodPost, "/api/instance/sso/verify?check=issuer", `{"issuer_url":"https://idp.example.com"}`)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"detail":"Found the sign-in endpoints at idp.example.com"}`, rec.Body.String())
	rec = serve(t, routes, http.MethodPost, "/api/instance/sso/verify?check=secret", `{"client_secret":"plain"}`)
	assert.Equal(t, http.StatusNoContent, rec.Code)

	rec = serve(t, routes, http.MethodDelete, "/api/instance/sso", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"unlocked":true,"configured":false,"issuer_url":"","client_id":"","client_secret_set":false,"display_name":"","join_role_id":"","only":false,"redirect_uri":"https://nexul.example.com/auth/oidc/callback","active":false}`, rec.Body.String())
}

func TestHandler_Move_JoinsTheTwoAccountsNamedInTheBody(t *testing.T) {
	t.Parallel()
	h := newHarness(t, true)
	routes := NewHandler(h.svc, &fakeBrowser{}).Routes()

	rec := serve(t, routes, http.MethodPost, "/api/instance/sso/move", `{"from_account_id":"u-dup","to_account_id":"u-alice"}`)
	require.Equal(t, http.StatusNoContent, rec.Code)
	assert.Equal(t, []string{"u-dup>u-alice"}, h.accounts.moved)

	rec = serve(t, routes, http.MethodPost, "/api/instance/sso/move", `{"from_account_id":"u-alice","to_account_id":"u-alice"}`)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestHandler_Moves_ReadsLinksAndExpectsSignIns(t *testing.T) {
	t.Parallel()
	h := newHarness(t, true)
	h.moves.old = []MoveAccount{{ID: "u-alice", Login: "alice", Name: "Alice", Email: "alice@example.com"}}
	routes := NewHandler(h.svc, &fakeBrowser{}).Routes()

	rec := serve(t, routes, http.MethodGet, "/api/instance/sso/moves", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"protocol":"oidc","provider_name":"Acme SSO","unmatched":[],"expected":[],"people":[
		{"id":"u-alice","login":"alice","name":"Alice","email":"alice@example.com","created_at":"0001-01-01T00:00:00Z","match":null,"expected_email":""}]}`, rec.Body.String())

	rec = serve(t, routes, http.MethodPost, "/api/instance/sso/moves", `{"pairs":[{"from_account_id":"u-dup","to_account_id":"u-alice"},{"from_account_id":"u-x","to_account_id":"u-x"}]}`)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"results":[{"from_account_id":"u-dup","to_account_id":"u-alice","moved":true,"message":""},
		{"from_account_id":"u-x","to_account_id":"u-x","moved":false,"message":"single sign-on moves between two different accounts"}]}`, rec.Body.String())
	assert.Equal(t, http.StatusBadRequest, serve(t, routes, http.MethodPost, "/api/instance/sso/moves", `{"pairs":[]}`).Code)
	assert.Equal(t, http.StatusBadRequest, serve(t, routes, http.MethodPost, "/api/instance/sso/moves", `{`).Code)

	rec = serve(t, routes, http.MethodPut, "/api/instance/sso/expected/u-bob", `{"email":"bob@example.com"}`)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"email":"bob@example.com"`)
	assert.Equal(t, http.StatusBadRequest, serve(t, routes, http.MethodPut, "/api/instance/sso/expected/u-bob", `{"email":"nope"}`).Code)
	assert.Equal(t, http.StatusBadRequest, serve(t, routes, http.MethodPut, "/api/instance/sso/expected/u-bob", `{`).Code)

	assert.Equal(t, http.StatusNoContent, serve(t, routes, http.MethodDelete, "/api/instance/sso/expected/u-bob", "").Code)
	assert.Equal(t, http.StatusNotFound, serve(t, routes, http.MethodDelete, "/api/instance/sso/expected/u-bob", "").Code)

	h.svc.cfg.Gate = fakeGate{err: apperrs.ErrForbidden}
	assert.Equal(t, http.StatusForbidden, serve(t, routes, http.MethodGet, "/api/instance/sso/moves", "").Code)
}

// Each change of the provider takes a person on their own device; reading it does not.
func TestHandler_ChangingTheProvider_TakesAPersonsOwnSession(t *testing.T) {
	t.Parallel()
	routes := NewHandler(newHarness(t, true).svc, &fakeBrowser{}).Routes()
	call := func(a identity.Actor, method, target string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(identity.WithActor(t.Context(), a), method, target, strings.NewReader(`{}`))
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, req)
		return rec
	}
	token, session := identity.Actor{ID: "owner-1"}, identity.Actor{ID: "owner-1", Session: true}
	for _, change := range [][2]string{
		{http.MethodPut, "/api/instance/sso"}, {http.MethodDelete, "/api/instance/sso"},
		{http.MethodPut, "/api/instance/saml"}, {http.MethodDelete, "/api/instance/saml"},
		{http.MethodPost, "/api/instance/saml/rotate"}, {http.MethodPost, "/api/instance/saml/retire"},
	} {
		rec := call(token, change[0], change[1])
		assert.Equal(t, http.StatusForbidden, rec.Code, change)
		assert.Contains(t, rec.Body.String(), "change single sign-on in the web app", change)
		assert.NotEqual(t, http.StatusForbidden, call(session, change[0], change[1]).Code, change)
	}
	for _, target := range []string{"/api/instance/sso", "/api/instance/saml"} {
		assert.Equal(t, http.StatusOK, call(token, http.MethodGet, target).Code, target)
	}
}

// Each act that hands someone a way in to an account takes a person on their own device, and its refusal names the page
// that does it: a single move is on the person's account, the rest under Move sign-ins.
func TestHandler_MovingASignIn_TakesAPersonsOwnSessionAndSaysWhere(t *testing.T) {
	t.Parallel()
	h := newHarness(t, true)
	routes := NewHandler(h.svc, &fakeBrowser{}).Routes()
	for _, act := range []struct{ method, target, where string }{
		{http.MethodPost, "/api/instance/sso/move", "Settings, Team"},
		{http.MethodPost, "/api/instance/sso/moves", "Settings, Sign-in providers, Move sign-ins"},
		{http.MethodPut, "/api/instance/sso/expected/u-bob", "Settings, Sign-in providers, Move sign-ins"},
		{http.MethodDelete, "/api/instance/sso/expected/u-bob", "Settings, Sign-in providers, Move sign-ins"},
	} {
		ctx := identity.WithActor(t.Context(), identity.Actor{ID: "owner-1"})
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, act.method, act.target, strings.NewReader(`{}`)))
		assert.Equal(t, http.StatusForbidden, rec.Code, act)
		assert.Contains(t, rec.Body.String(), act.where, act)
	}
	assert.Empty(t, h.accounts.moved)
}
