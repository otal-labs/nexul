package logging

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"runtime/debug"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/redact"
)

// RequestIDHeader carries a request's id on its answer, so a person can quote it and the one log line be found.
const RequestIDHeader = "X-Request-Id"

const (
	// slowRequest is how long a request takes before its line is written without sampling.
	slowRequest = time.Second
	// sampleRate is how many quick, successful requests one written line stands for.
	sampleRate = 10
	// gateway is the prefix of the routes a caller signs in to, so a path under it is no credential of its own.
	gateway = "/api/"
	// clientLeft is the status of a request whose client left before its answer, the one nginx gives it.
	clientLeft = 499
)

// Observe gives each request an id (its trace id, on the context and the answer) and writes at most one line when it
// ends (ADR 0595): for an answer of 500 or more an error with the cause WriteError was given, for a panic its stack, and
// for any other an info line with how long it took, sampled when it was quick and went well. A body its deadline cut has one
// more. A panic before the answer started is answered with the 500 envelope; the server stays up either way. A route
// whose pattern is in quiet gets a line only when it fails.
func Observe(logger *slog.Logger, mux *httpx.ServeMux, quiet ...string) http.Handler {
	return httpx.WithRoutes(http.HandlerFunc(newRequestLog(logger, mux, quiet).serve), mux.Routes())
}

// requestLog writes the line of each request mux serves.
type requestLog struct {
	logger *slog.Logger
	mux    *httpx.ServeMux
	quiet  []string
	// Anyone can cause a line of each kind, so each has a bound, and a flood of one leaves the others theirs.
	slow, refused, quick, cut Occasional
	// sampled picks the quick requests that get a line.
	sampled func() bool
}

func newRequestLog(logger *slog.Logger, mux *httpx.ServeMux, quiet []string) *requestLog {
	return &requestLog{
		logger: logger, mux: mux, quiet: quiet,
		slow: Occasional{PerSecond: 100}, refused: Occasional{PerSecond: 5}, quick: Occasional{PerSecond: 5}, cut: Occasional{PerSecond: 5},
		sampled: func() bool { return rand.N(sampleRate) == 0 },
	}
}

func (l *requestLog) serve(w http.ResponseWriter, r *http.Request) {
	id := NewTraceID()
	w.Header().Set(RequestIDHeader, id)
	o := &observed{ResponseWriter: w, id: id, start: time.Now()}
	httpx.OnBodyCut(r, func(arrived int64, waited time.Duration) { o.cut.Store(&bodyCut{arrived, waited}) })
	r = r.WithContext(CtxWithTraceID(r.Context(), id))
	defer o.finish(l, r)
	l.mux.ServeHTTP(o, r)
}

// answered writes the line of a request that ended without a panic.
func (l *requestLog) answered(o *observed, r *http.Request) {
	took, status := time.Since(o.start), cmp.Or(o.status, http.StatusOK)
	if errors.Is(o.cause, context.Canceled) && errors.Is(r.Context().Err(), context.Canceled) {
		status = clientLeft
	}
	if status >= http.StatusInternalServerError && !o.intended {
		l.failed(o, r, took)
		return
	}
	// A socket or an event stream lasts as long as its client stays, which says nothing about how slow the route is.
	if o.hijacked != nil || strings.HasPrefix(o.Header().Get("Content-Type"), "text/event-stream") {
		return
	}
	bound, rate := &l.quick, sampleRate
	switch {
	case took >= slowRequest:
		bound, rate = &l.slow, 1
	case status >= http.StatusBadRequest:
		bound, rate = &l.refused, 1
	case !l.sampled():
		return
	}
	pattern := l.pattern(o, r)
	if slices.Contains(l.quiet, pattern) {
		return
	}
	bound.Do(func(suppressed int) {
		l.logger.InfoContext(r.Context(), "http request", "request_id", o.id, "route", methodAnd(pattern, r), "status", status,
			"duration", took, "sample_rate", rate, "suppressed", suppressed)
	})
}

// pattern is the innermost one r matched, or the prefix when nothing under it did.
func (l *requestLog) pattern(o *observed, r *http.Request) string {
	if o.pattern != "" {
		return o.pattern
	}
	// A nested mux with no match clears the pattern of the request it shares with the outer one.
	_, pattern := l.mux.Handler(r)
	return pattern
}

// methods are the ones a line names: a request may make up any other, as long as a header may be.
var methods = []string{
	http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete,
	http.MethodOptions, http.MethodConnect, http.MethodTrace,
}

// methodAnd is pattern with r's method in front when it names none. The path never stands in for the pattern, since a
// path can hold a token, an address or a file's name.
func methodAnd(pattern string, r *http.Request) string {
	if strings.Contains(pattern, " ") {
		return pattern
	}
	if !slices.Contains(methods, r.Method) {
		return "OTHER " + pattern
	}
	return r.Method + " " + pattern
}

// observed is the writer Observe hands down; httpx.WriteError finds it through Unwrap to leave the cause.
type observed struct {
	http.ResponseWriter
	id       string
	start    time.Time
	pattern  string
	status   int
	cause    error
	hijacked net.Conn
	// intended is that an answer of 500 or more is no failure.
	intended bool
	// cut is atomic because a proxy reads the body on a goroutine of its own.
	cut atomic.Pointer[bodyCut]
}

// bodyCut is how much of a request's body arrived, and how long it was waited for, when its deadline cut it.
type bodyCut struct {
	arrived int64
	waited  time.Duration
}

func (o *observed) WriteHeader(status int) {
	// An informational answer comes before the real one; 101 is the real one.
	if o.status == 0 && (status >= http.StatusOK || status == http.StatusSwitchingProtocols) {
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

// NoteIntended marks the answer as the feature working, whatever its status.
func (o *observed) NoteIntended() { o.intended = true }

// NotePattern keeps the first pattern it is given, the innermost mux's, for the request's log line.
func (o *observed) NotePattern(pattern string) {
	if o.pattern == "" {
		o.pattern = pattern
	}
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

func (o *observed) finish(l *requestLog, r *http.Request) {
	p := recover()
	if c := o.cut.Load(); c != nil {
		l.cut.Do(func(suppressed int) {
			l.logger.WarnContext(r.Context(), "request body cut", "request_id", o.id, "route", methodAnd(l.pattern(o, r), r), "client", httpx.ClientAddr(r),
				"arrived", c.arrived, "waited", c.waited.Round(time.Millisecond), "suppressed", suppressed)
		})
	}
	if p == nil {
		l.answered(o, r)
		return
	}
	if err, ok := p.(error); ok && errors.Is(err, http.ErrAbortHandler) {
		panic(p)
	}
	l.failure(o, r).Error("http handler panicked", "duration", time.Since(o.start), "panic", redact.Tokens(fmt.Sprint(p)), "stack", string(debug.Stack()))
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

func (l *requestLog) failed(o *observed, r *http.Request, took time.Duration) {
	cause := "none recorded: the handler wrote the status itself"
	if o.cause != nil {
		cause = redact.Tokens(o.cause.Error())
	}
	level := slog.LevelError
	if o.status != http.StatusInternalServerError {
		// A 502, 503 or 504 is a dependency away or busy, which the answer already says; a 500 is this server's own bug.
		level = slog.LevelWarn
	}
	l.failure(o, r).Log(r.Context(), level, "http request failed", "status", o.status, "duration", took, "err", cause)
}

// failure is the logger of a failed request's line: the route an ordinary line names and, when the gateway matched a whole
// route, the path with tokens hidden, since a failure is looked up by its record. Any other path may be a credential, such
// as a share link's, or a bot webhook's sent with a method that only the gateway's prefix takes.
func (l *requestLog) failure(o *observed, r *http.Request) *slog.Logger {
	pattern := l.pattern(o, r)
	log := l.logger.With("request_id", o.id, "route", methodAnd(pattern, r))
	if _, top := l.mux.Handler(r); top != gateway || strings.HasSuffix(pattern, "/") {
		return log
	}
	return log.With("path", redact.Tokens(r.URL.Path))
}
