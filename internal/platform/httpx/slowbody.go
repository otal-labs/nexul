package httpx

import (
	"io"
	"net/http"
	"time"
)

// What a request's body is given to arrive: BodyGrace of waiting, plus the time its bytes so far take at BodyRate a
// second. An upload on a poor connection is faster; a body that stalls or trickles is not.
const (
	BodyGrace = 30 * time.Second
	BodyRate  = 16 << 10
	// BodyCeiling is the most a body may wait in all, however it keeps arriving: a 32 MB save at 64 KB a second fits.
	BodyCeiling = 10 * time.Minute
)

// BodyDeadline cuts off a request whose body stops arriving, on every route. Without it the server waits for a
// declared body with no limit, before it sends even a refusal, so anyone could hold its connections open. Only time
// spent waiting on the body counts, the deadline moves with the bytes that arrive and is lifted when the body ends, so
// a long upload, a handler that thinks before it reads and a streamed answer are all left alone, and a request with no
// body (a socket's upgrade, a GET) is untouched. A handler with a tighter rule of its own takes over with OwnBodyDeadline.
func BodyDeadline(grace time.Duration, next http.Handler) http.Handler {
	return bodyDeadline{grace: grace, ceiling: BodyCeiling, next: next}
}

type bodyDeadline struct {
	grace   time.Duration
	ceiling time.Duration
	next    http.Handler
}

// Routes keeps the wrapped router's routes listed.
func (d bodyDeadline) Routes() []Route { return RoutesOf(d.next) }

func (d bodyDeadline) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength == 0 || r.Body == nil || r.Body == http.NoBody {
		d.next.ServeHTTP(w, r)
		return
	}
	body := &timedBody{ReadCloser: r.Body, conn: http.NewResponseController(w), grace: d.grace, ceiling: d.ceiling}
	// A handler that answers without reading leaves the server to wait for the body itself, under this deadline.
	_ = body.conn.SetReadDeadline(time.Now().Add(d.grace))
	r.Body = body
	d.next.ServeHTTP(w, r)
}

// OwnBodyDeadline hands the body's read deadline to the caller, which sets its own from then on, so one rule holds on
// one request. The caller must set one before it reads.
func OwnBodyDeadline(r *http.Request) {
	if b, ok := r.Body.(*timedBody); ok {
		b.owned = true
	}
}

// timedBody is a request body whose every read has what is left of its allowance.
type timedBody struct {
	io.ReadCloser
	conn    *http.ResponseController
	grace   time.Duration
	ceiling time.Duration
	arrived int64
	waited  time.Duration
	owned   bool
}

func (b *timedBody) Read(p []byte) (int, error) {
	if b.owned {
		return b.ReadCloser.Read(p)
	}
	start := time.Now()
	// What its bytes have earned, never past the ceiling, and never more than the grace without a byte arriving.
	left := min(b.grace+time.Duration(b.arrived)*time.Second/BodyRate, b.ceiling) - b.waited
	_ = b.conn.SetReadDeadline(start.Add(min(left, b.grace)))
	n, err := b.ReadCloser.Read(p)
	b.arrived += int64(n)
	b.waited += time.Since(start)
	if err == io.EOF {
		_ = b.conn.SetReadDeadline(time.Time{})
	}
	return n, err
}
