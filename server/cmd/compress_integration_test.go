package main

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The API and the MCP server gzip what they answer themselves: no proxy may do it for an MCP answer, which says
// no-transform, and not every instance has one.
func TestRouter_PacksTheAnswersOfTheAPIAndOfMCP(t *testing.T) {
	t.Parallel()
	h, store, svc := newRouter(t)
	_, pat := signedInOwner(t, store, svc)
	requests := map[string]func() *http.Request{
		"api": func() *http.Request {
			return httptest.NewRequest(http.MethodGet, "/api/workspaces/"+wsDefault+"/plays", nil)
		},
		"mcp": func() *http.Request {
			r := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Accept", "application/json, text/event-stream")
			r.Header.Set("MCP-Protocol-Version", "2025-06-18")
			return r
		},
	}
	for name, request := range requests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			send := func(encoding string) *httptest.ResponseRecorder {
				r := request()
				r.Header.Set("Authorization", "Bearer "+pat)
				r.Header.Set("Accept-Encoding", encoding)
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, r)
				require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
				return rec
			}
			plain, packed := send("identity"), send("gzip")
			assert.Empty(t, plain.Header().Get("Content-Encoding"))
			require.Equal(t, "gzip", packed.Header().Get("Content-Encoding"))
			assert.NotContains(t, packed.Header().Get("Cache-Control"), "no-transform", "a proxy may unpack it for a client that takes no gzip")
			assert.Less(t, packed.Body.Len()*2, plain.Body.Len(), "under half the size")
			zr, err := gzip.NewReader(packed.Body)
			require.NoError(t, err)
			got, err := io.ReadAll(zr)
			require.NoError(t, err)
			assert.JSONEq(t, plain.Body.String(), string(got))
		})
	}
}
