package mcp

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/version"
)

// listTools posts one tools/list as actor and returns the whole answer: status, content type and body.
func listTools(h http.Handler, actor identity.Actor, revision, id, cursor string) string {
	meta := ""
	if revision == revisions[0] {
		meta = `,"_meta":{"io.modelcontextprotocol/protocolVersion":"` + revision + `","io.modelcontextprotocol/clientInfo":{"name":"test","version":"1"},"io.modelcontextprotocol/clientCapabilities":{}}`
	}
	body := `{"jsonrpc":"2.0","id":` + id + `,"method":"tools/list","params":{"cursor":"` + cursor + `"` + meta + `}}`
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", revision)
	req.Header.Set("Mcp-Method", "tools/list")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req.WithContext(identity.WithActor(req.Context(), actor)))
	return fmt.Sprintf("%d %s\n%s", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
}

// freshList serves tools as the SDK alone does, encoding each of them on every request.
func freshList(tools []mcptool.Tool, pageSize int) http.Handler {
	srv := sdk.NewServer(&sdk.Implementation{Name: "nexul", Title: "Nexul", Version: version.Version},
		&sdk.ServerOptions{Capabilities: &sdk.ServerCapabilities{Tools: &sdk.ToolCapabilities{}}, SetCacheable: setCacheable, PageSize: pageSize})
	for _, t := range tools {
		srv.AddTool(sdkTool(t), nil)
	}
	return sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, &sdk.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
}

// freshLists is a fresh server for each toolset a caller can be held to, one nobody knows included.
func freshLists(tools []mcptool.Tool) map[string]http.Handler {
	lists := map[string]http.Handler{"": freshList(tools, 0), "made_up": freshList(nil, 0)}
	for _, toolset := range mcptool.Toolsets {
		var allowed []mcptool.Tool
		for _, tool := range tools {
			if toolset.Allows(tool) {
				allowed = append(allowed, tool)
			}
		}
		lists[string(toolset)] = freshList(allowed, 0)
	}
	return lists
}

func TestToolList_EveryToolNexulHas_IsByteForByteAFreshOne(t *testing.T) {
	tools := surface()
	kept := server{tools: tools}.handler(nil)
	for toolset, fresh := range freshLists(tools) {
		actor := identity.Actor{ID: "alice", Toolset: toolset}
		assert.True(t, listTools(kept, actor, revisions[0], "1", "") == listTools(fresh, actor, revisions[0], "1", ""), "toolset %q", toolset)
	}
}

func TestToolList_WhoeverAsksInWhateverOrder_IsByteForByteAFreshOne(t *testing.T) {
	var tools []mcptool.Tool
	for i, tool := range surface() {
		if i%15 == 0 {
			tools = append(tools, tool)
		}
	}
	fresh := freshLists(tools)
	_, after, found := strings.Cut(listTools(freshList(tools, 3), identity.Actor{}, revisions[0], "1", ""), `"nextCursor":"`)
	require.True(t, found, "a short page ends with a cursor")
	midway, _, _ := strings.Cut(after, `"`)

	rapid.Check(t, func(t *rapid.T) {
		kept := server{tools: tools}.handler(nil)
		for range rapid.IntRange(2, 8).Draw(t, "requests") {
			actor := identity.Actor{
				ID:       rapid.SampledFrom([]string{"alice", "bob"}).Draw(t, "caller"),
				Toolset:  rapid.SampledFrom([]string{"", "full", "read_only", "tickets_docs", "made_up"}).Draw(t, "toolset"),
				Projects: rapid.SampledFrom([][]string{nil, {"p-1"}}).Draw(t, "held to"),
				Grant:    rapid.SampledFrom([]string{"", "Some app"}).Draw(t, "grant"),
				Run:      rapid.Bool().Draw(t, "run"),
			}
			revision := rapid.SampledFrom(revisions).Draw(t, "revision")
			id := rapid.SampledFrom([]string{"1", `"a<b"`}).Draw(t, "id")
			cursor := rapid.SampledFrom([]string{"", "", midway, "nonsense"}).Draw(t, "cursor")

			want := listTools(fresh[actor.Toolset], actor, revision, id, cursor)
			if got := listTools(kept, actor, revision, id, cursor); got != want {
				t.Fatalf("the kept list is not the fresh one\nkept:  %.600s\nfresh: %.600s", got, want)
			}
		}
	})
}

// countedKeyword is a schema keyword that counts how often it is encoded.
type countedKeyword struct{ encoded *atomic.Int32 }

func (c countedKeyword) MarshalJSON() ([]byte, error) {
	c.encoded.Add(1)
	return []byte("true"), nil
}

func TestToolList_ManyRequestsAtOnce_EncodeEachSchemaOnce(t *testing.T) {
	var encoded atomic.Int32
	h := server{tools: []mcptool.Tool{{
		Name: "thing_get", InputSchema: &jsonschema.Schema{Type: "object", Extra: map[string]any{"x-counted": countedKeyword{&encoded}}},
	}}}.handler(nil)
	// The first call builds the server, which encodes the schema too; one for a page that isn't there lists nothing.
	listTools(h, identity.Actor{ID: "alice"}, revisions[0], "1", "nonsense")
	encoded.Store(0)

	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			assert.Contains(t, listTools(h, identity.Actor{ID: "alice"}, revisions[0], "1", ""), `"x-counted":true`)
		})
	}
	wg.Wait()

	assert.Equal(t, int32(1), encoded.Load())
}
