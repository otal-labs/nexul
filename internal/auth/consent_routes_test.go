package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/identity"
)

// TestConsentRoutes_RefuseATokenBeforeTheUseCase: an act that means a person decided answers its own refusal to a token in
// the handler; the service is nil, so reaching the use-case, which takes that person's proof, would panic (ADR 0309).
func TestConsentRoutes_RefuseATokenBeforeTheUseCase(t *testing.T) {
	api := NewHandler(nil).ProtectedRoutes()
	for _, tc := range []struct {
		method, path, body string
		refusal            error
	}{
		{http.MethodPut, "/api/auth/settings/oauth/google", `{"client_id":"","client_secret":""}`, errProviderOnOwnDevice},
		{http.MethodPatch, "/api/auth/tokens/t-1", `{"ask_tools":[]}`, errAskToolsOnOwnDevice},
		{http.MethodPatch, "/api/auth/tokens/t-1", `{"project_ids":[]}`, errTokenProjectsOnOwnDevice},
		{http.MethodPost, "/api/auth/tokens/t-1/deny-waiting", `{}`, errDecideOnOwnDevice},
		{http.MethodPost, "/api/auth/approvals/a-1/approve", `{}`, errDecideOnOwnDevice},
		{http.MethodPost, "/api/auth/approvals/a-1/deny", `{}`, errDecideOnOwnDevice},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req = req.WithContext(identity.WithActor(withPrincipal(req.Context(), &User{ID: "u-alice"}, nil), identity.Actor{ID: "u-alice"}))
		rec := httptest.NewRecorder()
		api.ServeHTTP(rec, req)
		var refused httpx.Envelope
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &refused), tc.path)
		assert.Equal(t, http.StatusForbidden, rec.Code, tc.path)
		assert.Equal(t, httpx.Message(tc.refusal), refused.Message, tc.path)
	}
}
