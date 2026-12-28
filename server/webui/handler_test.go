package webui

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newAssets() fs.FS {
	return fstest.MapFS{
		"index.html":         {Data: []byte("<html>root</html>")},
		"assets/app.js":      {Data: []byte("console.log(1)")},
		"assets/inter.woff2": {Data: []byte("font")},
	}
}

func TestHandler_NoEmbed_Returns404(t *testing.T) {
	h := Handler(nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("code = %d, want 404", rec.Code)
	}
}

func TestHandler_ReservedPrefix_Returns404(t *testing.T) {
	tests := []struct {
		name string
		path string
	}{
		{"api", "/api"},
		{"ws", "/ws"},
		{"mcp", "/mcp"},
		{"auth", "/auth"},
		{"hooks", "/hooks"},
		{"openobserve", "/openobserve"},
		{"a path below one", "/api/gone"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := Handler(newAssets())
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tt.path, nil))
			if rec.Code != http.StatusNotFound {
				t.Fatalf("path %q: code = %d, want 404", tt.path, rec.Code)
			}
		})
	}
}

// A workspace's address may begin like a reserved path, as "API Team" does, and its pages are the app's.
func TestHandler_AWorkspaceNamedLikeAReservedPath_ServesTheApp(t *testing.T) {
	h := Handler(newAssets())
	for _, path := range []string{"/api-team/board", "/auth-platform", "/hooks-lab/docs/d-1", "/wsg", "/mcps"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		assert.Equal(t, http.StatusOK, rec.Code, path)
		assert.Contains(t, rec.Body.String(), "root", path)
	}
}

func TestHandler_CacheHeaders(t *testing.T) {
	tests := []struct {
		name string
		path string
		want string
	}{
		{"fingerprinted asset is cached for a year", "/assets/app.js", "public, max-age=31536000, immutable"},
		{"index is revalidated on every load", "/", "no-cache"},
		{"client route serves the revalidated index", "/docs/guide", "no-cache"},
		{"the page an outside MCP server sends a person back to is the app's", "/login/mcp-server", "no-cache"},
		{"index by name serves the revalidated index", "/index.html", "no-cache"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			Handler(newAssets()).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tt.path, nil))
			require.Equal(t, http.StatusOK, rec.Code)
			assert.Equal(t, tt.want, rec.Header().Get("Cache-Control"))
		})
	}
}

func TestHandler_Page_AsksForCrashReportsWithCallStacks(t *testing.T) {
	plain := Handler(newAssets())
	transformed := Handler(newAssets(), func(_ context.Context, index []byte) []byte { return bytes.ToUpper(index) })
	for name, h := range map[string]http.Handler{"plain": plain, "transformed": transformed} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/docs/guide", nil))
		assert.Equal(t, "include-js-call-stacks-in-crash-reports", rec.Header().Get("Document-Policy"), name)
		assert.Equal(t, `crash-reporting="/api/browser-reports", policy="/api/browser-reports"`, rec.Header().Get("Reporting-Endpoints"), name)
	}
}

func TestHandler_Font_IsReadableFromAnOpaqueOrigin(t *testing.T) {
	h := Handler(newAssets())
	tests := []struct {
		path string
		want string
	}{
		{"/assets/inter.woff2", "*"},
		{"/assets/app.js", ""},
	}
	for _, tt := range tests {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tt.path, nil))
		assert.Equal(t, tt.want, rec.Header().Get("Access-Control-Allow-Origin"), tt.path)
	}
}

func TestHandler_Transform_RewritesTheIndexTheSPAFallsBackTo(t *testing.T) {
	upper := func(_ context.Context, index []byte) []byte { return bytes.ToUpper(index) }
	h := Handler(newAssets(), upper)

	for _, path := range []string{"/", "/board/abc"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, http.StatusOK, rec.Code, path)
		assert.Equal(t, "<HTML>ROOT</HTML>", rec.Body.String(), path)
		assert.Equal(t, "no-cache", rec.Header().Get("Cache-Control"))
		assert.Contains(t, rec.Header().Get("Content-Type"), "text/html")
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/assets/app.js", nil))
	assert.Equal(t, "console.log(1)", rec.Body.String(), "a real file is served as it is")

	rec = httptest.NewRecorder()
	Handler(newAssets(), func(_ context.Context, index []byte) []byte { return index }).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	assert.Equal(t, "<html>root</html>", rec.Body.String(), "a transform that changes nothing leaves the file server's answer")
}

// The app's page allows its own script files and the index's one inline script by its hash, and nothing else: no
// inline script, no eval, no framing by another site. A branded index, which adds a style and a data block, answers
// with the same policy.
func TestHandler_Page_AllowsOnlyItsOwnScripts(t *testing.T) {
	boot := `document.documentElement.classList.add("dark")`
	assets := fstest.MapFS{"index.html": {Data: []byte(`<html><head><script>` + boot + `</script></head><script type="module" src="/assets/app.js"></script></html>`)}}
	sum := sha256.Sum256([]byte(boot))
	branded := func(_ context.Context, index []byte) []byte {
		return bytes.Replace(index, []byte("</head>"), []byte(`<style>:root{}</style><script id="branding-data" type="application/json">{}</script></head>`), 1)
	}
	for name, h := range map[string]http.Handler{"plain": Handler(assets), "branded": Handler(assets, branded)} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/acme/board", nil))
		policy := rec.Header().Get("Content-Security-Policy")
		var scripts string
		for part := range strings.SplitSeq(policy, "; ") {
			if strings.HasPrefix(part, "script-src ") {
				scripts = part
			}
		}
		assert.Equal(t, "script-src 'self' https://challenges.cloudflare.com 'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'", scripts, name)
		assert.Contains(t, policy, "default-src 'self'", name)
		assert.Contains(t, policy, "object-src 'none'", name)
		assert.Contains(t, policy, "frame-ancestors 'none'", name)
		assert.Contains(t, policy, "report-to policy", name)
	}
}

// A doc's HTML page runs in a file of its own that is sealed whoever opens it and framed only by the app, with no
// source list of the app's; the app's other files carry no policy.
func TestHandler_FramePage_AnswersWithItsOwnPolicy(t *testing.T) {
	assets := fstest.MapFS{
		"index.html":           {Data: []byte("<html>root</html>")},
		"html-page-frame.html": {Data: []byte("<script>1</script>")},
		"assets/app.js":        {Data: []byte("console.log(1)")},
	}
	h := Handler(assets)
	get := func(path string) http.Header {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, http.StatusOK, rec.Code, path)
		return rec.Header()
	}
	assert.Equal(t, "sandbox allow-scripts; frame-ancestors 'self'", get("/html-page-frame.html").Get("Content-Security-Policy"))
	assert.Empty(t, get("/assets/app.js").Get("Content-Security-Policy"))
}
