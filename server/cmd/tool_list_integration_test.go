package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/tenancy"
)

func toolList(t *testing.T, h http.Handler, token string) string {
	t.Helper()
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28",` +
		`"io.modelcontextprotocol/clientInfo":{"name":"test","version":"1"},"io.modelcontextprotocol/clientCapabilities":{}}}}`
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", "2026-07-28")
	req.Header.Set("Mcp-Method", "tools/list")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	return rec.Body.String()
}

// The server keeps its answer to tools/list, so one that has served everybody is asked again after each change of access
// and compared with one that has just started.
func TestToolList_AfterARoleOrATokensLimitsChange_IsWhatANewServerAnswers(t *testing.T) {
	t.Parallel()
	db := migrated.DB(t)
	h, store, svc := routerOver(t, db)
	owner, plain := signedInOwner(t, store, svc)
	session, err := svc.authSvc.CreateSession(t.Context(), owner)
	require.NoError(t, err)
	limited, pat, err := svc.authSvc.MintPAT(t.Context(), owner, "Laptop agent")
	require.NoError(t, err)
	runToken := func() string {
		run, _, err := svc.authSvc.MintRunPAT(t.Context(), owner, "run", "", time.Now().Add(time.Hour), mcptool.ToolsetTicketsDocs)
		require.NoError(t, err)
		return run
	}
	tokens := map[string]string{"plain": plain, "limited": limited, "run": runToken()}
	for name, token := range tokens {
		assert.Contains(t, toolList(t, h, token), `"ticket_get"`, name)
	}
	assert.NotContains(t, toolList(t, h, tokens["run"]), `"stack_deploy"`)

	limit := func(body string) func() {
		return func() {
			rec := callAPI(t, h, http.MethodPatch, "/api/auth/tokens/"+pat.ID, session, body)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		}
	}
	project := toolJSON(t, h, plain, "project_create", `{"workspace_id":"workspace-default","name":"Alpha","prefix":"ALP"}`)["id"].(string)
	changes := []struct {
		name string
		make func()
	}{
		{"a tool to ask before", limit(`{"ask_tools":["project_create"]}`)},
		{"a token held to one project", limit(`{"project_ids":["` + project + `"]}`)},
		{"a role with no permissions", func() {
			now := time.Now()
			_, _, err := store.Users.UpsertUser(t.Context(), &auth.Identity{UserID: "u-bob", Provider: auth.ProviderGitHub, ProviderUserID: "bob", Login: "bob"})
			require.NoError(t, err)
			require.NoError(t, store.WorkspaceMembers.AddMember(t.Context(), &tenancy.Member{UserID: "u-bob", WorkspaceID: "workspace-default", RoleID: "role-owner", CreatedAt: now}))
			require.NoError(t, store.Roles.Create(t.Context(), &roles.Role{ID: "role-guest", WorkspaceID: "workspace-default", Name: "Guest", CreatedAt: now, UpdatedAt: now}))
			require.NoError(t, store.WorkspaceMembers.ChangeRoles(t.Context(), "workspace-default", owner, []string{"role-guest"}, []string{"role-owner"}))
		}},
	}
	for _, change := range changes {
		change.make()
		started, _, _ := routerOver(t, db)
		// A server that starts ends the tokens of the runs before it.
		tokens["run"] = runToken()
		for name, token := range tokens {
			assert.Equal(t, toolList(t, started, token), toolList(t, h, token), "%s, after %s", name, change.name)
		}
	}
}
