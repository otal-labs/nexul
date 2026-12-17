package logging

import (
	"bufio"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"strings"

	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/redact"
)

// RequestIDHeader carries a request's id on its answer, so a person can quote it and the one log line be found.
const RequestIDHeader = "X-Request-Id"

// Observe gives each request an id (its trace id, on the context and the answer) and writes one error line for each
// answer of 500 or more: with the cause WriteError was given, or with a panic and its stack. A panic before the answer
// started is answered with the 500 envelope; the server stays up either way.
func Observe(logger *slog.Logger, mux *httpx.ServeMux) http.Handler {
	return httpx.WithRoutes(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := NewTraceID()
		w.Header().Set(RequestIDHeader, id)
		o := &observed{ResponseWriter: w, id: id}
		r = r.WithContext(CtxWithTraceID(r.Context(), id))
		defer o.finish(logger, r, mux)
		mux.ServeHTTP(o, r)
	}), mux.Routes())
}

// observed is the writer Observe hands down; httpx.WriteError finds it through Unwrap to leave the cause.
type observed struct {
	http.ResponseWriter
	id       string
	status   int
	cause    error
	hijacked net.Conn
}

func (o *observed) WriteHeader(status int) {
	if o.status == 0 {
		o.status = status
	}
	o.ResponseWriter.WriteHeader(status)
}

func (o *observed) Write(b []byte) (int, error) {
	if o.status == 0 {
		o.status = http.StatusOK
	}
	return o.ResponseWriter.Write(b)
}

func (o *observed) Unwrap() http.ResponseWriter { return o.ResponseWriter }

// NoteCause keeps err for the request's log line and returns the request's id for its answer.
func (o *observed) NoteCause(err error) string {
	o.cause = err
	return o.id
}

func (o *observed) Flush() {
	_ = http.NewResponseController(o.ResponseWriter).Flush() //nolint:errcheck // a writer that cannot flush sends at the end instead
}

func (o *observed) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, rw, err := http.NewResponseController(o.ResponseWriter).Hijack()
	if err == nil {
		o.hijacked = conn
	}
	return conn, rw, err
}

func (o *observed) finish(logger *slog.Logger, r *http.Request, mux *httpx.ServeMux) {
	p := recover()
	if p == nil {
		o.logFailure(logger, r, mux)
		return
	}
	if err, ok := p.(error); ok && errors.Is(err, http.ErrAbortHandler) {
		panic(p)
	}
	logger.Error("http handler panicked", "request_id", o.id, "route", route(r, mux), "panic", fmt.Sprint(p), "stack", string(debug.Stack()))
	if o.hijacked != nil {
		// A WebSocket close frame with 1001 (going away), so the client reconnects instead of reading a reset.
		_, _ = o.hijacked.Write([]byte{0x88, 0x02, 0x03, 0xe9}) //nolint:errcheck // the handler panicked; a client that misses the frame reads the reset
		_ = o.hijacked.Close()                                  //nolint:errcheck // the handler panicked; the connection ends either way
		return
	}
	if o.status != 0 {
		// The answer is already on its way, and a cut connection is truer than a body that looks complete.
		panic(http.ErrAbortHandler)
	}
	httpx.WriteError(o, errors.New("panic"))
}

func (o *observed) logFailure(logger *slog.Logger, r *http.Request, mux *httpx.ServeMux) {
	if o.status < http.StatusInternalServerError {
		return
	}
	cause := "none recorded: the handler wrote the status itself"
	if o.cause != nil {
		cause = o.cause.Error()
	}
	level := slog.LevelError
	if o.status != http.StatusInternalServerError {
		// A 502, 503 or 504 is a dependency away or busy, which the answer already says; a 500 is this server's own bug.
		level = slog.LevelWarn
	}
	logger.Log(r.Context(), level, "http request failed", "request_id", o.id, "route", route(r, mux), "status", o.status, "err", cause)
}

// route is the pattern mux matches, or the path under a prefix pattern such as /api/ with tokens hidden: a pattern
// keeps a credential in the path, such as a bot webhook's, out of the log.
func route(r *http.Request, mux *httpx.ServeMux) string {
	if _, pattern := mux.Handler(r); pattern != "" && !strings.HasSuffix(pattern, "/") {
		return pattern
	}
	return r.Method + " " + redact.Tokens(r.URL.Path)
}
