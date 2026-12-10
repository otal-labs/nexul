package httpx

import (
	"io"
	"net/http"
	"strings"
	"time"
)

// What a request's body is given to arrive: BodyGrace of waiting, plus the time its bytes so far take at BodyRate a
// second. An upload on a poor connection is faster; a body that stalls or trickles is not.
const (
	BodyGrace = 30 * time.Second
	BodyRate  = 16 << 10
)

// BodyDeadline cuts off a request whose body stops arriving, on every route but skip's. Without it the server waits
// for a declared body with no limit, before it sends even a refusal, so anyone could hold its connections open.
// Only time spent waiting on the body counts, the deadline moves with the bytes that arrive and is lifted when the
// body ends, so a long upload, a handler that thinks before it reads and a streamed answer are all left alone, and a
// request with no body (a socket's upgrade, a GET) is untouched.
func BodyDeadline(grace time.Duration, skip func(*http.Request) bool, next http.Handler) http.Handler {
	return bodyDeadline{grace: grace, skip: skip, next: next}
}

type bodyDeadline struct {
	grace time.Duration
	skip  func(*http.Request) bool
	next  http.Handler
}

// Routes keeps the wrapped router's routes listed.
func (d bodyDeadline) Routes() []Route { return RoutesOf(d.next) }

func (d bodyDeadline) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength == 0 || r.Body == nil || r.Body == http.NoBody || d.skip(r) {
		d.next.ServeHTTP(w, r)
		return
	}
	body := &timedBody{ReadCloser: r.Body, conn: http.NewResponseController(w), grace: d.grace}
	// A handler that answers without reading leaves the server to wait for the body itself, under this deadline.
	_ = body.conn.SetReadDeadline(time.Now().Add(d.grace))
	r.Body = body
	d.next.ServeHTTP(w, r)
}

// UnderPath skips the requests whose path starts with prefix.
func UnderPath(prefix string) func(*http.Request) bool {
	return func(r *http.Request) bool { return strings.HasPrefix(r.URL.Path, prefix) }
}

// timedBody is a request body whose every read has what is left of its allowance.
type timedBody struct {
	io.ReadCloser
	conn    *http.ResponseController
	grace   time.Duration
	arrived int64
	waited  time.Duration
}

func (b *timedBody) Read(p []byte) (int, error) {
	start := time.Now()
	_ = b.conn.SetReadDeadline(start.Add(b.grace + time.Duration(b.arrived)*time.Second/BodyRate - b.waited))
	n, err := b.ReadCloser.Read(p)
	b.arrived += int64(n)
	b.waited += time.Since(start)
	if err == io.EOF {
		_ = b.conn.SetReadDeadline(time.Time{})
	}
	return n, err
}
