package toolservers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/otal-labs/nexul/internal/platform/identity"
)

var alice = identity.Actor{ID: "u-alice", Session: true}

func send(t *testing.T, f *fixture, who identity.Actor, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	r := httptest.NewRequestWithContext(identity.WithActor(t.Context(), who), method, path, strings.NewReader(body))
	NewHandler(f.Service).Routes().ServeHTTP(w, r)
	return w
}

// writes are the routes that change something, each with a body it takes and what it answers.
var writes = []struct {
	method, path, body string
	status             int
}{
	{http.MethodPost, "/api/workspaces/w-1/mcp-servers", `{"name":"docs","url":"https://docs.example.com/mcp"}`, http.StatusCreated},
	{http.MethodPatch, "/api/mcp-servers/s-1", `{"enabled":false}`, http.StatusOK},
	{http.MethodPost, "/api/mcp-servers/s-1/check", ``, http.StatusOK},
	{http.MethodPut, "/api/mcp-servers/s-1/tools", `{"tools":[]}`, http.StatusOK},
	{http.MethodPut, "/api/workspaces/w-1/mcp-servers/plays/p-1", `{"server_ids":["s-1"]}`, http.StatusOK},
	{http.MethodPost, "/api/mcp-servers/s-2/sign-in", `{}`, http.StatusOK},
	{http.MethodPost, "/api/mcp-servers/sign-in", `{"state":"st-1","code":"c"}`, http.StatusOK},
	{http.MethodDelete, "/api/mcp-servers/s-1", ``, http.StatusNoContent},
}

func handled(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t, ready(t, "s-1", "sentry"), ready(t, "s-2", "linear", func(s *Server) { s.SignIn = &SignIn{} }))
	f.far.signIn = func(SignIn) (PendingSignIn, error) {
		return &pending{url: "https://auth.example.com/?state=st-1", grant: Grant{Access: "handler-test-access"}, offers: f.far.offers}, nil
	}
	return f
}

func TestHandler_AWriteIsAPersonsOnTheirOwnDeviceAlone(t *testing.T) {
	t.Parallel()
	for name, who := range map[string]identity.Actor{
		"a personal token":          {ID: "u-alice"},
		"an agent's sign-in":        {ID: "u-alice", Session: true, Grant: "g-1"},
		"a call over MCP":           {ID: "u-alice", Session: true, MCP: true},
		"viewing as someone":        {ID: "u-alice", Session: true, Viewer: &identity.ViewerRef{}},
		"a token of a few projects": {ID: "u-alice", Session: true, Projects: []string{"pr-1"}},
	} {
		f := handled(t)
		for _, req := range writes {
			w := send(t, f, who, req.method, req.path, req.body)
			assert.Equal(t, http.StatusForbidden, w.Code, "%s: %s %s", name, req.method, req.path)
		}
		assert.Empty(t, f.repo.events, name)
		assert.Empty(t, f.far.dialled, name)
	}
}

func TestHandler_AnswersEachRoute(t *testing.T) {
	t.Parallel()
	f := handled(t)
	w := send(t, f, identity.Actor{ID: "u-alice"}, http.MethodGet, "/api/workspaces/w-1/mcp-servers", "")
	assert.Equal(t, http.StatusOK, w.Code, "a token may read")
	assert.Contains(t, w.Body.String(), `"can_manage":true`)
	for _, req := range writes {
		if req.body != "" {
			w := send(t, f, alice, req.method, req.path, `{"`)
			assert.Equal(t, http.StatusBadRequest, w.Code, "%s %s with half a body", req.method, req.path)
		}
		w := send(t, f, alice, req.method, req.path, req.body)
		assert.Equal(t, req.status, w.Code, "%s %s: %s", req.method, req.path, w.Body)
		assert.NotContains(t, w.Body.String(), "handler-test-access")
	}
	assert.NotContains(t, f.repo.servers, "s-1")
}
