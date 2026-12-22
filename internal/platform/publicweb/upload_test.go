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
		_, _ = io.Copy(io.Discard, r.Body) //nolint:errcheck // the body is drained, not checked
	}))
	mux.HandleFunc("GET /page", gate.Wrap(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	srv := httptest.NewServer(mux)
	defer srv.Close()
	for range Requests {
		c, err := net.Dial("tcp", srv.Listener.Addr().String())
		require.NoError(t, err)
		defer func() { _ = c.Close() }() //nolint:errcheck // a close error says nothing about what the test checks
		_, err = fmt.Fprintf(c, "POST /up HTTP/1.1\r\nHost: x\r\nContent-Length: 1000\r\n\r\nab")
		require.NoError(t, err)
	}
	time.Sleep(Wait + 500*time.Millisecond)
	res, err := http.Get(srv.URL + "/page")
	require.NoError(t, err)
	_ = res.Body.Close() //nolint:errcheck // a close error says nothing about what the test checks
	assert.Equal(t, http.StatusOK, res.StatusCode, "a page still answers while four bodies stall")
}

// TestWrapUpload_OneAddressHoldsOnlyItsShareOfTheUploads: one address stalling as many bodies as there are places is
// refused past its share, so another address's post still arrives.
func TestWrapUpload_OneAddressHoldsOnlyItsShareOfTheUploads(t *testing.T) {
	gate := NewGate()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /up", gate.WrapUpload(1<<20, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body) //nolint:errcheck // the body is drained, not checked
	}))
	proxies, err := httpx.ParseTrustedProxies("127.0.0.1")
	require.NoError(t, err)
	srv := httptest.NewServer(httpx.TrustProxies(proxies, mux))
	defer srv.Close()
	for range Uploads {
		c, err := net.Dial("tcp", srv.Listener.Addr().String())
		require.NoError(t, err)
		defer func() { _ = c.Close() }() //nolint:errcheck // a close error says nothing about what the test checks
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
		_ = res.Body.Close() //nolint:errcheck // a close error says nothing about what the test checks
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

// uploadServer serves POST /up behind gate; a request's X-From header is the address it counts as coming from.
func uploadServer(t *testing.T, gate *Gate, maxBytes int64) *httptest.Server {
	t.Helper()
	up := gate.WrapUpload(maxBytes, func(w http.ResponseWriter, r *http.Request) { _, _ = io.Copy(io.Discard, r.Body) }) //nolint:errcheck // the body is drained, not checked
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if from := r.Header.Get("X-From"); from != "" {
			r.RemoteAddr = net.JoinHostPort(from, "1")
		}
		up(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// send opens a connection, sends a POST's head declaring declared bytes and then body, and leaves it open.
func send(t *testing.T, srv *httptest.Server, from string, declared int, body string) net.Conn {
	t.Helper()
	c, err := net.Dial("tcp", srv.Listener.Addr().String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() }) //nolint:errcheck // a close error says nothing about what the test checks
	_, err = fmt.Fprintf(c, "POST /up HTTP/1.1\r\nHost: x\r\nX-From: %s\r\nContent-Length: %d\r\n\r\n%s", from, declared, body)
	require.NoError(t, err)
	return c
}

// answer reads everything the server sends on c until it closes the connection, failing if it never does.
func answer(t *testing.T, c net.Conn) string {
	t.Helper()
	require.NoError(t, c.SetReadDeadline(time.Now().Add(uploadGrace+10*time.Second)))
	all, err := io.ReadAll(c)
	require.NoError(t, err, "the server neither answered nor closed the connection")
	return string(all)
}

// TestWrapUpload_AStalledBodyIsAnsweredAndItsConnectionClosed: when its wait runs out the sender is told and the
// connection given up, not held open for a body that never comes.
func TestWrapUpload_AStalledBodyIsAnsweredAndItsConnectionClosed(t *testing.T) {
	t.Parallel()
	srv := uploadServer(t, NewGate(), 1<<20)

	assert.Contains(t, answer(t, send(t, srv, "203.0.113.5", 1000, "ab")), "408 Request Timeout")
}

// TestWrapUpload_ARefusedBodyIsAnsweredWithoutWaitingForIt: a body over the size, and one past its address's share,
// is refused at once and its connection closed, however slowly it would have arrived.
func TestWrapUpload_ARefusedBodyIsAnsweredWithoutWaitingForIt(t *testing.T) {
	t.Parallel()
	gate := NewGate()
	srv := uploadServer(t, gate, 1<<10)

	assert.Contains(t, answer(t, send(t, srv, "203.0.113.5", 1<<20, "ab")), "413 Request Entity Too Large")
	for range AddressUploads {
		send(t, srv, "203.0.113.7", 1000, "ab")
	}
	// The next one is past the share only once the gate counts these as arriving.
	require.Eventually(t, func() bool {
		gate.mu.Lock()
		defer gate.mu.Unlock()
		return gate.arriving["203.0.113.7"] == AddressUploads
	}, 5*time.Second, 5*time.Millisecond)
	assert.Contains(t, answer(t, send(t, srv, "203.0.113.7", 1000, "ab")), "429 Too Many Requests")
}

// TestAllowance_GrowsWhileABodyKeepsArriving: a stalled body has what its declared length gives it and no more; one
// that has kept coming at the rate is not cut at the longest wait.
func TestAllowance_GrowsWhileABodyKeepsArriving(t *testing.T) {
	assert.Equal(t, UploadWait, allowance(6<<20, 0), "a stalled intake report")
	assert.Equal(t, UploadWait+32*time.Second, allowance(6<<20, 512<<10), "one half a megabyte in")
	assert.Equal(t, UploadWait+128*time.Second, allowance(6<<20, 2<<20), "one two megabytes in, on a poor connection")
	assert.Equal(t, uploadGrace+500*time.Millisecond+time.Second, allowance(16<<10, 16<<10), "a feedback form, whole")
}

// TestBodyDeadline_CoversThePublicRoutesTheGateLeaves: behind the server's own deadline, a stalled body on a route the
// gate wraps without reading the body, and on an upload route's refusal, is answered and its connection closed, and
// an upload the gate reads keeps the gate's own, longer wait.
func TestBodyDeadline_CoversThePublicRoutesTheGateLeaves(t *testing.T) {
	t.Parallel()
	gate := NewGate()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /page", gate.Wrap(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	mux.HandleFunc("POST /up", gate.WrapUpload(1<<10, func(w http.ResponseWriter, r *http.Request) {
		n, _ := io.Copy(io.Discard, r.Body) //nolint:errcheck // a cut upload counts what arrived, which the test checks
		_, _ = fmt.Fprintf(w, "got %d", n)  //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	}))
	srv := httptest.NewServer(httpx.BodyDeadline(100*time.Millisecond, mux))
	t.Cleanup(srv.Close)

	for path, want := range map[string]string{"/page": "200 OK", "/up": "413 Request Entity Too Large"} {
		c, err := net.Dial("tcp", srv.Listener.Addr().String())
		require.NoError(t, err)
		t.Cleanup(func() { _ = c.Close() }) //nolint:errcheck // a close error says nothing about what the test checks
		declared := 1000
		if path == "/up" {
			declared = 1 << 20
		}
		_, err = fmt.Fprintf(c, "POST %s HTTP/1.1\r\nHost: x\r\nContent-Length: %d\r\n\r\nab", path, declared)
		require.NoError(t, err)
		assert.Contains(t, answer(t, c), want, path)
	}

	slow := send(t, srv, "203.0.113.9", 600, "")
	for range 3 {
		time.Sleep(60 * time.Millisecond)
		_, err := io.WriteString(slow, strings.Repeat("x", 200))
		require.NoError(t, err)
	}
	require.NoError(t, slow.SetReadDeadline(time.Now().Add(10*time.Second)))
	got := make([]byte, 1024)
	n, err := slow.Read(got)
	require.NoError(t, err)
	assert.Contains(t, string(got[:n]), "got 600", "the gate's wait, not the server's 100 ms, held for the body it reads")
}

// shareRefused is the answer the gate gives a body past its address's or network's share, waiting until the gate
// counts the ones before it as arriving.
func shareRefused(t *testing.T, srv *httptest.Server, gate *Gate, from string, declared, held int) string {
	t.Helper()
	require.Eventually(t, func() bool {
		gate.mu.Lock()
		defer gate.mu.Unlock()
		return gate.arrivingAll == held
	}, 5*time.Second, 5*time.Millisecond)
	return answer(t, send(t, srv, from, declared, "ab"))
}

// TestWrapUpload_OneIPv6NetworkHoldsOnlyItsShare: a subscriber's /56 spreading stalled bodies over its /64s holds half
// the places and a quarter of the bytes, and another network still uploads.
func TestWrapUpload_OneIPv6NetworkHoldsOnlyItsShare(t *testing.T) {
	t.Parallel()
	gate := NewGate()
	srv := uploadServer(t, gate, 8<<20)
	held := 0
	for sub := range 4 {
		for range AddressUploads {
			if held == NetworkUploads {
				break
			}
			send(t, srv, fmt.Sprintf("2001:db8:0:%x::5", sub), 1000, "ab")
			held++
		}
	}
	assert.Contains(t, shareRefused(t, srv, gate, "2001:db8:0:ee::5", 1000, held), "429 Too Many Requests", "one /56 took more than its share of places")

	other := send(t, srv, "2001:db8:1:0::5", 2, "ab")
	require.NoError(t, other.SetReadDeadline(time.Now().Add(10*time.Second)))
	head := make([]byte, 12)
	_, err := io.ReadFull(other, head)
	require.NoError(t, err)
	assert.Equal(t, "HTTP/1.1 200", string(head), "another network's upload was shut out")
}

// TestWrapUpload_BodiesInFlightAreBoundedByBytes: one network's large stalled bodies stop at its share of the bytes,
// and everyone's together at the gate's.
func TestWrapUpload_BodiesInFlightAreBoundedByBytes(t *testing.T) {
	t.Parallel()
	gate := NewGate()
	srv := uploadServer(t, gate, 8<<20)
	big := 6 << 20
	held := 0
	for range NetworkUploadBytes / int64(big) {
		send(t, srv, fmt.Sprintf("2001:db8:2:%x::5", held), big, "ab")
		held++
	}
	assert.Contains(t, shareRefused(t, srv, gate, "2001:db8:2:ff::5", big, held), "429 Too Many Requests", "one /56 held more than its bytes")

	for n := 0; int64(held+1)*int64(big) <= UploadBytes; n++ {
		send(t, srv, fmt.Sprintf("203.0.113.%d", n+1), big, "ab")
		held++
	}
	assert.Contains(t, shareRefused(t, srv, gate, "198.51.100.1", big, held), "503 Service Unavailable", "bodies in flight passed the gate's bytes")
}

func TestNetworkKey_AnIPv4AddressHasNoneHoweverItIsWritten(t *testing.T) {
	assert.Equal(t, "2001:db8:1::/56", networkKey("2001:db8:1:2::9"))
	for _, addr := range []string{"192.0.2.1", "::ffff:192.0.2.1", "64:ff9b::192.0.2.1", "not an address"} {
		assert.Empty(t, networkKey(addr), addr)
	}
}
