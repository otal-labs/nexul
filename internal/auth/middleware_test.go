package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/identity"
)

func TestRequireAuth_AcceptableCredentials(t *testing.T) {
	s, users, _ := newPATHarness()
	u := seedPATUser(t, users)
	raw, _, err := s.MintPAT(context.Background(), u, "ci")
	require.NoError(t, err)
	session, err := sign(s, u)
	require.NoError(t, err)

	h := s.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := UserFromCtx(r.Context())
		if user == nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(user.ID)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	}))

	tests := []struct {
		name  string
		token string
		want  int
	}{
		{"session token", session, http.StatusOK},
		{"personal access token", raw, http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Header.Set("Authorization", "Bearer "+tt.token)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			assert.Equal(t, tt.want, rec.Code)
			if tt.want == http.StatusOK {
				assert.Equal(t, u, rec.Body.String(), "request must act as the token's user")
			}
		})
	}
}

func TestRequireAuth_Rejections(t *testing.T) {
	s, users, _ := newPATHarness()
	u := seedPATUser(t, users)
	raw, pat, err := s.MintPAT(context.Background(), u, "ci")
	require.NoError(t, err)
	require.NoError(t, s.RevokePAT(context.Background(), u, pat.ID))
	run, _, err := s.MintRunPAT(context.Background(), u, "Run on Build box", "comp-1", time.Now().Add(time.Hour), "")
	require.NoError(t, err)
	computer, _, err := s.MintComputerPAT(context.Background(), u, "comp-1", "Build box")
	require.NoError(t, err)

	h := s.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	valid, err := sign(s, u)
	require.NoError(t, err)

	tests := []struct {
		name  string
		token string
		want  int
	}{
		{"no token", "", http.StatusUnauthorized},
		{"garbage token", "nonsense", http.StatusUnauthorized},
		{"tampered session", valid + "x", http.StatusUnauthorized},
		{"revoked pat", raw, http.StatusUnauthorized},
		{"unknown pat", patPrefix + "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", http.StatusUnauthorized},
		{"run's own token, which would mint a standing token", run, http.StatusUnauthorized},
		{"computer's token", computer, http.StatusUnauthorized},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tt.token != "" {
				req.Header.Set("Authorization", "Bearer "+tt.token)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			assert.Equal(t, tt.want, rec.Code)
			assert.Equal(t, `Bearer realm="nexul"`, rec.Header().Get("WWW-Authenticate"), "RFC 6750 challenge on every 401")
		})
	}
}

func TestRequireAuth_DisabledUserCannotUseExistingCredentials(t *testing.T) {
	s, users, _ := newPATHarness()
	u := seedPATUser(t, users)
	session, err := sign(s, u)
	require.NoError(t, err)
	raw, _, err := s.MintPAT(context.Background(), u, "ci")
	require.NoError(t, err)
	require.NoError(t, users.SetAccountStatus(context.Background(), u, AccountDisabled))

	h := s.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	for _, token := range []string{session, raw} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusUnauthorized, rec.Code)
	}
}

func TestRequireAuth_NoPATStoreConfigured(t *testing.T) {
	s, users, _, _ := newTestHarness(&fakeGitHub{user: ghUser("1", "owner")})
	_, _, err := users.UpsertUser(context.Background(), &Identity{UserID: "u1", Provider: ProviderGitHub, ProviderUserID: "1", Login: "owner"})
	require.NoError(t, err)

	h := s.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+patPrefix+"something")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
}

// TestRequireMCPAuth_NamesHowEachCredentialCameIn: a request's audit row says how it came in from the credential alone,
// so a run's own token names its computer and play run, and nothing the caller sends changes it (ADR 0257).
func TestRequireMCPAuth_NamesHowEachCredentialCameIn(t *testing.T) {
	s, _, _, userID := newOAuthHarness(t)
	ctx := t.Context()
	session, err := sign(s, userID)
	require.NoError(t, err)
	plain, _, err := s.MintPAT(ctx, userID, "ci")
	require.NoError(t, err)
	computer, _, err := s.MintComputerPAT(ctx, userID, "comp-1", "Build box")
	require.NoError(t, err)
	run, _, err := s.MintRunPAT(identity.WithTrail(ctx, "trail-1"), userID, "Run on Build box", "comp-1", time.Now().Add(time.Hour), "")
	require.NoError(t, err)
	turn, _, err := s.MintRunPAT(ctx, userID, "Run on Build box", "comp-1", time.Now().Add(time.Hour), "")
	require.NoError(t, err)
	clientID := mustClient(t, s)
	grant, err := s.ExchangeOAuthCode(ctx, clientID, approvedCode(t, s, userID, clientID), testRedirect, testVerifier)
	require.NoError(t, err)

	tests := []struct {
		name, token string
		want        Via
	}{
		{"a device session", session, Via{Kind: "session"}},
		{"a personal token", plain, Via{Kind: "token"}},
		{"a paired computer's token", computer, Via{Kind: "computer", ComputerID: "comp-1"}},
		{"a play run's own token", run, Via{Kind: "run", ComputerID: "comp-1", TrailID: "trail-1"}},
		{"a chat turn's own token", turn, Via{Kind: "run", ComputerID: "comp-1"}},
		{"a sign-in grant", grant.AccessToken, Via{Kind: "grant"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got Via
			h := s.RequireMCPAuth(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = ViaFromCtx(r.Context()) }))
			req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
			req.Header.Set("Authorization", "Bearer "+tt.token)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			require.Equal(t, http.StatusOK, rec.Code)
			assert.Equal(t, tt.want, got)
		})
	}
}
