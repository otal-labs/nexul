package logging

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/redact"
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
	assert.Contains(t, lines[0], "duration")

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
	require.Len(t, lines, 3, "one line for each request")
	assert.Equal(t, "INFO", lines[1]["level"], "a refusal is no fault")
	lines = slices.Delete(lines, 1, 2)
	assert.Equal(t, "http request failed", lines[0]["msg"])
	assert.Contains(t, lines[0], "duration")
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

func TestObserve_AFailureNamesItsPatternAndCauseAndItsPathOnlyOnAWholeAPIRouteWithTokensHidden(t *testing.T) {
	const token = "dat_0123456789abcdef0123456789abcdef0123456789abc"
	fail := func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, errors.New("get "+r.PathValue("id")+": store failed"))
	}
	api := httpx.NewServeMux()
	api.HandleFunc("GET /api/things/{id}", fail)
	api.HandleFunc("DELETE /api/things/{id}", func(_ http.ResponseWriter, r *http.Request) { panic("no " + r.PathValue("id")) })
	public := httpx.NewServeMux()
	public.HandleFunc("GET /pub/{site}/{id}", fail)
	mux := httpx.NewServeMux()
	mux.HandleFunc("POST /api/hooks/{id}/{token}", fail)
	mux.Handle("/pub/", public)
	mux.Handle("/api/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			httpx.WriteError(w, errors.New("read session: store failed"))
			return
		}
		api.ServeHTTP(unwrapping{w}, r.WithContext(context.WithValue(r.Context(), http.ServerContextKey, nil)))
	}))
	for _, tt := range []struct {
		name, method, path string
		anonymous          bool
		route              string
		shown, err, panic  any
	}{
		{"a nested route", "GET", "/api/things/42", false, "GET /api/things/{id}", "/api/things/42", "get 42: store failed", nil},
		{"a nested route that panics", "DELETE", "/api/things/42", false, "DELETE /api/things/{id}", "/api/things/42", nil, "no 42"},
		{"a token where an id belongs", "GET", "/api/things/" + token, false, "GET /api/things/{id}", "/api/things/" + redact.Placeholder, "get " + redact.Placeholder + ": store failed", nil},
		{"a token where an id belongs, and a panic", "DELETE", "/api/things/" + token, false, "DELETE /api/things/{id}", "/api/things/" + redact.Placeholder, nil, "no " + redact.Placeholder},
		{"a top-level route with its credential in the path", "POST", "/api/hooks/h1/wrong-secret", false, "POST /api/hooks/{id}/{token}", nil, "get h1: store failed", nil},
		{"a public prefix with its credential in the path", "GET", "/pub/wrong-secret/d1", false, "GET /pub/{site}/{id}", nil, "get d1: store failed", nil},
		{"a credential's path sent with another method, failing before its route", "GET", "/api/hooks/h1/wrong-secret", true, "GET /api/", nil, "read session: store failed", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			l, logs := loggedRequests(mux, false)
			r := httptest.NewRequest(tt.method, tt.path, nil)
			if !tt.anonymous {
				r.Header.Set("Authorization", "Bearer alice")
			}
			l.serve(httptest.NewRecorder(), r)
			lines := logLines(t, logs)
			require.Len(t, lines, 1)
			assert.Equal(t, tt.route, lines[0]["route"])
			assert.Equal(t, tt.shown, lines[0]["path"])
			assert.Equal(t, tt.err, lines[0]["err"])
			assert.Equal(t, tt.panic, lines[0]["panic"])
			assert.NotContains(t, logs.String(), token)
		})
	}
}

// loggedRequests is the request log of mux with the sampling decided by sampled, and the lines it wrote.
func loggedRequests(mux *httpx.ServeMux, sampled bool, quiet ...string) (*requestLog, *lockedBuffer) {
	logs := &lockedBuffer{}
	l := newRequestLog(slog.New(slog.NewJSONHandler(logs, nil)), mux, quiet)
	l.sampled = func() bool { return sampled }
	return l, logs
}

func TestObserve_ASlowRequestIsAlwaysWrittenAndAQuickOneOnlyWhenSampledWithItsWeight(t *testing.T) {
	for _, tt := range []struct {
		path    string
		sampled bool
		want    map[string]any
	}{
		{"/slow", false, map[string]any{"route": "GET /slow", "status": 201.0, "duration": 2e9, "sample_rate": 1.0}},
		{"/quick", true, map[string]any{"route": "GET /quick", "status": 200.0, "duration": 0.0, "sample_rate": 10.0}},
		{"/quick", false, nil},
	} {
		synctest.Test(t, func(t *testing.T) {
			mux := httpx.NewServeMux()
			mux.HandleFunc("GET /quick", func(http.ResponseWriter, *http.Request) {})
			mux.HandleFunc("GET /slow", func(w http.ResponseWriter, _ *http.Request) {
				time.Sleep(2 * time.Second)
				w.WriteHeader(http.StatusCreated)
			})
			l, logs := loggedRequests(mux, tt.sampled)
			rec := httptest.NewRecorder()
			l.serve(rec, httptest.NewRequest(http.MethodGet, tt.path, nil))
			lines := logLines(t, logs)
			if tt.want == nil {
				assert.Empty(t, lines)
				return
			}
			require.Len(t, lines, 1)
			assert.Subset(t, lines[0], tt.want)
			assert.Equal(t, rec.Header().Get(RequestIDHeader), lines[0]["request_id"])
			assert.Equal(t, "INFO", lines[0]["level"])
		})
	}
}

func TestObserve_EachKindHasItsOwnBoundAndCountsWhatItLeftOutOnce(t *testing.T) {
	for _, tt := range []struct {
		path  string
		bound int
	}{{"/quick", 5}, {"/refused", 5}, {"/slow", 100}, {"/slow-refused", 100}} {
		t.Run(tt.path, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				mux := httpx.NewServeMux()
				mux.HandleFunc("GET /quick", func(http.ResponseWriter, *http.Request) {})
				mux.HandleFunc("GET /quiet", func(http.ResponseWriter, *http.Request) {})
				mux.HandleFunc("GET /refused", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) })
				mux.HandleFunc("GET /slow", func(http.ResponseWriter, *http.Request) { time.Sleep(slowRequest) })
				mux.HandleFunc("GET /slow-refused", func(w http.ResponseWriter, _ *http.Request) {
					time.Sleep(slowRequest)
					w.WriteHeader(http.StatusForbidden)
				})
				l, logs := loggedRequests(mux, true, "GET /quiet")
				burst := func(path string, n int) int {
					before := len(logLines(t, logs))
					var sent sync.WaitGroup
					for range n {
						sent.Go(func() { l.serve(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil)) })
					}
					sent.Wait()
					return len(logLines(t, logs)) - before
				}
				require.Zero(t, burst("/quiet", 120))
				require.Equal(t, tt.bound, burst(tt.path, 120))
				for _, other := range []string{"/quick", "/refused", "/slow"} {
					if other != strings.TrimSuffix(tt.path, "-refused") {
						assert.Equal(t, 1, burst(other, 1), "a flood of %s hides %s", tt.path, other)
					}
				}
				time.Sleep(time.Second)
				burst(tt.path, 2)
				total := 0.0
				for _, line := range logLines(t, logs) {
					if line["route"] == "GET "+tt.path {
						total += 1 + line["suppressed"].(float64)
					}
				}
				assert.InDelta(t, 122, total, 0, "the requests the lines stand for")
			})
		})
	}
}

// takenOver is a writer whose connection a handler can take, as a socket's does.
type takenOver struct{ http.ResponseWriter }

func (takenOver) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, _ := net.Pipe()
	return conn, nil, nil
}

func TestObserve_AStreamAndAQuietRouteWriteNoLineUnlessTheyFail(t *testing.T) {
	for path, want := range map[string]int{"/socket": 0, "/socket-refused": 1, "/stream": 0, "/app.js": 0, "/broken": 1} {
		synctest.Test(t, func(t *testing.T) {
			mux := httpx.NewServeMux()
			mux.HandleFunc("GET /socket", func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusSwitchingProtocols)
				_, _, err := http.NewResponseController(w).Hijack()
				require.NoError(t, err)
				time.Sleep(time.Hour)
			})
			mux.HandleFunc("GET /socket-refused", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) })
			mux.HandleFunc("GET /stream", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
				w.WriteHeader(http.StatusOK)
				time.Sleep(time.Hour)
			})
			mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/broken" {
					httpx.WriteError(w, errors.New("no file"))
				}
			})
			l, logs := loggedRequests(mux, true, "/")
			l.serve(takenOver{httptest.NewRecorder()}, httptest.NewRequest(http.MethodGet, path, nil))
			assert.Len(t, logLines(t, logs), want, path)
		})
	}
}

// A path can hold a token, an address or a file's name, so an ordinary line names the innermost pattern, or the prefix
// when nothing under it matched.
func TestObserve_AnOrdinaryLineNamesTheInnermostPatternAndNeverThePath(t *testing.T) {
	answer := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) }
	things := httpx.NewServeMux()
	things.HandleFunc("GET /api/things/{id}", answer)
	api := httpx.NewServeMux()
	api.Mount("/api/things", things)
	mux := httpx.NewServeMux()
	mux.HandleFunc("POST /api/hooks/{id}/{token}", answer)
	mux.Handle("/shared/", things)
	mux.Handle("/api/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		api.ServeHTTP(unwrapping{w}, r.WithContext(context.WithValue(r.Context(), http.ServerContextKey, nil)))
	}))
	for _, tt := range []struct{ name, method, path, want string }{
		{"a token in a matched path", "POST", "/api/hooks/h1/wrong-secret", "POST /api/hooks/{id}/{token}"},
		{"a nested route behind a middleware", "GET", "/api/things/alice@example.com?key=wrong-secret", "GET /api/things/{id}"},
		{"no route under a nested prefix", "GET", "/api/things/alice@example.com/wrong-secret.pdf", "GET /api/"},
		{"no route in a mux that shares the request", "GET", "/shared/wrong-secret", "GET /shared/"},
		{"a method of the sender's making", "WRONG-SECRET", "/api/things", "OTHER /api/"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			l, logs := loggedRequests(mux, false)
			l.serve(httptest.NewRecorder(), httptest.NewRequest(tt.method, tt.path, nil))
			lines := logLines(t, logs)
			require.Len(t, lines, 1)
			assert.Equal(t, tt.want, lines[0]["route"])
		})
	}
}

// The path of a cut request may be its credential, as a bot webhook's is, and anyone can cause the line.
func TestObserve_ACutBodysLineNamesTheRouteNeverThePathAndIsBounded(t *testing.T) {
	const token = "0XkvO18vPi8NcibkHNSgCJWUEf4exe1SrjbTby_7Drc"
	mux := httpx.NewServeMux()
	var cut sync.WaitGroup
	cut.Add(8)
	mux.HandleFunc("POST /api/hooks/{id}/{token}", func(_ http.ResponseWriter, r *http.Request) {
		defer cut.Done()
		_, err := io.ReadAll(r.Body)
		assert.ErrorIs(t, err, httpx.ErrBodyCut)
	})
	l, logs := loggedRequests(mux, false)
	l.cut.now = func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) }
	srv := httptest.NewServer(httpx.BodyDeadline(50*time.Millisecond, http.HandlerFunc(l.serve)))
	for range 8 {
		c, err := net.Dial("tcp", srv.Listener.Addr().String())
		require.NoError(t, err)
		defer c.Close() //nolint:errcheck // a close error says nothing about what the test checks
		_, err = io.WriteString(c, "POST /api/hooks/h1/"+token+" HTTP/1.1\r\nHost: x\r\nContent-Length: 9\r\n\r\n{")
		require.NoError(t, err)
	}
	cut.Wait()
	srv.Close()
	lines := logLines(t, logs)
	require.Len(t, lines, 5)
	assert.Equal(t, "request body cut", lines[0]["msg"])
	assert.Equal(t, "POST /api/hooks/{id}/{token}", lines[0]["route"])
	assert.InDelta(t, 1, lines[0]["arrived"], 0)
	assert.NotContains(t, logs.String(), token)
}

func TestObserve_WhichAnswersAreFailures(t *testing.T) {
	cancelled := fmt.Errorf("begin tx: %w", context.Canceled)
	fail := func(err error) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { httpx.WriteError(w, err) }
	}
	for _, tt := range []struct {
		name    string
		left    bool
		handler http.HandlerFunc
		sent    int
		want    map[string]any
	}{
		{"a fault after an informational answer", false, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusEarlyHints)
			httpx.WriteError(w, errors.New("db away"))
		}, 500, map[string]any{"level": "ERROR", "msg": "http request failed", "status": 500.0, "err": "db away"}},
		{"a switch of protocols", false, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusSwitchingProtocols) }, 101,
			map[string]any{"msg": "http request", "status": 101.0}},
		{"the client left", true, fail(cancelled), 500, map[string]any{"level": "INFO", "msg": "http request", "status": 499.0, "sample_rate": 1.0}},
		{"the client left after another fault", true, fail(errors.New("disk full")), 500, map[string]any{"level": "ERROR", "msg": "http request failed", "status": 500.0}},
		{"work the server itself cancelled", false, fail(cancelled), 500, map[string]any{"level": "ERROR", "msg": "http request failed", "status": 500.0}},
		{"a timeout inside, and then the client left", true, fail(context.DeadlineExceeded), 500, map[string]any{"level": "ERROR", "msg": "http request failed", "status": 500.0}},
		{"a 503 that is the intended answer", false, func(w http.ResponseWriter, _ *http.Request) {
			httpx.NoteIntended(unwrapping{w})
			w.WriteHeader(http.StatusServiceUnavailable)
		}, 503, map[string]any{"level": "INFO", "msg": "http request", "status": 503.0, "sample_rate": 1.0}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			mux := httpx.NewServeMux()
			mux.HandleFunc("GET /x", tt.handler)
			l, logs := loggedRequests(mux, true)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ctx, leave := context.WithCancel(r.Context())
				defer leave()
				if tt.left {
					leave()
				}
				l.serve(w, r.WithContext(ctx))
			}))
			resp, err := http.Get(srv.URL + "/x")
			require.NoError(t, err)
			_ = resp.Body.Close() //nolint:errcheck // a close error says nothing about what the test checks
			srv.Close()
			assert.Equal(t, tt.sent, resp.StatusCode, "what the client is sent")
			lines := logLines(t, logs)
			require.Len(t, lines, 1)
			assert.Subset(t, lines[0], tt.want)
		})
	}
}

func TestObserve_TheShareSampledIsWhatTheLineSays(t *testing.T) {
	l, n := newRequestLog(slog.New(slog.DiscardHandler), httpx.NewServeMux(), nil), 0
	for range 100_000 {
		if l.sampled() {
			n++
		}
	}
	assert.InDelta(t, 100_000/sampleRate, n, 1000)
}
