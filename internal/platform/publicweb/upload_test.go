package publicweb

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/httpx"
)

// TestWrapUpload_StalledSendersShutNoOtherPublicRoute: bodies that never arrive hold no place of the reads, so another
// public route still answers past the gate's Timeout.
func TestWrapUpload_StalledSendersShutNoOtherPublicRoute(t *testing.T) {
	gate := NewGate()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /up", gate.WrapUpload(1<<20, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
	}))
	mux.HandleFunc("GET /page", gate.Wrap(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	srv := httptest.NewServer(mux)
	defer srv.Close()
	for range Requests {
		c, err := net.Dial("tcp", srv.Listener.Addr().String())
		require.NoError(t, err)
		defer func() { _ = c.Close() }()
		_, err = fmt.Fprintf(c, "POST /up HTTP/1.1\r\nHost: x\r\nContent-Length: 1000\r\n\r\nab")
		require.NoError(t, err)
	}
	time.Sleep(Wait + 500*time.Millisecond)
	res, err := http.Get(srv.URL + "/page")
	require.NoError(t, err)
	_ = res.Body.Close()
	assert.Equal(t, http.StatusOK, res.StatusCode, "a page still answers while four bodies stall")
}

// TestWrapUpload_OneAddressHoldsOnlyItsShareOfTheUploads: one address stalling as many bodies as there are places is
// refused past its share, so another address's post still arrives.
func TestWrapUpload_OneAddressHoldsOnlyItsShareOfTheUploads(t *testing.T) {
	gate := NewGate()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /up", gate.WrapUpload(1<<20, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
	}))
	proxies, err := httpx.ParseTrustedProxies("127.0.0.1")
	require.NoError(t, err)
	srv := httptest.NewServer(httpx.TrustProxies(proxies, mux))
	defer srv.Close()
	for range Uploads {
		c, err := net.Dial("tcp", srv.Listener.Addr().String())
		require.NoError(t, err)
		defer func() { _ = c.Close() }()
		_, err = fmt.Fprintf(c, "POST /up HTTP/1.1\r\nHost: x\r\nX-Forwarded-For: 203.0.113.1\r\nContent-Length: 1000\r\n\r\nab")
		require.NoError(t, err)
	}
	time.Sleep(200 * time.Millisecond)
	post := func(from string) int {
		req, err := http.NewRequest(http.MethodPost, srv.URL+"/up", strings.NewReader("title=hello"))
		require.NoError(t, err)
		req.Header.Set("X-Forwarded-For", from)
		res, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		_ = res.Body.Close()
		return res.StatusCode
	}
	assert.Equal(t, http.StatusOK, post("203.0.113.2"), "another address still posts while one stalls every place it can")
	assert.Equal(t, http.StatusTooManyRequests, post("203.0.113.1"), "the stalling address is told it has too many arriving")
}

// A body's time to arrive follows the length it declares: a form that stalls is cut in seconds, so holding a place
// costs a sender a new request every few seconds, while an upload of several megabytes keeps the whole wait.
func TestUploadWait_FollowsTheDeclaredLength(t *testing.T) {
	assert.Equal(t, uploadGrace, uploadWait(0))
	assert.Equal(t, uploadGrace+500*time.Millisecond, uploadWait(16<<10), "a feedback form")
	assert.Equal(t, uploadGrace+2*time.Second, uploadWait(64<<10), "a docs MCP call")
	assert.Equal(t, UploadWait, uploadWait(6<<20), "an intake report with its images")
}
