package httpx

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var bigJSON = `{"items":["` + strings.Repeat("deploy server ticket ", 400) + `"]}`

// served runs h behind Compress on a real connection whose client neither asks for gzip nor unpacks it by itself.
func served(t *testing.T, h http.HandlerFunc) (*httptest.Server, *http.Client) {
	t.Helper()
	srv := httptest.NewServer(Compress(h))
	t.Cleanup(srv.Close)
	return srv, &http.Client{Transport: &http.Transport{DisableCompression: true}}
}

func ask(t *testing.T, c *http.Client, method, url, encoding string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, nil)
	require.NoError(t, err)
	if encoding != "" {
		req.Header.Set("Accept-Encoding", encoding)
	}
	res, err := c.Do(req)
	require.NoError(t, err)
	t.Cleanup(func() { _ = res.Body.Close() }) //nolint:errcheck // the test has read what it checks
	return res
}

func answer(kind string, status int, body string, headers ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", kind)
		for i := 0; i < len(headers); i += 2 {
			w.Header().Set(headers[i], headers[i+1])
		}
		w.WriteHeader(status)
		if body != "" {
			_, _ = io.WriteString(w, body) //nolint:errcheck // the client reads what arrived
		}
	}
}

func TestCompress_PacksOnlyJSONWorthItForAClientThatTakesIt(t *testing.T) {
	t.Parallel()
	const jsonKind = "application/json"
	tests := []struct {
		name, method, encoding string
		h                      http.HandlerFunc
		status                 int
		body                   string
		packed, vary           bool
	}{
		{"a long answer", "GET", "br, gzip", answer(jsonKind, 200, bigJSON), 200, bigJSON, true, true},
		{"a long refusal keeps its status", "GET", "gzip", answer(jsonKind+"; charset=utf-8", 409, bigJSON), 409, bigJSON, true, true},
		{"a short answer", "GET", "gzip", answer(jsonKind, 200, `{"ok":true}`), 200, `{"ok":true}`, false, true},
		{"a client that names no encoding", "GET", "", answer(jsonKind, 200, bigJSON), 200, bigJSON, false, true},
		{"a client that rules gzip out", "GET", "br, gzip;q=0", answer(jsonKind, 200, bigJSON), 200, bigJSON, false, true},
		{"a HEAD request", "HEAD", "gzip", answer(jsonKind, 200, bigJSON), 200, "", false, true},
		{"a file that is JSON and names its length", "GET", "gzip", answer(jsonKind, 200, bigJSON, "Content-Length", fmt.Sprint(len(bigJSON))), 200, bigJSON, false, false},
		{"an answer already encoded", "GET", "gzip", answer(jsonKind, 200, bigJSON, "Content-Encoding", "br"), 200, bigJSON, false, false},
		{"text", "GET", "gzip", answer("text/plain", 200, bigJSON), 200, bigJSON, false, false},
		{"no content", "GET", "gzip", answer(jsonKind, 204, ""), 204, "", false, false},
		{"a status and no body", "GET", "gzip", answer(jsonKind, 202, ""), 202, "", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			srv, c := served(t, tt.h)
			res := ask(t, c, tt.method, srv.URL, tt.encoding)
			assert.Equal(t, tt.status, res.StatusCode)
			assert.Equal(t, tt.packed, res.Header.Get("Content-Encoding") == "gzip")
			assert.Equal(t, tt.vary, res.Header.Get("Vary") == "Accept-Encoding", "a cache keeps the two versions apart")
			body := io.Reader(res.Body)
			if tt.packed {
				zr, err := gzip.NewReader(res.Body)
				require.NoError(t, err)
				body = zr
			}
			got, err := io.ReadAll(body)
			require.NoError(t, err)
			assert.Equal(t, tt.body, string(got))
		})
	}
}

func TestCompress_ASocketStillOpens(t *testing.T) {
	t.Parallel()
	srv, _ := served(t, func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		_ = ws.Write(r.Context(), websocket.MessageText, []byte("hello")) //nolint:errcheck // the client fails when it doesn't arrive
		_ = ws.Close(websocket.StatusNormalClosure, "")                   //nolint:errcheck // the test ends either way
	})
	ws, res, err := websocket.Dial(t.Context(), srv.URL, &websocket.DialOptions{HTTPHeader: http.Header{"Accept-Encoding": {"gzip"}}})
	require.NoError(t, err)
	assert.Equal(t, http.StatusSwitchingProtocols, res.StatusCode)
	_, got, err := ws.Read(t.Context())
	require.NoError(t, err)
	assert.Equal(t, "hello", string(got))
}

// What a handler flushes reaches the client while the handler is still running, compressed or not.
func TestCompress_AFlushedPartArrivesBeforeTheRest(t *testing.T) {
	t.Parallel()
	for name, kind := range map[string]string{"an event stream": "text/event-stream", "a packed answer": "application/json"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			seen := make(chan struct{})
			srv, c := served(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", kind)
				_, _ = io.WriteString(w, strings.Repeat("a", 2000)+"\n") //nolint:errcheck // the client fails when it doesn't arrive
				_ = http.NewResponseController(w).Flush()                //nolint:errcheck // as above
				select {
				case <-seen:
				case <-r.Context().Done():
				}
			})
			res := ask(t, c, http.MethodGet, srv.URL, "gzip")
			body := io.Reader(res.Body)
			if res.Header.Get("Content-Encoding") == "gzip" {
				zr, err := gzip.NewReader(res.Body)
				require.NoError(t, err)
				body = zr
			}
			line, err := bufio.NewReader(body).ReadString('\n')
			require.NoError(t, err)
			assert.Len(t, line, 2001)
			close(seen)
		})
	}
}

func TestCompress_AnAnswerCutByAPanicReadsAsCut(t *testing.T) {
	t.Parallel()
	srv, c := served(t, func(w http.ResponseWriter, _ *http.Request) {
		answer("application/json", 200, bigJSON)(w, nil)
		_ = http.NewResponseController(w).Flush() //nolint:errcheck // the client reads what arrived
		panic(http.ErrAbortHandler)
	})
	res := ask(t, c, http.MethodGet, srv.URL, "gzip")
	zr, err := gzip.NewReader(res.Body)
	require.NoError(t, err)
	_, err = io.ReadAll(zr)
	assert.Error(t, err)
}

// Each answer being packed holds memory until its client has read it, so one past the bound goes out plain and none waits.
func TestCompress_PacksABoundedNumberAtOnceAndMakesNoneWait(t *testing.T) {
	t.Parallel()
	const bound, over = 4, 8
	var writing sync.WaitGroup
	writing.Add(bound + over)
	srv := httptest.NewServer(compressWithin(make(chan struct{}, bound), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, bigJSON) //nolint:errcheck // the client checks what arrived
		writing.Done()
		writing.Wait()
	})))
	t.Cleanup(srv.Close)
	c := &http.Client{Transport: &http.Transport{DisableCompression: true}}
	round := func() (packed int) {
		var mu sync.Mutex
		var asked sync.WaitGroup
		for range bound + over {
			asked.Go(func() {
				res := ask(t, c, http.MethodGet, srv.URL, "gzip")
				body := io.Reader(res.Body)
				if res.Header.Get("Content-Encoding") == "gzip" {
					mu.Lock()
					packed++
					mu.Unlock()
					zr, err := gzip.NewReader(res.Body)
					if !assert.NoError(t, err) {
						return
					}
					body = zr
				}
				got, err := io.ReadAll(body)
				assert.NoError(t, err)
				assert.Equal(t, bigJSON, string(got))
			})
		}
		asked.Wait()
		return packed
	}
	assert.Equal(t, bound, round())
	writing.Add(bound + over)
	assert.Equal(t, bound, round(), "an answer that ended gives its place back")
}

// Not parallel: it takes every place there is, which the other tests need.
func TestCompress_EveryHandlerSharesOneBound(t *testing.T) {
	for range compressAtOnce {
		compressSlots <- struct{}{}
	}
	defer func() {
		for range compressAtOnce {
			<-compressSlots
		}
	}()
	for _, name := range []string{"one handler", "another"} {
		srv, c := served(t, answer("application/json", 200, bigJSON))
		assert.Empty(t, ask(t, c, http.MethodGet, srv.URL, "gzip").Header.Get("Content-Encoding"), name)
	}
}

// A proxy asks for gzip whatever its own client takes, and no-transform would forbid it to unpack the answer for one that
// takes none. The MCP library sets it on every answer.
func TestCompress_APackedAnswerMayBeUnpackedOnItsWay(t *testing.T) {
	t.Parallel()
	const sent = "no-cache, no-transform"
	for _, tt := range []struct{ name, kind, body, want string }{
		{"packed", "application/json", bigJSON, "no-cache"},
		{"too short to pack", "application/json", `{"ok":true}`, sent},
		{"an event stream", "text/event-stream", bigJSON, sent},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			srv, c := served(t, answer(tt.kind, 200, tt.body, "Cache-Control", sent))
			assert.Equal(t, tt.want, ask(t, c, http.MethodGet, srv.URL, "gzip").Header.Get("Cache-Control"))
		})
	}
}

// net/http reports a handler that sends a second status, which a wrapper that drops it would hide.
func TestCompress_ASecondStatusIsStillReported(t *testing.T) {
	t.Parallel()
	for name, h := range map[string]http.HandlerFunc{
		"after the body": func(w http.ResponseWriter, r *http.Request) {
			answer("application/json", 200, bigJSON)(w, r)
			w.WriteHeader(http.StatusTeapot)
		},
		"before the body": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusAccepted)
			w.WriteHeader(http.StatusTeapot)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var reported bytes.Buffer
			srv := httptest.NewUnstartedServer(Compress(h))
			srv.Config.ErrorLog = log.New(&reported, "", 0)
			srv.Start()
			res, err := http.Get(srv.URL)
			require.NoError(t, err)
			_, err = io.Copy(io.Discard, res.Body)
			require.NoError(t, err)
			require.NoError(t, res.Body.Close())
			// Waits for the handler to return, so everything it had reported is there.
			srv.Close()
			assert.NotEqual(t, http.StatusTeapot, res.StatusCode)
			assert.Contains(t, reported.String(), "superfluous")
		})
	}
}
