package main

import (
	"bufio"
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"testing/fstest"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/config"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/server/webui"
)

// newLogsMux mirrors buildRoutes' tail: the logs proxy, then the web UI catch-all.
func newLogsMux(t *testing.T, upstream string) *httptest.Server {
	t.Helper()
	var target *url.URL
	if upstream != "" {
		u, err := url.Parse(upstream)
		require.NoError(t, err)
		target = u
	}
	mux := httpx.NewServeMux()
	mountLogsProxy(mux, target, slog.New(slog.DiscardHandler))
	mux.Handle("/", webui.Handler(fstest.MapFS{"index.html": {Data: []byte("<html>spa</html>")}}))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestLogsProxy_ForwardsPathAndQueryUnchanged(t *testing.T) {
	t.Parallel()
	var gotURI, gotHost string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotURI, gotHost = r.RequestURI, r.Host
		_, _ = io.WriteString(w, "ok") //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	}))
	t.Cleanup(upstream.Close)
	srv := newLogsMux(t, upstream.URL)

	resp, err := http.Get(srv.URL + "/openobserve/api/default/_search?type=logs&q=a%20b")
	require.NoError(t, err)
	t.Cleanup(func() { _ = resp.Body.Close() }) //nolint:errcheck // a close error says nothing about what the test checks

	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, "/openobserve/api/default/_search?type=logs&q=a%20b", gotURI)
	assert.Equal(t, srv.Listener.Addr().String(), gotHost)
}

func TestLogsProxy_StreamsBeforeUpstreamFinishes(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "first\n") //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		w.(http.Flusher).Flush()
		<-release
		_, _ = io.WriteString(w, "second\n") //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	}))
	t.Cleanup(upstream.Close)
	srv := newLogsMux(t, upstream.URL)

	resp, err := http.Get(srv.URL + "/openobserve/stream")
	require.NoError(t, err)
	t.Cleanup(func() { _ = resp.Body.Close() }) //nolint:errcheck // a close error says nothing about what the test checks

	body := bufio.NewReader(resp.Body)
	line, err := body.ReadString('\n')
	require.NoError(t, err)
	assert.Equal(t, "first\n", line)

	close(release)
	line, err = body.ReadString('\n')
	require.NoError(t, err)
	assert.Equal(t, "second\n", line)
}

func TestLogsProxy_UpgradesWebSocket(t *testing.T) {
	t.Parallel()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = c.CloseNow() }() //nolint:errcheck // a close error says nothing about what the test checks
		typ, msg, err := c.Read(r.Context())
		if err != nil {
			return
		}
		_ = c.Write(r.Context(), typ, msg) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	}))
	t.Cleanup(upstream.Close)
	srv := newLogsMux(t, upstream.URL)

	c, _, err := websocket.Dial(t.Context(), "ws"+srv.URL[len("http"):]+"/openobserve/ws", nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.CloseNow() }) //nolint:errcheck // a close error says nothing about what the test checks
	require.NoError(t, c.Write(t.Context(), websocket.MessageText, []byte("ping")))
	_, msg, err := c.Read(t.Context())
	require.NoError(t, err)
	assert.Equal(t, "ping", string(msg))
}

func TestLogsProxy_UpstreamDown_Returns502(t *testing.T) {
	t.Parallel()
	upstream := httptest.NewServer(http.NotFoundHandler())
	down := upstream.URL
	upstream.Close()
	srv := newLogsMux(t, down)

	resp, err := http.Get(srv.URL + "/openobserve/web/")
	require.NoError(t, err)
	t.Cleanup(func() { _ = resp.Body.Close() }) //nolint:errcheck // a close error says nothing about what the test checks
	assert.Equal(t, http.StatusBadGateway, resp.StatusCode)
}

func TestLogsProxy_Unset_NoRouteAndNoSPAFallback(t *testing.T) {
	t.Parallel()
	srv := newLogsMux(t, "")

	spa, err := http.Get(srv.URL + "/tickets")
	require.NoError(t, err)
	_ = spa.Body.Close() //nolint:errcheck // a close error says nothing about what the test checks
	require.Equal(t, http.StatusOK, spa.StatusCode, "the SPA fallback answers other paths")

	for _, path := range []string{"/openobserve", "/openobserve/web/"} {
		resp, err := http.Get(srv.URL + path)
		require.NoError(t, err)
		_ = resp.Body.Close() //nolint:errcheck // a close error says nothing about what the test checks
		assert.Equal(t, http.StatusNotFound, resp.StatusCode, path)
	}
}

// writerFunc is a log's sink.
type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(b []byte) (int, error) { return f(b) }

// A line for each request to the log store would be written into the store that request read.
func TestRouter_TheProbeTheLogStoreAndTheAppsFilesWriteNoLine(t *testing.T) {
	t.Parallel()
	store := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer store.Close()
	target, err := url.Parse(store.URL)
	require.NoError(t, err)
	var lines atomic.Int64
	logger := slog.New(slog.NewTextHandler(writerFunc(func(b []byte) (int, error) {
		if bytes.Contains(b, []byte(`msg="http request"`)) {
			lines.Add(1)
		}
		return len(b), nil
	}), nil))
	h, _, _ := routerUntil(t.Context(), t, migrated.DB(t), logger, func(c *config.Config) { c.LogsURL = target })
	// One request in ten is sampled, so none of a route's 200 is written once in a billion runs.
	ask := func(path string) {
		for range 200 {
			h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
		}
	}
	for _, path := range []string{"/readyz", "/", "/assets/index.js", "/openobserve/web/", "/openobserve/api/default/_search"} {
		ask(path)
		assert.Zero(t, lines.Load(), path)
	}
	ask("/api/about")
	assert.Positive(t, lines.Load())
}
