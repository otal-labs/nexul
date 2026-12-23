package outbound

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/netguard"
	"github.com/otal-labs/nexul/internal/toolservers"
)

var private = New(netguard.Outbound(func() bool { return true }), slog.Default())

// served runs h until the test ends.
func served(t *testing.T, h http.Handler) string {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(func() {
		srv.CloseClientConnections()
		srv.Close()
	})
	return srv.URL + "/mcp"
}

// mcpServer answers over an event stream, as most servers do, or as one JSON body.
func mcpServer(t *testing.T, json bool, seen *atomic.Value) http.Handler {
	t.Helper()
	srv := sdk.NewServer(&sdk.Implementation{Name: "fake", Version: "1"}, nil)
	schema := map[string]any{"type": "object"}
	text := func(s string) sdk.ToolHandler {
		return func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: s}, &sdk.AudioContent{MIMEType: "audio/wav", Data: []byte("x")}, &sdk.ImageContent{MIMEType: "image/png", Data: []byte("png")}}}, nil
		}
	}
	srv.AddTool(&sdk.Tool{Name: "find", Description: "Finds.", InputSchema: schema}, text("three issues"))
	srv.AddTool(&sdk.Tool{Name: "flood", Description: "Floods.", InputSchema: schema}, text(strings.Repeat("x", maxBody+1)))
	srv.AddTool(&sdk.Tool{Name: "hang", Description: "Hangs.", InputSchema: schema}, func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		<-t.Context().Done() // cancelled before the test's server is closed
		return nil, errors.New("released")
	})
	h := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, &sdk.StreamableHTTPOptions{JSONResponse: json, PropagateRequestCancellation: true})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if seen != nil {
			seen.Store(r.Header.Get("Authorization"))
		}
		h.ServeHTTP(w, r)
	})
}

func TestSession_ListsAndCallsWithTheKeyStreamedOrNot(t *testing.T) {
	for name, json := range map[string]bool{"streamed": false, "json": true} {
		t.Run(name, func(t *testing.T) {
			var seen atomic.Value
			s, err := private.Dial(t.Context(), toolservers.Target{URL: served(t, mcpServer(t, json, &seen)), Header: "Authorization", Value: "Bearer k-1"})
			require.NoError(t, err)
			defer s.Close()
			tools, err := s.Tools(t.Context())
			require.NoError(t, err)
			require.Len(t, tools, 3)
			assert.JSONEq(t, `{"type":"object"}`, string(tools[0].InputSchema))
			got, err := s.Call(t.Context(), "find", []byte(`{}`))
			require.NoError(t, err)
			assert.Equal(t, "three issues\n[left out: content that is not text or an image]", got.Text)
			assert.Len(t, got.Images, 1)
			assert.Equal(t, "Bearer k-1", seen.Load())

			got, err = s.Call(t.Context(), "nothing", []byte(`{}`))
			require.NoError(t, err)
			assert.True(t, got.IsError, "its own error is an answer")
		})
	}
}

func TestSession_AHangingOrFloodingServerEndsTheCall(t *testing.T) {
	for tool, want := range map[string]struct {
		why    string
		within time.Duration
	}{
		"hang": {"did not answer in time", 2 * time.Second},
		// Read up to its limit, which takes a busy machine longer than any answer should.
		"flood": {"more than Nexul reads", time.Minute},
	} {
		s, err := private.Dial(t.Context(), toolservers.Target{URL: served(t, mcpServer(t, false, nil))})
		require.NoError(t, err)
		ctx, cancel := context.WithTimeout(t.Context(), want.within)
		_, err = s.Call(ctx, tool, []byte(`{}`))
		cancel()
		s.Close()
		require.ErrorContains(t, err, want.why, tool)
	}
}

func TestDial_WhatAServerDoesWrongIsSaidWithoutItsAddress(t *testing.T) {
	var stolen atomic.Int32
	elsewhere := served(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { stolen.Add(1) }))
	status := func(code int) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "secret-detail", code) })
	}
	says := func(contentType, body string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", contentType)
			fmt.Fprint(w, body) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		})
	}
	for why, h := range map[string]http.Handler{
		"refused the key or sign-in (HTTP 401)": status(401),
		"answered with HTTP 500":                status(500),
		"redirects to another address":          http.RedirectHandler(elsewhere, http.StatusTemporaryRedirect),
		"did not answer as an MCP server":       says("text/html", "<html>hello</html>"),
		"did not answer as an MCP server ":      says("application/json", `{"jsonrpc":"2.0","id":99}`),
	} {
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		_, err := private.Dial(ctx, toolservers.Target{URL: served(t, h), Header: "X-Api-Key", Value: "k-1"})
		cancel()
		var failed *toolservers.Failure
		require.ErrorAs(t, err, &failed, why)
		if !strings.HasSuffix(why, " ") {
			assert.Contains(t, failed.Why, why)
		}
		assert.NotContains(t, failed.Why, "127.0.0.1")
		assert.NotContains(t, failed.Why, "secret-detail")
	}
	assert.Zero(t, stolen.Load(), "the key never follows a redirect")
}

func TestRule_ThePrivateNetworkIsTheOwnersAndPlainHTTPStaysOnIt(t *testing.T) {
	addr := func(s string) netip.AddrPort { return netip.MustParseAddrPort(s) }
	closed := New(netguard.Outbound(func() bool { return false }), slog.Default())
	for _, a := range []string{"127.0.0.1:80", "10.0.0.8:80", "169.254.169.254:80"} {
		assert.NotEmpty(t, closed.rule("https")(addr(a)), a)
		assert.NotEmpty(t, closed.rule("http")(addr(a)), a)
	}
	assert.NotEmpty(t, private.rule("https")(addr("169.254.169.254:80")), "metadata, whatever the Owner set")
	assert.NotEmpty(t, private.rule("http")(addr("1.1.1.1:80")), "a key in clear across the internet")
	assert.Empty(t, private.rule("http")(addr("10.0.0.8:80")))
	assert.Empty(t, closed.rule("https")(addr("1.1.1.1:443")))

	_, err := closed.Dial(t.Context(), toolservers.Target{URL: served(t, mcpServer(t, true, nil))})
	require.ErrorContains(t, err, "private network")
}

// A list in pages of seven megabytes each stays under the limit page by page, and would fill the server's memory.
func TestTools_AListWithoutEndStopsAtTheSessionsBudget(t *testing.T) {
	var sent atomic.Int64
	page := strings.Repeat("x", 7<<20)
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if req.Method != "tools/list" {
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2025-06-18","capabilities":{"tools":{}},"serverInfo":{"name":"fake","version":"1"}}}`, req.ID) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
			return
		}
		n := sent.Add(1)
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"tools":[{"name":"t%d","description":%q,"inputSchema":{"type":"object"}}],"nextCursor":"%d"}}`, req.ID, n, page, n) //nolint:errcheck // as above
	})
	s, err := private.Dial(t.Context(), toolservers.Target{URL: served(t, h)})
	require.NoError(t, err)
	defer s.Close()
	_, err = s.Tools(t.Context())
	require.ErrorContains(t, err, "more than Nexul reads")
	assert.EqualValues(t, 2, sent.Load(), "the second page crosses the limit, and no third is asked for")
	assert.Zero(t, s.(*session).wire.left, "nothing past the budget was kept")
}

// Bytes alone do not bound what a list costs: small values take many times their size once decoded.
func TestTools_AListOfSmallValuesStopsAtTheirCount(t *testing.T) {
	body := `{"jsonrpc":"2.0","id":%s,"result":{"tools":[{"name":"t","inputSchema":{"type":"object","enum":[` + strings.Repeat("{},", maxValues) + `{}]}}]}}`
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if req.Method == "tools/list" {
			fmt.Fprintf(w, body, req.ID) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
			return
		}
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2025-06-18","capabilities":{"tools":{}},"serverInfo":{"name":"fake","version":"1"}}}`, req.ID) //nolint:errcheck // as above
	})
	require.Less(t, len(body), maxBody/8)
	s, err := private.Dial(t.Context(), toolservers.Target{URL: served(t, h)})
	require.NoError(t, err)
	defer s.Close()
	_, err = s.Tools(t.Context())
	require.ErrorContains(t, err, "more than Nexul reads")
	assert.Negative(t, s.(*session).wire.values)
}
