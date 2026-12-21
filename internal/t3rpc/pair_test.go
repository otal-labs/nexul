package t3rpc

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// The real T3 server is never reachable in CI (ticket 11's brief); every
// case here runs against an httptest.Server standing in for it.

func TestExchange_Success(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/oauth/token", r.URL.Path)
		require.NoError(t, r.ParseForm())
		assert.Equal(t, "urn:ietf:params:oauth:grant-type:token-exchange", r.Form.Get("grant_type"))
		assert.Equal(t, "one-time-token", r.Form.Get("subject_token"))
		assert.Equal(t, "urn:t3:params:oauth:token-type:environment-bootstrap", r.Form.Get("subject_token_type"))
		assert.Equal(t, "urn:ietf:params:oauth:token-type:access_token", r.Form.Get("requested_token_type"))
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{ //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
			"access_token": "bearer-xyz", "issued_token_type": "urn:ietf:params:oauth:token-type:access_token",
			"token_type": "Bearer", "expires_in": 3600, "scope": clientScopes,
		})
	}))
	defer srv.Close()

	token, expiresIn, err := Exchange(context.Background(), srv.Client(), srv.URL, "one-time-token")
	require.NoError(t, err)
	assert.Equal(t, "bearer-xyz", token)
	assert.Equal(t, time.Hour, expiresIn, "the lifetime T3 reported, not the 30-day default")
}

func TestExchange_FallsBackToTheLegacyScopesWhenT3RefusesTheCurrentOnes(t *testing.T) {
	t.Parallel()
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, r.ParseForm())
		asked = append(asked, r.Form.Get("scope"))
		if r.Form.Get("scope") != legacyClientScopes {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"_tag":"EnvironmentRequestInvalidError","code":"invalid_request","reason":"invalid_scope"}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "bearer-xyz", "token_type": "Bearer"}) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	}))
	defer srv.Close()

	token, _, err := Exchange(context.Background(), srv.Client(), srv.URL, "tok")
	require.NoError(t, err)
	assert.Equal(t, "bearer-xyz", token)
	assert.Equal(t, []string{clientScopes, providersClientScopes, previousClientScopes, legacyClientScopes}, asked)
}

func TestExchange_AsksWithoutProvidersManageWhenT3PredatesIt(t *testing.T) {
	t.Parallel()
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, r.ParseForm())
		asked = append(asked, r.Form.Get("scope"))
		if strings.Contains(r.Form.Get("scope"), "providers:manage") {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"code":"invalid_request","reason":"invalid_scope"}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "bearer-xyz", "token_type": "Bearer"}) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	}))
	defer srv.Close()

	_, _, err := Exchange(t.Context(), srv.Client(), srv.URL, "tok")
	require.NoError(t, err)
	assert.Equal(t, []string{clientScopes, providersClientScopes, previousClientScopes}, asked)
}

func TestExchange_DefaultsExpiryWhenMissing(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "bearer-xyz", "token_type": "Bearer"}) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	}))
	defer srv.Close()

	_, expiresIn, err := Exchange(context.Background(), srv.Client(), srv.URL, "tok")
	require.NoError(t, err)
	assert.Equal(t, 30*24*3600, int(expiresIn.Seconds()))
}

func TestExchange_ServerError(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte("invalid_grant: one-time token expired")) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	}))
	defer srv.Close()

	_, _, err := Exchange(context.Background(), srv.Client(), srv.URL, "expired-token")
	require.ErrorIs(t, err, apperrs.ErrInvalid)
}

func TestExchange_NoAccessToken(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"token_type": "Bearer"}) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	}))
	defer srv.Close()

	_, _, err := Exchange(context.Background(), srv.Client(), srv.URL, "tok")
	require.ErrorIs(t, err, apperrs.ErrInvalid)
}

func TestExchange_Unreachable(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	srv.Close() // closed immediately: connecting now fails, simulating a sleeping computer.

	_, _, err := Exchange(context.Background(), srv.Client(), srv.URL, "tok")
	require.ErrorIs(t, err, apperrs.ErrRetryable)
}

func TestDescribe_Success(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, wellKnownEnvironmentPath, r.URL.Path)
		_ = json.NewEncoder(w).Encode(map[string]any{ //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
			"environmentId": "env-1", "label": "home", "platform": "linux",
			"serverVersion": "0.0.34", "capabilities": []string{},
		})
	}))
	defer srv.Close()

	d, err := Describe(context.Background(), srv.Client(), srv.URL)
	require.NoError(t, err)
	assert.Equal(t, "0.0.34", d.ServerVersion)
}

func TestDescribe_MissingField(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"environmentId": "env-1"}) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	}))
	defer srv.Close()

	_, err := Describe(context.Background(), srv.Client(), srv.URL)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
}
