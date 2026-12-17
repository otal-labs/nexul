package integrations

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

// TestConsentRoutes_RefuseATokenBeforeTheUseCase: letting outbound posts reach a private network is the Owner's act, so
// the handler answers even the Owner's token with its refusal; the service is nil, so reaching it would panic (ADR 0309).
func TestConsentRoutes_RefuseATokenBeforeTheUseCase(t *testing.T) {
	api := NewPrivateTargetsHandler(nil).Routes()
	req := httptest.NewRequest(http.MethodPut, "/api/instance/private-network-targets", strings.NewReader(`{"enabled":true}`))
	req = req.WithContext(identity.WithActor(req.Context(), identity.Actor{ID: "u-owner"}))
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	var refused httpx.Envelope
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &refused))
	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Equal(t, httpx.Message(errPrivateTargetsOnOwnDevice), refused.Message)
}
