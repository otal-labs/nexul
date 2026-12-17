package dns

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

// TestConsentRoutes_RefuseATokenBeforeTheUseCase: keeping a change on trial and switching trials are a person's acts,
// so the handler answers a token with their refusal; the service is nil, so reaching the use-case would panic (ADR 0309).
func TestConsentRoutes_RefuseATokenBeforeTheUseCase(t *testing.T) {
	api := NewHandler(nil).Routes()
	for _, tc := range []struct {
		method, path, body string
		refusal            error
	}{
		{http.MethodPost, "/api/dns/trials/t-1/confirm", "", errConfirmTrialOnOwnDevice},
		{http.MethodPut, "/api/dns/trial-settings", `{"enabled":true}`, errTrialSettingsOnOwnDevice},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req = req.WithContext(identity.WithActor(req.Context(), identity.Actor{ID: "u-alice"}))
		rec := httptest.NewRecorder()
		api.ServeHTTP(rec, req)
		var refused httpx.Envelope
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &refused), tc.path)
		assert.Equal(t, http.StatusForbidden, rec.Code, tc.path)
		assert.Equal(t, httpx.Message(tc.refusal), refused.Message, tc.path)
	}
}
