package httpx

import (
	"compress/gzip"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

const (
	// compressFrom is the smallest body worth compressing: a shorter one fits the packet its headers go out in.
	compressFrom = 1 << 10
	// compressAtOnce bounds the answers the server is compressing, each holding about 0.7 MB for as long as its client
	// takes to read it; one past it goes out plain rather than wait.
	compressAtOnce = 32
)

var gzipWriters = sync.Pool{New: func() any {
	zw, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed) //nolint:errcheck // the level is a valid one
	return zw
}}

// Compress gzips the JSON answers of next for a client that takes gzip. Not every way to an instance passes a proxy that
// does, and an MCP answer says no-transform, which forbids one to. Anything else goes through untouched, as does an answer
// that names its own length or encoding: a socket, an event stream, a download.
func Compress(next http.Handler) http.Handler { return compressWithin(compressSlots, next) }

// compressSlots is shared by every handler Compress wraps, so the bound is the server's.
var compressSlots = make(chan struct{}, compressAtOnce)

func compressWithin(slots chan struct{}, next http.Handler) http.Handler {
	return WithRoutes(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := &compressed{ResponseWriter: w, slots: slots, takes: r.Method != http.MethodHead && AcceptsGzip(r)}
		defer c.release()
		next.ServeHTTP(c, r)
		// Not deferred: a panic must leave the gzip stream open, or a cut answer reads as a whole one.
		c.finish()
	}), RoutesOf(next))
}

// AcceptsGzip reports whether r's client takes a gzipped answer.
func AcceptsGzip(r *http.Request) bool {
	for _, header := range r.Header.Values("Accept-Encoding") {
		for coding := range strings.SplitSeq(header, ",") {
			name, params, _ := strings.Cut(coding, ";")
			if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
				continue
			}
			q, weighted := strings.CutPrefix(strings.ToLower(strings.TrimSpace(params)), "q=")
			weight, err := strconv.ParseFloat(q, 64)
			return !weighted || err == nil && weight > 0
		}
	}
	return false
}

// compressed holds an answer's status until its first byte, whose write says whether the body is worth compressing. It
// never holds a byte back.
type compressed struct {
	http.ResponseWriter
	slots chan struct{}
	// takes is whether the client takes gzip.
	takes  bool
	status int
	sent   bool
	slot   bool
	zw     *gzip.Writer
}

func (c *compressed) Unwrap() http.ResponseWriter { return c.ResponseWriter }

func (c *compressed) WriteHeader(status int) {
	if c.sent {
		// net/http says in the logs that a handler sent a second status.
		c.ResponseWriter.WriteHeader(status)
		return
	}
	if c.status != 0 {
		c.send()
		c.ResponseWriter.WriteHeader(status)
		return
	}
	// An informational answer is followed by the real one, except 101, after which the connection is taken over.
	if status < http.StatusOK {
		c.sent = status == http.StatusSwitchingProtocols
		c.ResponseWriter.WriteHeader(status)
		return
	}
	c.status = status
	if status == http.StatusNoContent || status == http.StatusNotModified {
		c.send()
	}
}

func (c *compressed) Write(b []byte) (int, error) {
	if !c.sent {
		c.choose(len(b))
		c.send()
	}
	if c.zw != nil {
		return c.zw.Write(b)
	}
	return c.ResponseWriter.Write(b)
}

func (c *compressed) Flush() {
	if !c.sent {
		c.send()
	}
	if c.zw != nil {
		_ = c.zw.Flush() //nolint:errcheck // a failed write only means the client went away
	}
	_ = http.NewResponseController(c.ResponseWriter).Flush() //nolint:errcheck // a writer that cannot flush sends at the end instead
}

// choose starts the gzip stream when an answer whose first write is n bytes is worth one.
func (c *compressed) choose(n int) {
	h := c.Header()
	kind, _, _ := strings.Cut(h.Get("Content-Type"), ";")
	if strings.TrimSpace(kind) != "application/json" || h.Get("Content-Encoding") != "" || h.Get("Content-Length") != "" {
		return
	}
	h.Add("Vary", "Accept-Encoding")
	if !c.takes || n < compressFrom {
		return
	}
	select {
	case c.slots <- struct{}{}:
		c.slot = true
	default:
		return
	}
	h.Set("Content-Encoding", "gzip")
	allowTransform(h)
	c.zw, _ = gzipWriters.Get().(*gzip.Writer)
	c.zw.Reset(c.ResponseWriter)
}

// allowTransform takes no-transform out of a packed answer's Cache-Control. A proxy such as Cloudflare asks for gzip whatever
// its own client takes, and no-transform would forbid it to unpack the answer for a client that takes none.
func allowTransform(h http.Header) {
	var kept []string
	for directive := range strings.SplitSeq(strings.Join(h.Values("Cache-Control"), ","), ",") {
		if d := strings.TrimSpace(directive); d != "" && !strings.EqualFold(d, "no-transform") {
			kept = append(kept, d)
		}
	}
	h.Del("Cache-Control")
	if len(kept) > 0 {
		h.Set("Cache-Control", strings.Join(kept, ", "))
	}
}

// send writes the held status, 200 when the handler named none, as net/http would.
func (c *compressed) send() {
	c.sent = true
	if c.status != 0 {
		c.ResponseWriter.WriteHeader(c.status)
	}
}

// finish ends the answer of a handler that returned.
func (c *compressed) finish() {
	if !c.sent && c.status != 0 {
		c.send()
	}
	if c.zw == nil {
		return
	}
	_ = c.zw.Close() //nolint:errcheck // a failed write only means the client went away
	c.zw.Reset(io.Discard)
	gzipWriters.Put(c.zw)
	c.zw = nil
}

func (c *compressed) release() {
	if c.slot {
		<-c.slots
	}
}
