package logging

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
)

// observedServer serves mux behind Observe and returns the server and the sink its logger writes from the server's
// goroutines, which a cut connection gives no order with the test's reads.
func observedServer(t *testing.T, mux *httpx.ServeMux) (*httptest.Server, *lockedBuffer) {
	t.Helper()
	logs := &lockedBuffer{}
	srv := httptest.NewServer(Observe(slog.New(slog.NewJSONHandler(logs, nil)), mux))
	t.Cleanup(srv.Close)
	return srv, logs
}

// waitLines is logLines once n lines are in, for a test whose client learns of the answer before the line is written.
func waitLines(t *testing.T, logs *lockedBuffer, n int) []map[string]any {
	t.Helper()
	require.Eventually(t, func() bool { return strings.Count(logs.String(), "\n") >= n }, time.Second, 5*time.Millisecond)
	return logLines(t, logs)
}

func logLines(t *testing.T, logs *lockedBuffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for line := range strings.SplitSeq(strings.TrimSpace(logs.String()), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &m))
		out = append(out, m)
	}
	return out
}

func TestObserve_APanicAnswersTheEnvelopeLogsOnceWithStackAndTheServerServesTheNext(t *testing.T) {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /things/{id}", func(http.ResponseWriter, *http.Request) { panic("boom") })
	mux.HandleFunc("GET /ok", func(w http.ResponseWriter, _ *http.Request) { httpx.WriteJSON(w, http.StatusOK, "fine") })
	srv, logs := observedServer(t, mux)

	resp, err := http.Get(srv.URL + "/things/42")
	require.NoError(t, err)
	var env httpx.Envelope
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&env))
	_ = resp.Body.Close() //nolint:errcheck // a close error says nothing about what the test checks
	assert.Equal(t, http.StatusInternalServerError, resp.StatusCode)
	assert.Equal(t, httpx.Envelope{Message: "internal error", Code: "INTERNAL", RequestID: resp.Header.Get(RequestIDHeader)}, env)
	require.NotEmpty(t, env.RequestID)

	lines := logLines(t, logs)
	require.Len(t, lines, 1)
	assert.Equal(t, "http handler panicked", lines[0]["msg"])
	assert.Equal(t, env.RequestID, lines[0]["request_id"])
	assert.Equal(t, "GET /things/{id}", lines[0]["route"])
	assert.Equal(t, "boom", lines[0]["panic"])
	assert.Contains(t, lines[0]["stack"], "observe_test.go")

	resp, err = http.Get(srv.URL + "/ok")
	require.NoError(t, err)
	_ = resp.Body.Close() //nolint:errcheck // a close error says nothing about what the test checks
	assert.Equal(t, http.StatusOK, resp.StatusCode)
}

func TestObserve_AServerFaultLogsItsCauseWithTheRequestIDAndKeepsItOutOfTheAnswer(t *testing.T) {
	mux := httpx.NewServeMux()
	fault := errors.New("select from secret_table: disk I/O error at /var/lib/acme/nexul.db")
	mux.HandleFunc("POST /fail", func(w http.ResponseWriter, _ *http.Request) { httpx.WriteError(w, fault) })
	mux.HandleFunc("POST /bad", func(w http.ResponseWriter, _ *http.Request) {
		httpx.WriteError(w, apperrs.ErrInvalid)
	})
	mux.HandleFunc("POST /raw", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "upstream", http.StatusBadGateway)
	})
	srv, logs := observedServer(t, mux)

	resp, err := http.Post(srv.URL+"/fail", "application/json", nil)
	require.NoError(t, err)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	_ = resp.Body.Close() //nolint:errcheck // a close error says nothing about what the test checks
	assert.NotContains(t, string(body), "secret_table")
	assert.NotContains(t, string(body), "/var/lib")
	id := resp.Header.Get(RequestIDHeader)
	assert.Contains(t, string(body), `"request_id":"`+id+`"`)

	resp, err = http.Post(srv.URL+"/bad", "application/json", nil)
	require.NoError(t, err)
	_ = resp.Body.Close() //nolint:errcheck // a close error says nothing about what the test checks
	resp, err = http.Post(srv.URL+"/raw", "application/json", nil)
	require.NoError(t, err)
	_ = resp.Body.Close() //nolint:errcheck // a close error says nothing about what the test checks

	lines := logLines(t, logs)
	require.Len(t, lines, 2, "a 4xx writes no line, each 5xx exactly one")
	assert.Equal(t, id, lines[0]["request_id"])
	assert.Equal(t, fault.Error(), lines[0]["err"])
	assert.Equal(t, "POST /fail", lines[0]["route"])
	assert.Equal(t, "ERROR", lines[0]["level"])
	assert.Equal(t, "WARN", lines[1]["level"], "a dependency's failure is no bug of this server")
	assert.InDelta(t, http.StatusBadGateway, lines[1]["status"], 0)
	assert.Contains(t, lines[1]["err"], "none recorded")
}

func TestObserve_APanicAfterTheAnswerStartedCutsTheConnectionInsteadOfLookingComplete(t *testing.T) {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /half", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"items":[`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		w.(http.Flusher).Flush()
		panic("boom")
	})
	srv, logs := observedServer(t, mux)

	resp, err := http.Get(srv.URL + "/half")
	require.NoError(t, err)
	_, err = io.ReadAll(resp.Body)
	_ = resp.Body.Close() //nolint:errcheck // a close error says nothing about what the test checks
	require.Error(t, err)
	require.Len(t, waitLines(t, logs, 1), 1)
}

func TestObserve_ASocketHandlerPanicClosesTheSocketGoingAway(t *testing.T) {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /ws", func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		_ = c
		panic("boom")
	})
	srv, logs := observedServer(t, mux)

	c, resp, err := websocket.Dial(context.Background(), "ws"+strings.TrimPrefix(srv.URL, "http")+"/ws", nil)
	require.NoError(t, err)
	if resp.Body != nil {
		_ = resp.Body.Close() //nolint:errcheck // a close error says nothing about what the test checks
	}
	_, _, err = c.Read(context.Background())
	assert.Equal(t, websocket.StatusGoingAway, websocket.CloseStatus(err))
	lines := waitLines(t, logs, 1)
	require.Len(t, lines, 1)
	assert.Equal(t, "GET /ws", lines[0]["route"])
}

// unwrapping stands for a middleware's writer, such as the public gate's, between Observe and a handler.
type unwrapping struct{ http.ResponseWriter }

func (u unwrapping) Unwrap() http.ResponseWriter { return u.ResponseWriter }

func TestObserve_FindsTheCauseBeneathAWrappingWriterAndHidesAPathToken(t *testing.T) {
	mux := httpx.NewServeMux()
	mux.HandleFunc("/hooks/", func(w http.ResponseWriter, _ *http.Request) {
		httpx.WriteError(unwrapping{w}, errors.New("store failed"))
	})
	srv, logs := observedServer(t, mux)

	resp, err := http.Get(srv.URL + "/hooks/dat_0123456789abcdef0123456789abcdef0123456789abc")
	require.NoError(t, err)
	_ = resp.Body.Close() //nolint:errcheck // a close error says nothing about what the test checks
	lines := logLines(t, logs)
	require.Len(t, lines, 1)
	assert.Equal(t, "store failed", lines[0]["err"])
	assert.NotContains(t, lines[0]["route"], "0123456789abcdef")
}
