package auth

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/logging"
)

var errDisk = errors.New("read auth tables: disk I/O error")

// The stores below fail every read a sign-in rests on.
type downUsers struct{ UserStore }

func (downUsers) GetUserByID(context.Context, string) (*User, error) { return nil, errDisk }
func (downUsers) CountUsers(context.Context) (int, error)            { return 0, errDisk }

type downPATs struct{ PATStore }

func (downPATs) GetByHash(context.Context, string) (*PersonalAccessToken, error) { return nil, errDisk }

type downSessions struct{ SessionStore }

func (downSessions) GetSessionByHash(context.Context, string) (*Session, error) { return nil, errDisk }

type downPasskeys struct{ PasskeyStore }

func (downPasskeys) GetPasskey(context.Context, string) (*Passkey, error) { return nil, errDisk }

type downSettings struct{ SettingsStore }

func (downSettings) Get(context.Context) (Settings, error) { return Settings{}, errDisk }

// readOnlyPATs cannot stamp a token's last use.
type readOnlyPATs struct{ PATStore }

func (readOnlyPATs) TouchLastUsed(context.Context, string) error { return errDisk }

// A 401 signs a person out and sends an agent back to sign in, so it is only for a credential that is not good; a store
// that cannot be read lets nobody in and says so in the log alone.
func TestAuthenticate_AStoreThatCannotBeReadIsAFaultAndLetsNobodyIn(t *testing.T) {
	const session, token, pass = "session", "token", "setup pass"
	users := func(s *Service) { s.cfg.Users = downUsers{s.cfg.Users} }
	pats := func(s *Service) { s.cfg.PATs = downPATs{s.cfg.PATs} }
	sessions := func(s *Service) { s.cfg.Sessions = downSessions{s.cfg.Sessions} }
	api := func(s *Service, next http.Handler) http.Handler { return s.RequireAuth(next) }
	mcp := func(s *Service, next http.Handler) http.Handler { return s.RequireMCPAuth(next) }
	socket := func(s *Service, next http.Handler) http.Handler { return s.RequireWS(next) }
	invitation := func(s *Service, _ http.Handler) http.Handler { return NewHandler(s).Routes() }
	for _, tt := range []struct {
		name, credential, method, path string
		door                           func(*Service, http.Handler) http.Handler
		breakStore                     func(*Service)
		healthy                        int
	}{
		{"a session, no sessions", session, "GET", "/api/auth/me", api, sessions, 200},
		{"a session, no users", session, "GET", "/api/auth/me", api, users, 200},
		{"a token, no tokens", token, "GET", "/api/auth/me", api, pats, 200},
		{"a token, no users", token, "GET", "/api/auth/me", api, users, 200},
		{"a setup pass, no users", pass, "GET", "/api/machines", api, users, 200},
		{"a token on MCP", token, "POST", "/mcp", mcp, pats, 200},
		{"a session's socket", session, "GET", "/ws/events", socket, sessions, 200},
		{"a token's socket", token, "GET", "/ws/events", socket, users, 200},
		{"an invitation opened signed in", session, "POST", "/api/invitations/acceptance", invitation, sessions, 409},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s, store, _ := newPATHarness()
			s.cfg.PATs = readOnlyPATs{s.cfg.PATs}
			credential := ""
			if tt.credential == pass {
				credential = mustSetupPass(t, s)
			}
			if tt.credential != pass {
				u := seedPATUser(t, store)
				raw, _, err := s.MintPAT(t.Context(), u, "ci")
				require.NoError(t, err)
				credential, err = sign(s, u)
				require.NoError(t, err)
				if tt.credential == token {
					credential = raw
				}
			}
			ask := func() (rec *httptest.ResponseRecorder, reached bool, logs string) {
				var buf bytes.Buffer
				mux := httpx.NewServeMux()
				mux.Handle("/", tt.door(s, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true })))
				r := httptest.NewRequest(tt.method, tt.path+"?token="+credential, strings.NewReader(`{"token":"inv_x"}`))
				r.Header.Set("Authorization", "Bearer "+credential)
				rec = httptest.NewRecorder()
				logging.Observe(slog.New(slog.NewTextHandler(&buf, nil)), mux).ServeHTTP(rec, r)
				return rec, reached, buf.String()
			}
			rec, reached, _ := ask()
			require.Equal(t, tt.healthy, rec.Code, "the credential is good while the store answers")
			require.Equal(t, tt.healthy == http.StatusOK, reached)

			tt.breakStore(s)
			rec, reached, logs := ask()
			assert.False(t, reached, "a store that cannot be read let the request in")
			assert.Equal(t, http.StatusInternalServerError, rec.Code)
			assert.Empty(t, rec.Header().Get("WWW-Authenticate"), "nothing asks the client to sign in again")
			assert.JSONEq(t, `{"message":"internal error","code":"INTERNAL","request_id":"`+rec.Header().Get(logging.RequestIDHeader)+`"}`, rec.Body.String())
			assert.Contains(t, logs, "disk I/O error")
		})
	}
}

func TestOAuthToken_AUserStoreThatCannotBeReadIsAFaultAndGrantsNothing(t *testing.T) {
	s, users, _, userID := newOAuthHarness(t)
	clientID := mustClient(t, s)
	code := approvedCode(t, s, userID, clientID)
	s.cfg.Users = downUsers{users}

	granted, err := s.ExchangeOAuthCode(t.Context(), clientID, code, testRedirect, testVerifier)
	require.ErrorIs(t, err, errDisk)
	assert.Nil(t, granted)
}

func TestFinishPasskeyLogin_AStoreThatCannotBeReadIsAFaultAndSignsNobodyIn(t *testing.T) {
	for name, breakStore := range map[string]func(*Service){
		"passkeys": func(s *Service) { s.cfg.Passkeys = downPasskeys{s.cfg.Passkeys} },
		"users":    func(s *Service) { s.cfg.Users = downUsers{s.cfg.Users} },
	} {
		t.Run(name, func(t *testing.T) {
			h := newPasskeyHarness(t)
			a := h.register(t, h.userID)
			breakStore(h.s)
			token, err := h.signIn(t, a, "nexul.example.com", testOrigin)
			require.ErrorIs(t, err, errDisk)
			assert.NotErrorIs(t, err, apperrs.ErrUnauthorized)
			assert.Empty(t, token)
		})
	}
}

func TestDeletePasskey_AStoreThatCannotBeReadIsAFaultNotAMissingPasskey(t *testing.T) {
	h := newPasskeyHarness(t)
	h.s.cfg.Passkeys = downPasskeys{h.s.cfg.Passkeys}
	err := h.s.DeletePasskey(t.Context(), h.userID, "pk")
	require.ErrorIs(t, err, errDisk)
	assert.NotErrorIs(t, err, apperrs.ErrNotFound)
}

func TestSecureCookie_WhenTheSettingsCannotBeReadStaysSecure(t *testing.T) {
	s, _, _, settings := newTestHarness(&fakeGitHub{})
	assert.False(t, s.secureCookie(t.Context(), false), "an instance on plain http")
	s.cfg.Settings = downSettings{settings}
	assert.True(t, s.secureCookie(t.Context(), false))
}
