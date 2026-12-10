package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/mail"
)

// endlessJSON is a JSON object whose one string never ends, counting what a handler read of it; it gives up at stop so
// a route with no cap still ends the test.
type endlessJSON struct {
	read, stop int64
}

func (b *endlessJSON) Read(p []byte) (int, error) {
	if b.read >= b.stop {
		return 0, io.EOF
	}
	n := copy(p, `{"token":"`[min(b.read, 10):])
	for i := n; i < len(p); i++ {
		p[i] = 'a'
	}
	b.read += int64(len(p))
	return len(p), nil
}

func (*endlessJSON) Close() error { return nil }

// A stranger who sends a body that never ends is read up to the route's cap and no further: every route the router
// serves without a session, and one signed-in route for the JSON decoder's own ceiling.
func TestRoutes_ReadNoMoreOfABodyThanTheirCap(t *testing.T) {
	t.Parallel()
	h, store, svc := newRouter(t)
	_, pat := signedInOwner(t, store, svc)
	const uncapped = 64 << 20
	// The routes that take more than a code or a token, each with the cap it sets itself.
	larger := map[string]int64{
		"POST /api/inbound-email":         mail.MaxInbound,
		"POST /api/{number}/envelope/{$}": 1 << 20,
		"POST /hooks/github":              25 << 20,
		"POST /hooks/livekit":             1 << 20,
		"POST /auth/saml/acs":             1<<20 + 64<<10,
		"POST /api/docs (signed in)":      httpx.MaxJSONBody,
		"POST /api/ci-reports":            10 << 20,
		"POST /api/browser-reports":       256 << 10,
		"POST /pub/intake/{site}":         6<<20 + 64<<10,
	}
	routes := httpx.RoutesOf(h)
	assert.NotEmpty(t, routes, "the router lists its sessionless API routes")
	for _, path := range []string{"/hooks/github", "/hooks/livekit", "/auth/callback", "/auth/saml/acs", "/oauth/register", "/oauth/token", "/pub/{site}/mcp", "/pub/feedback/{site}", "/pub/intake/{site}"} {
		routes = append(routes, httpx.Route{Method: http.MethodPost, Path: path})
	}
	send := func(name string, route httpx.Route, token string) {
		body := &endlessJSON{stop: uncapped}
		r := httptest.NewRequest(route.Method, pathParam.ReplaceAllString(strings.TrimSuffix(route.Path, "{$}"), "x"), body)
		r.Header.Set("Content-Type", "application/json")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		h.ServeHTTP(httptest.NewRecorder(), r)
		limit, ok := larger[name]
		if !ok {
			limit = httpx.StrangerBody
		}
		// A capped reader reads one byte past its cap to learn the body is larger.
		assert.LessOrEqual(t, body.read, limit+1, "%s read %d bytes of a body that never ends", name, body.read)
	}
	for _, route := range routes {
		send(route.Method+" "+route.Path, route, "")
	}
	send("POST /api/docs (signed in)", httpx.Route{Method: http.MethodPost, Path: "/api/docs"}, pat)
}
