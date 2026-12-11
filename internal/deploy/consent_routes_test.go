package deploy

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
	api := NewHandler(nil).Routes()
	for _, tc := range []struct {
		routes             http.Handler
		method, path, body string
		refusal            error
	}{
		{api, http.MethodPut, "/api/projects/p-1/status-page", `{"public":true,"title":"Acme"}`, errStatusPageOnOwnDevice},
		{api, http.MethodPut, "/api/projects/p-1/status-page/incidents/i-1", `{"summary":"Fixed"}`, errStatusPageOnOwnDevice},
		{api, http.MethodPut, "/api/stacks/s-1/episodes/o-1/acknowledgement", "", errAckOnOwnDevice},
		{api, http.MethodDelete, "/api/stacks/s-1/episodes/o-1/acknowledgement", "", errAckOnOwnDevice},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req = req.WithContext(identity.WithActor(req.Context(), identity.Actor{ID: "u-alice"}))
		rec := httptest.NewRecorder()
		tc.routes.ServeHTTP(rec, req)
		var refused httpx.Envelope
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &refused), tc.path)
		assert.Equal(t, http.StatusForbidden, rec.Code, tc.path)
		assert.Equal(t, httpx.Message(tc.refusal), refused.Message, tc.path)
	}
}
