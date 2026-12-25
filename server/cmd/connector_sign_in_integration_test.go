package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/connectors"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
)

// oneProvider is an OAuth provider that takes every code.
type oneProvider struct{}

func (oneProvider) Configured(context.Context) (bool, error) { return true, nil }
func (oneProvider) AuthorizeURL(state string) string {
	return "https://provider.example.com/authorize?state=" + url.QueryEscape(state)
}
func (oneProvider) Exchange(context.Context, string) (*connectors.TokenSet, error) {
	return &connectors.TokenSet{AccessToken: "token", ExpiresIn: time.Hour}, nil
}
func (oneProvider) Refresh(context.Context, string) (*connectors.TokenSet, error) { return nil, nil }
func (oneProvider) Revoke(context.Context, string) error                          { return nil }

// TestConnectorSignIn_ConnectsForAnActivePersonWhoHoldsIt starts a provider sign-in as the Owner over the real accounts and
// permissions, and completes it as each account then stands.
func TestConnectorSignIn_ConnectsForAnActivePersonWhoHoldsIt(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, meanwhile, refused string
	}{
		{name: "still the Owner"},
		{name: "disabled", meanwhile: `UPDATE users SET account_status = 'disabled' WHERE id = ?`, refused: "account is not active"},
		{name: "out of every workspace", meanwhile: `DELETE FROM workspace_members WHERE user_id = ?`, refused: "connectors:write required"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newPermFixture(t)
			h := connectors.NewHandler(connectors.NewService(connectors.Config{
				Store: f.store.Connectors, AppConfigStore: f.store.ConnectorAppConfig, Gate: f.svc.accessSvc, Active: activeAccount(f.store.Users),
				Registry: []connectors.Connector{{ID: "github", Name: "GitHub", OAuth: oneProvider{}}},
			}))
			start := httptest.NewRecorder()
			h.Routes().ServeHTTP(start, httptest.NewRequest(http.MethodGet, "/api/connectors/github/oauth/start", nil).WithContext(identity.WithUserID(signedIn(uOwner), uOwner)))
			require.Equal(t, http.StatusOK, start.Code, start.Body.String())
			state := start.Result().Cookies()[0]
			if tt.meanwhile != "" {
				_, err := f.db.Exec(tt.meanwhile, uOwner)
				require.NoError(t, err)
			}
			req := httptest.NewRequest(http.MethodGet, "/auth/connectors/github/callback?code=abc&state="+url.QueryEscape(state.Value), nil)
			req.AddCookie(state)
			back := httptest.NewRecorder()
			h.PublicRoutes().ServeHTTP(back, req)

			loc, err := url.Parse(back.Header().Get("Location"))
			require.NoError(t, err)
			cred, err := f.store.Connectors.GetCredentials(t.Context(), "github")
			if tt.refused != "" {
				assert.Contains(t, loc.Query().Get("error"), tt.refused)
				require.ErrorIs(t, err, apperrs.ErrNotFound)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, uOwner, cred.ConnectedBy)
		})
	}
}
