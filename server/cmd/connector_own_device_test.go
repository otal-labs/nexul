package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/connectors"
	"github.com/otal-labs/nexul/internal/platform/config"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/mail/mailtest"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

// Every route that changes or checks a connector takes a person on their own device, as the mail settings do for the
// same connector; the list is the handler's own, so a new route is held to it too.
func TestConnectorRoutes_ThatChangeOne_RefuseATokenAndTakeASession(t *testing.T) {
	t.Parallel()
	h, store, svc := newRouter(t)
	userID, token := signedInOwner(t, store, svc)
	session, err := svc.authSvc.CreateSession(t.Context(), userID)
	require.NoError(t, err)
	changes := []httpx.Route{{Method: http.MethodGet, Path: "/api/connectors/{id}/oauth/start"}}
	for _, r := range httpx.RoutesOf(svc.connectorsHandler.Routes()) {
		if r.Method != http.MethodGet {
			changes = append(changes, r)
		}
	}
	require.Greater(t, len(changes), 6)
	for _, r := range changes {
		path := strings.ReplaceAll(r.Path, "{id}", "github")

		refused := callAPI(t, h, r.Method, path, token, `{}`)
		assert.Equal(t, http.StatusForbidden, refused.Code, "%s %s with a token", r.Method, path)
		assert.Contains(t, refused.Body.String(), strings.TrimPrefix(connectors.ErrChangeOnOwnDevice.Error(), "forbidden: "), "%s %s", r.Method, path)

		taken := callAPI(t, h, r.Method, path, session, `{}`)
		assert.NotEqual(t, http.StatusForbidden, taken.Code, "%s %s with a session: %s", r.Method, path, taken.Body.String())
	}
}

func TestConnectorManual_TheMailServerIsSetByAPersonAlone(t *testing.T) {
	t.Parallel()
	h, store, svc := newRouter(t)
	userID, token := signedInOwner(t, store, svc)
	session, err := svc.authSvc.CreateSession(t.Context(), userID)
	require.NoError(t, err)
	fields, err := json.Marshal(mailtest.Start(t).Fields("team@example.com"))
	require.NoError(t, err)

	assert.Equal(t, http.StatusForbidden, callAPI(t, h, http.MethodPost, "/api/connectors/email/manual", token, string(fields)).Code)
	assert.Contains(t, callAPI(t, h, http.MethodGet, "/api/email", token, "").Body.String(), `"configured":false`)

	saved := callAPI(t, h, http.MethodPost, "/api/connectors/email/manual", session, string(fields))
	assert.Equal(t, http.StatusOK, saved.Code, saved.Body.String())
}

// First-run setup saves the Cloudflare token before there is anyone to sign in.
func TestConnectorManual_ASetupPassStillReachesIt(t *testing.T) {
	t.Parallel()
	var data string
	h, _, svc := routerWith(t, migrated.DB(t), func(cfg *config.Config) { data = filepath.Dir(cfg.DBPath) })
	require.NoError(t, svc.authSvc.WriteSetupCode(t.Context()))
	code, err := os.ReadFile(filepath.Join(data, "enroll", "setup"))
	require.NoError(t, err)
	pass, err := svc.authSvc.UnlockSetup(t.Context(), "192.0.2.1", strings.TrimSpace(string(code)))
	require.NoError(t, err)

	got := callAPI(t, h, http.MethodPost, "/api/connectors/cloudflare/manual", pass.Token, `{}`)

	assert.Equal(t, http.StatusBadRequest, got.Code, got.Body.String())
	assert.Contains(t, got.Body.String(), "is required", "past the door, it asks for the token")
}
