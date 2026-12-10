package publicweb

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
