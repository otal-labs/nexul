package automations

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// fakeUserAuth mimics the auth middleware chain, marking the request
// authenticated and calling next.
func fakeUserAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("X-Fell-Through", "true")
		next.ServeHTTP(w, r)
	})
}

func okHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok")) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	})
}

// allowScope is a ScopeGate fake standing in for integrations.RequireScope in
// unit tests (the real function, including its write-vs-read distinction, is
// exercised by gateway_integration_test.go): it grants GET/HEAD whenever the
// given scope is present and denies every other method, so a scope-mismatch
// test case doesn't need to know the real method/path table.
func allowScope(scope string) ScopeGate {
	return func(method, _ string, scopes []string) error {
		if (method == http.MethodGet || method == http.MethodHead) && slices.Contains(scopes, scope) {
			return nil
		}
		return apperrs.ErrForbidden
	}
}

func newGatewaySvc(t *testing.T, scope string, wired bool) (*Service, string) {
	t.Helper()
	svc := NewService(newFakeRepo(), allowAll("creator-1"))
	if wired {
		svc.SetGateway(allowScope(scope), nil)
	}
	a, raw, err := svc.Create(context.Background(), "creator-1", "ws-1", "webhook-relay", []string{scope})
	require.NoError(t, err)
	require.NotEmpty(t, a.CreatedBy)
	_, err = svc.SetEnabled(context.Background(), "creator-1", a.ID, true)
	require.NoError(t, err)
	return svc, raw
}

func TestRequireAutomation(t *testing.T) {
	t.Run("automation token with matching scope passes and acts as creator", func(t *testing.T) {
		svc, raw := newGatewaySvc(t, "tickets:read", true)
		var gotActor string
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			a := AutomationFromCtx(r.Context())
			require.NotNil(t, a)
			gotActor = a.CreatedBy
			w.WriteHeader(http.StatusOK)
		})
		handler := svc.RequireAutomation(fakeUserAuth, next)
		req := httptest.NewRequest(http.MethodGet, "/api/tickets", nil)
		req.Header.Set("Authorization", "Bearer "+raw)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, "creator-1", gotActor)
		assert.NotEqual(t, "true", req.Header.Get("X-Fell-Through"))
	})

	t.Run("gateway not wired denies rather than panics", func(t *testing.T) {
		svc, raw := newGatewaySvc(t, "tickets:read", false)
		handler := svc.RequireAutomation(fakeUserAuth, okHandler())
		req := httptest.NewRequest(http.MethodGet, "/api/tickets", nil)
		req.Header.Set("Authorization", "Bearer "+raw)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusForbidden, rec.Code)
	})

	t.Run("invalid automation token is unauthorized", func(t *testing.T) {
		svc, _ := newGatewaySvc(t, "tickets:read", true)
		handler := svc.RequireAutomation(fakeUserAuth, okHandler())
		req := httptest.NewRequest(http.MethodGet, "/api/tickets", nil)
		req.Header.Set("Authorization", "Bearer "+tokenPrefix+"AAAA")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusUnauthorized, rec.Code)
	})

	t.Run("non-automation token falls through to user auth", func(t *testing.T) {
		svc, _ := newGatewaySvc(t, "tickets:read", true)
		handler := svc.RequireAutomation(fakeUserAuth, okHandler())
		req := httptest.NewRequest(http.MethodGet, "/api/tickets", nil)
		req.Header.Set("Authorization", "Bearer session-token")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, "true", req.Header.Get("X-Fell-Through"))
	})

	t.Run("a switched-off automation's token is refused until it is switched on again", func(t *testing.T) {
		svc, raw := newGatewaySvc(t, "tickets:read", true)
		list, err := svc.List(context.Background(), "creator-1", "")
		require.NoError(t, err)
		require.Len(t, list, 1)
		id := list[0].ID
		handler := svc.RequireAutomation(fakeUserAuth, okHandler())
		call := func(path string) *httptest.ResponseRecorder {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.Header.Set("Authorization", "Bearer "+raw)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			return rec
		}

		_, err = svc.SetEnabled(context.Background(), "creator-1", id, false)
		require.NoError(t, err)
		for _, path := range []string{"/api/tickets", "/api/automations/" + id} {
			rec := call(path)
			assert.Equal(t, http.StatusUnauthorized, rec.Code, path)
			assert.Contains(t, rec.Body.String(), "automation is switched off", path)
			assert.Contains(t, rec.Body.String(), "automation_switched_off", path)
		}

		_, err = svc.SetEnabled(context.Background(), "creator-1", id, true)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, call("/api/tickets").Code, "the same token works again")
	})

	t.Run("revoked token rejected", func(t *testing.T) {
		svc, raw := newGatewaySvc(t, "tickets:read", true)
		list, err := svc.List(context.Background(), "creator-1", "")
		require.NoError(t, err)
		require.Len(t, list, 1)
		_, err = svc.RevokeToken(context.Background(), "creator-1", list[0].ID)
		require.NoError(t, err)
		handler := svc.RequireAutomation(fakeUserAuth, okHandler())
		req := httptest.NewRequest(http.MethodGet, "/api/tickets", nil)
		req.Header.Set("Authorization", "Bearer "+raw)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusUnauthorized, rec.Code)
	})
}

func TestRequireAutomation_SelfRead(t *testing.T) {
	svc := NewService(newFakeRepo(), allowAll("creator-1"))
	svc.SetGateway(allowScope("tickets:read"), nil)
	a, raw, err := svc.Create(context.Background(), "creator-1", "ws-1", "self-reader", []string{"docs:read"})
	require.NoError(t, err)
	_, err = svc.SetEnabled(context.Background(), "creator-1", a.ID, true)
	require.NoError(t, err)
	other, _, err := svc.Create(context.Background(), "creator-1", "ws-1", "someone-else", []string{"docs:read"})
	require.NoError(t, err)
	handler := svc.RequireAutomation(fakeUserAuth, okHandler())

	tests := []struct {
		name   string
		method string
		path   string
		want   int
	}{
		{"own record", http.MethodGet, "/api/automations/" + a.ID, http.StatusOK},
		{"own versions diff", http.MethodGet, "/api/automations/" + a.ID + "/versions/diff", http.StatusOK},
		{"own record, HEAD", http.MethodHead, "/api/automations/" + a.ID, http.StatusOK},
		{"own record, write", http.MethodPatch, "/api/automations/" + a.ID + "/enabled", http.StatusForbidden},
		{"another automation's record", http.MethodGet, "/api/automations/" + other.ID, http.StatusForbidden},
		{"id prefix collision", http.MethodGet, "/api/automations/" + a.ID + "x", http.StatusForbidden},
		{"the list", http.MethodGet, "/api/automations", http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path, nil)
			req.Header.Set("Authorization", "Bearer "+raw)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			assert.Equal(t, tt.want, rec.Code)
		})
	}
}

type downRepo struct{ Repo }

func (downRepo) GetByTokenHash(context.Context, string) (*Automation, error) {
	return nil, errors.New("read automations: disk I/O error")
}

// A 401 tells an automation its token is dead; a store that cannot be read says nothing of the token, and lets nobody in.
func TestRequireAutomation_AStoreThatCannotBeReadIsAFault(t *testing.T) {
	svc, raw := newGatewaySvc(t, "tickets:read", true)
	svc.repo = downRepo{svc.repo}
	reached := false
	handler := svc.RequireAutomation(fakeUserAuth, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	req := httptest.NewRequest(http.MethodGet, "/api/tickets", nil)
	req.Header.Set("Authorization", "Bearer "+raw)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.False(t, reached)
	assert.NotContains(t, rec.Body.String(), "disk")
}
