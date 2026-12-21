package httpx

import (
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// slowBodyServer serves three shapes behind a BodyDeadline of grace: /refuse answers 401 without reading, /read answers
// how many bytes arrived, /stream reads the body and then answers in two parts twice the grace apart.
func slowBodyServer(t *testing.T, grace time.Duration) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /refuse", func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "sign in", http.StatusUnauthorized) })
	mux.HandleFunc("POST /read", func(w http.ResponseWriter, r *http.Request) {
		n, err := io.Copy(io.Discard, r.Body)
		if err != nil {
			http.Error(w, "the body did not arrive", http.StatusRequestTimeout)
			return
		}
		_, _ = fmt.Fprintf(w, "got %d", n) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	})
	mux.HandleFunc("POST /stream", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body) //nolint:errcheck // the body is drained, not checked
		_, _ = io.WriteString(w, "first ") //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
			_, _ = io.WriteString(w, "cut off") //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		case <-time.After(2 * grace):
			_, _ = io.WriteString(w, "second") //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		}
	})
	srv := httptest.NewServer(BodyDeadline(grace, mux))
	t.Cleanup(srv.Close)
	return srv
}

// post opens a connection and sends a POST's head declaring declared bytes, then body, and leaves it open.
func post(t *testing.T, srv *httptest.Server, path string, declared int, body string) net.Conn {
	t.Helper()
	c, err := net.Dial("tcp", srv.Listener.Addr().String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() }) //nolint:errcheck // a close error says nothing about what the test checks
	_, err = fmt.Fprintf(c, "POST %s HTTP/1.1\r\nHost: x\r\nContent-Length: %d\r\n\r\n%s", path, declared, body)
	require.NoError(t, err)
	return c
}

// untilClosed reads everything the server sends on c until it closes the connection, failing if it never does.
func untilClosed(t *testing.T, c net.Conn) string {
	t.Helper()
	require.NoError(t, c.SetReadDeadline(time.Now().Add(10*time.Second)))
	all, err := io.ReadAll(c)
	require.NoError(t, err, "the server neither answered nor closed the connection")
	return string(all)
}

// TestBodyDeadline_AStalledBodyIsAnsweredAndItsConnectionGivenUp: a refusal written before the body was read reaches
// the sender once the wait runs out, and a handler waiting on the body gets an error instead of waiting for ever.
func TestBodyDeadline_AStalledBodyIsAnsweredAndItsConnectionGivenUp(t *testing.T) {
	srv := slowBodyServer(t, 100*time.Millisecond)

	assert.Contains(t, untilClosed(t, post(t, srv, "/refuse", 1000, "ab")), "401 Unauthorized")
	assert.Contains(t, untilClosed(t, post(t, srv, "/read", 1000, "ab")), "408 Request Timeout")
	assert.NotEmpty(t, untilClosed(t, post(t, srv, "/pub/../refuse", 1000, "ab")), "a path that only looks public")
}

// TestBodyDeadline_LeavesASteadyUploadAndAStreamedAnswerAlone: bytes that keep coming past the wait arrive whole, and
// an answer streamed for longer than the wait is not cut.
func TestBodyDeadline_LeavesASteadyUploadAndAStreamedAnswerAlone(t *testing.T) {
	// Parts a tenth of the grace apart outlast the grace in all and leave most of it as margin for a stalled scheduler.
	const grace, parts = time.Second, 12
	srv := slowBodyServer(t, grace)
	part := strings.Repeat("x", 8<<10)
	upload := post(t, srv, "/read", parts*len(part), "")
	for range parts {
		_, err := io.WriteString(upload, part)
		require.NoError(t, err)
		time.Sleep(grace / 10)
	}
	require.NoError(t, upload.SetReadDeadline(time.Now().Add(10*time.Second)))
	head := make([]byte, 512)
	n, err := upload.Read(head)
	require.NoError(t, err)
	assert.Contains(t, string(head[:n]), fmt.Sprintf("got %d", parts*len(part)))

	res, err := http.Post(srv.URL+"/stream", "text/plain", strings.NewReader("hello"))
	require.NoError(t, err)
	streamed, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	_ = res.Body.Close() //nolint:errcheck // a close error says nothing about what the test checks
	assert.Equal(t, "first second", string(streamed), "the answer was cut when the body's wait ran out")

}

// TestBodyDeadline_ABodyThatStopsIsCutAtTheGraceAndAnyBodyAtTheCeiling: a body that sent a lot quickly and then stops
// is cut once it has been idle for the grace, not after the time its bytes earned, and one that keeps arriving is cut
// at the ceiling.
func TestBodyDeadline_ABodyThatStopsIsCutAtTheGraceAndAnyBodyAtTheCeiling(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /read", func(w http.ResponseWriter, r *http.Request) {
		n, err := io.Copy(io.Discard, r.Body)
		if err != nil {
			http.Error(w, "the body did not arrive", http.StatusRequestTimeout)
			return
		}
		_, _ = fmt.Fprintf(w, "got %d", n) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	})
	srv := httptest.NewServer(bodyDeadline{grace: 100 * time.Millisecond, ceiling: 400 * time.Millisecond, next: mux})
	t.Cleanup(srv.Close)

	burst := strings.Repeat("x", 256<<10)
	stalled := post(t, srv, "/read", 2*len(burst), burst)
	require.NoError(t, stalled.SetReadDeadline(time.Now().Add(3*time.Second)))
	head := make([]byte, 64)
	n, err := stalled.Read(head)
	require.NoError(t, err, "a body that stopped was held for the 16 s its first bytes earned")
	assert.Contains(t, string(head[:n]), "408")

	steady := post(t, srv, "/read", 1<<20, "")
	done := make(chan string, 1)
	go func() {
		require.NoError(t, steady.SetReadDeadline(time.Now().Add(5*time.Second)))
		got := make([]byte, 64)
		n, _ := steady.Read(got) //nolint:errcheck // a failed read sends what arrived, which the test checks
		done <- string(got[:n])
	}()
	part := strings.Repeat("x", 4<<10)
	for {
		select {
		case got := <-done:
			assert.Contains(t, got, "408", "a body that never ends was let run past the ceiling")
			return
		default:
		}
		if _, err := io.WriteString(steady, part); err != nil {
			assert.Contains(t, <-done, "408")
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestBodyDeadline_ACutBodyIsLoggedOnceAndAnswered408: a JSON save whose body stops is answered 408 with its own code,
// not as a malformed body, and the cut is logged once with the route and how much arrived.
func TestBodyDeadline_ACutBodyIsLoggedOnceAndAnswered408(t *testing.T) {
	var logged bytes.Buffer
	mux := http.NewServeMux()
	mux.HandleFunc("POST /save", func(w http.ResponseWriter, r *http.Request) {
		var v map[string]any
		if err := DecodeJSON(r, &v); err != nil {
			WriteError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	srv := httptest.NewServer(bodyDeadline{grace: 100 * time.Millisecond, ceiling: time.Second, next: mux, log: slog.New(slog.NewTextHandler(&logged, nil))})
	t.Cleanup(srv.Close)

	answer := untilClosed(t, post(t, srv, "/save", 1000, `{"title":"`))
	assert.Contains(t, answer, "408 Request Timeout")
	assert.Contains(t, answer, `"code":"TIMEOUT"`)
	assert.Equal(t, 1, strings.Count(logged.String(), "request body cut"), logged.String())
	assert.Contains(t, logged.String(), "path=/save")
	assert.Contains(t, logged.String(), "arrived=10")
}
