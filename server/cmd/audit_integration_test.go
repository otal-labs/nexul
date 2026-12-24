package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/integrations"
	"github.com/otal-labs/nexul/internal/platform/config"
	"github.com/otal-labs/nexul/internal/platform/eventbus/inprocess"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/tenancy"
)

// readOnlyRoutes are the non-GET routes that only read, so they write no audit row; every other non-GET route does.
var readOnlyRoutes = []string{
	"POST /api/auth/bootstrap/verify",
	"POST /api/auth/passkeys/login/start",
	"POST /api/auth/passkeys/start",
	"POST /api/automation-hosts/self/logs",
	"POST /api/browser-reports",
	"POST /api/connectors/{id}/manual/verify",
	"POST /api/connectors/{id}/private-key/verify",
	"POST /api/dns/tunnels/{tunnelID}/verify",
	"POST /api/dns/verify",
	"POST /api/instance/audit/stream/test",
	"POST /api/instance/backups/settings/verify",
	"POST /api/instance/speech-service/test",
	"POST /api/instance/sso/verify",
	"POST /api/instance/saml/verify",
	"POST /api/invitations/preview",
	"POST /api/logs",
	"POST /api/machines/{id}/discover",
	"POST /api/mentions/resolve",
	"POST /api/repositories/scan",
	"POST /api/tickets/dev-status",
	"POST /api/tickets/labels/colors",
	"POST /api/voice/{conversationID}/listen",
}

// newRouter wires the server the way serve does, over a fresh database, and returns its real handler.
func newRouter(t *testing.T) (http.Handler, *storage.Store, *coreServices) {
	t.Helper()
	return routerOver(t, migrated.DB(t))
}

// routerOver is newRouter over db, for a test that writes rows no use-case writes yet.
func routerOver(t *testing.T, db *sql.DB) (http.Handler, *storage.Store, *coreServices) {
	t.Helper()
	return routerWith(t, db, func(*config.Config) {})
}

// routerWith is routerOver with the config adjusted first, for a test of a setting.
func routerWith(t *testing.T, db *sql.DB, adjust func(*config.Config)) (http.Handler, *storage.Store, *coreServices) {
	t.Helper()
	return routerUntil(t.Context(), t, db, slog.New(slog.DiscardHandler), adjust)
}

// routerUntil is routerWith that logs to logger and whose background loops and event handling end with ctx.
func routerUntil(ctx context.Context, t *testing.T, db *sql.DB, logger *slog.Logger, adjust func(*config.Config)) (http.Handler, *storage.Store, *coreServices) {
	t.Helper()
	key := []byte("0123456789abcdef0123456789abcdef")
	store := storage.New(db, key)
	bus := inprocess.New(inprocess.Options{Logger: logger, DedupeStore: store.ProcessedEvents, DeadLetterStore: store.DeadLetters})
	t.Cleanup(func() { _ = bus.Close() }) //nolint:errcheck // a close error says nothing about what the test checks
	cfg := &config.Config{DBPath: filepath.Join(t.TempDir(), "nexul.db"), HTTPAddr: "127.0.0.1:0", AuthSecret: string(key)}
	adjust(cfg)
	svc := wireCoreServices(cfg, store, key, bus, logger)
	wireDomainEventSubscriptions(ctx, bus, svc)
	wireIntegrationFanout(ctx, bus, store, svc, logger)
	wsHandler, runnerSvc, runnerHTTP, automationsDialin := startBackgroundWorkers(ctx, cfg, store, bus, svc, logger, nil)
	svc.deploySvc.SetMachineLookup(deployMachineLookupAdapter{runner: runnerSvc, machines: store.Machines})
	svc.deploySvc.SetMachineDiscoverer(deployMachineDiscovererAdapter{runner: runnerSvc})
	liveHub, agentHandler := wireLiveHubAndAgent(ctx, bus, store, svc, logger)
	startOutboxRelay(ctx, store, bus, svc, logger)
	return buildRoutes(cfg, bus, store, svc, wsHandler, runnerSvc, runnerHTTP, automationsDialin, liveHub, agentHandler, logger).Handler, store, svc
}

// signedInOwner makes alice the default workspace's Owner and returns her personal access token.
func signedInOwner(t *testing.T, store *storage.Store, svc *coreServices) (userID, token string) {
	t.Helper()
	ctx := t.Context()
	_, _, err := store.Users.UpsertUser(ctx, &auth.Identity{UserID: "u-alice", Provider: auth.ProviderGitHub, ProviderUserID: "alice", Login: "alice"})
	require.NoError(t, err)
	now := time.Now()
	require.NoError(t, store.Roles.Create(ctx, &roles.Role{ID: "role-owner", WorkspaceID: "workspace-default", Name: "Owner", IsOwnerRole: true, CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, store.WorkspaceMembers.AddMember(ctx, &tenancy.Member{UserID: "u-alice", WorkspaceID: "workspace-default", RoleID: "role-owner", CreatedAt: now}))
	raw, _, err := svc.authSvc.MintPAT(ctx, "u-alice", "audit test")
	require.NoError(t, err)
	return "u-alice", raw
}

func auditRows(t *testing.T, store *storage.Store) []integrations.AuditEntry {
	t.Helper()
	rows, err := store.Audit.List(t.Context(), 100)
	require.NoError(t, err)
	return rows
}

func callMCP(t *testing.T, h http.Handler, token, method, tool, args string) *httptest.ResponseRecorder {
	t.Helper()
	body := `{"jsonrpc":"2.0","id":1,"method":"` + method + `","params":{"name":"` + tool + `","arguments":` + args + `,"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28",` +
		`"io.modelcontextprotocol/clientInfo":{"name":"test","version":"1"},"io.modelcontextprotocol/clientCapabilities":{}}}}`
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	for name, value := range map[string]string{"Authorization": "Bearer " + token, "Content-Type": "application/json", "Accept": "application/json, text/event-stream",
		"MCP-Protocol-Version": "2026-07-28", "Mcp-Method": method, "Mcp-Name": tool} {
		if value != "" {
			req.Header.Set(name, value)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func callAPI(t *testing.T, h http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// TestAudited_EveryRouteOfTheRouter_IsClassifiedByMethod walks the real route table: a GET is never audited, and a
// non-GET route is audited unless it is one of the read-only routes, each of which must still exist.
func TestAudited_EveryRouteOfTheRouter_IsClassifiedByMethod(t *testing.T) {
	t.Parallel()
	h, _, _ := newRouter(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/openapi.json", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	var doc struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &doc))

	readOnly := map[string]bool{}
	for _, route := range readOnlyRoutes {
		readOnly[route] = true
	}
	wildcard := regexp.MustCompile(`\{[^}]+\}`)
	seen := map[string]bool{}
	for path, ops := range doc.Paths {
		for method := range ops {
			route := strings.ToUpper(method) + " " + path
			seen[route] = true
			req := httptest.NewRequest(strings.ToUpper(method), wildcard.ReplaceAllString(path, "x1"), nil)
			want := req.Method != http.MethodGet && !readOnly[route]
			assert.Equal(t, want, integrations.Audited(req), route)
		}
	}
	require.Greater(t, len(seen), 200, "the route table came from the real router")
	for _, route := range readOnlyRoutes {
		assert.True(t, seen[route], "%s is listed as read-only but the router has no such route", route)
	}
}

func TestAuditLog_ThroughTheRouter_AGetWritesNothingAndAPatchWritesOneRow(t *testing.T) {
	t.Parallel()
	h, store, svc := newRouter(t)
	userID, token := signedInOwner(t, store, svc)

	require.Equal(t, http.StatusOK, callAPI(t, h, http.MethodGet, "/api/auth/me", token, "").Code)
	assert.Empty(t, auditRows(t, store), "a read writes no audit row")

	rec := callAPI(t, h, http.MethodPatch, "/api/workspaces/workspace-default", token, `{"name":"Acme"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rows := auditRows(t, store)
	require.Len(t, rows, 1)
	assert.Equal(t, "user", rows[0].ActorType)
	assert.Equal(t, userID, rows[0].ActorID)
	assert.Equal(t, "PATCH /api/workspaces/workspace-default", rows[0].Action)
}

// callTool sends one stateless tools/call to /mcp, as a 2026-07-28 client would.
func callTool(t *testing.T, h http.Handler, token, tool, args string) string {
	t.Helper()
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + tool + `","arguments":` + args + `,"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28",` +
		`"io.modelcontextprotocol/clientInfo":{"name":"test","version":"1"},"io.modelcontextprotocol/clientCapabilities":{}}}}`
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", "2026-07-28")
	req.Header.Set("Mcp-Method", "tools/call")
	req.Header.Set("Mcp-Name", tool)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NotContains(t, rec.Body.String(), `"isError":true`)
	return rec.Body.String()
}

func TestMCP_ThroughTheRouter_AChangingToolCallIsAuditedAndAReadIsNot(t *testing.T) {
	t.Parallel()
	h, store, svc := newRouter(t)
	userID, token := signedInOwner(t, store, svc)

	callTool(t, h, token, "project_list", `{"workspace_id":"workspace-default"}`)
	assert.Empty(t, auditRows(t, store), "a read-only tool writes no audit row")

	callTool(t, h, token, "ticket_create", `{"project_id":"project-general","title":"Login times out"}`)
	rows := auditRows(t, store)
	require.Len(t, rows, 1)
	assert.Equal(t, "user", rows[0].ActorType)
	assert.Equal(t, userID, rows[0].ActorID)
	assert.Empty(t, rows[0].TokenID, "a personal access token acts as its user, as on the HTTP gateway")
	assert.Equal(t, "mcp ticket_create", rows[0].Action)
}

// TestAuditLog_ThroughTheRouter_EachRowSaysHowTheChangeCameIn makes the same change with each credential a person has:
// the row names the device session, the token, the paired computer, the play run and the computer it ran on, or an MCP
// client's sign-in grant, and never the credential itself.
func TestAuditLog_ThroughTheRouter_EachRowSaysHowTheChangeCameIn(t *testing.T) {
	t.Parallel()
	h, store, svc := newRouter(t)
	userID, plain := signedInOwner(t, store, svc)
	ctx := t.Context()
	session, err := svc.authSvc.CreateSession(ctx, userID)
	require.NoError(t, err)
	computer, _, err := svc.authSvc.MintComputerPAT(ctx, userID, "comp-build", "Build box")
	require.NoError(t, err)
	run, _, err := svc.authSvc.MintRunPAT(identity.WithTrail(ctx, "trail-42"), userID, "Run on Build box", "comp-build", time.Now().Add(time.Hour), "")
	require.NoError(t, err)
	chat, _, err := svc.authSvc.MintRunPAT(ctx, userID, "Run on Build box", "comp-build", time.Now().Add(time.Hour), "")
	require.NoError(t, err)
	_, grant, _ := signIn(t, h, svc, userID)

	credentials := []string{session, plain, computer, run, chat, grant}
	for _, token := range credentials {
		callTool(t, h, token, "ticket_create", `{"project_id":"project-general","title":"Login times out"}`)
	}

	rec := callAPI(t, h, http.MethodGet, "/api/audit", session, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	for _, token := range credentials {
		assert.NotContains(t, rec.Body.String(), token, "no credential enters a row")
	}
	type row struct {
		Action        string `json:"action"`
		Via           string `json:"via"`
		ViaComputerID string `json:"via_computer_id"`
		ViaTrailID    string `json:"via_trail_id"`
	}
	var got []row
	for _, r := range decodeBody[struct {
		Audit []row `json:"audit"`
	}](t, rec).Audit {
		if r.Action == "mcp ticket_create" {
			r.Action = ""
			got = append(got, r)
		}
	}
	assert.Equal(t, []row{
		{Via: "grant"},
		{Via: "run", ViaComputerID: "comp-build"},
		{Via: "run", ViaComputerID: "comp-build", ViaTrailID: "trail-42"},
		{Via: "computer", ViaComputerID: "comp-build"},
		{Via: "token"},
		{Via: "session"},
	}, got, "newest first: a sign-in grant, a chat turn's own token, a play run's, the computer's, a plain token, the browser")
}
