// Package publicweb is what every route a stranger reads shares: one budget per address, one ceiling of requests
// reading at once across the instance, and the headers that keep an answer uncached and unable to run anything
// (ADR 0255).
package publicweb

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/netip"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/otal-labs/nexul/internal/platform/httpx"
)

// What one address may ask of every public route together: a reader's page views and an agent's reads, never a crawl
// of the instance.
const (
	PerSecond = 5
	Burst     = 60
	Timeout   = 10 * time.Second
	// addresses bounds the limiter's memory; past it the counts start again.
	addresses = 10000
	// Requests is how many public requests run at once across every route and reader, so strangers together hold at
	// most this many of the database's 8 connections and a few pages' worth of memory.
	Requests = 4
	// Wait is how long a request waits for one of those places before it is told to retry.
	Wait = 2 * time.Second
	// UploadWait is the longest a stranger's body may take to arrive, before it holds a place or starts its Timeout.
	UploadWait = 30 * time.Second
	// A body gets uploadGrace plus the time its declared length takes at uploadRate bytes a second, so a stalled form
	// is cut in seconds while a few megabytes of images keep the whole UploadWait.
	uploadGrace = 5 * time.Second
	uploadRate  = 32 << 10
	// Uploads is how many bodies arrive at once across every route; one more is told to retry.
	Uploads = 16
	// AddressUploads is how many of them one address may hold, so stalling its own shuts nobody else's.
	AddressUploads = 4
)

// Gate admits a stranger's request: one per server, shared by every public route, so a status page and a doc site
// spend the same budget.
type Gate struct {
	// busy holds a place for each public request running now.
	busy chan struct{}
	// uploads holds a place for each body arriving now, apart from busy so a slow sender holds none of the reads'.
	uploads chan struct{}
	mu      sync.Mutex
	// shortcut: in memory in one process, so a restart forgets the counts; behind a proxy that hides addresses everyone shares one.
	limits map[string]*rate.Limiter
	// arriving counts the bodies each address is sending now.
	arriving map[string]int
}

func NewGate() *Gate {
	return &Gate{limits: map[string]*rate.Limiter{}, arriving: map[string]int{}, busy: make(chan struct{}, Requests), uploads: make(chan struct{}, Uploads)}
}

// Wrap limits the address and the requests reading at once (one more waits up to Wait for a place), bounds the request
// by Timeout, and marks every answer uncached, unindexed and unable to run anything. The place is given back at the answer's first
// byte, so a slow reader's download holds none.
func (g *Gate) Wrap(next http.HandlerFunc) http.HandlerFunc {
	return g.wrap(0, next)
}

// WrapUpload is Wrap for a request with a body of at most maxBytes: the body is read whole within UploadWait before the
// request takes a place or starts its Timeout, so stalled senders shut no other public route.
func (g *Gate) WrapUpload(maxBytes int64, next http.HandlerFunc) http.HandlerFunc {
	return g.wrap(maxBytes, next)
}

func (g *Gate) wrap(maxBytes int64, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		hdr := w.Header()
		hdr.Set("Cache-Control", "no-store")
		hdr.Set("X-Robots-Tag", "noindex, nofollow")
		hdr.Set("X-Content-Type-Options", "nosniff")
		hdr.Set("Referrer-Policy", "no-referrer")
		hdr.Set("Content-Security-Policy", "default-src 'none'; img-src 'self' https:; style-src 'unsafe-inline'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
		addr := LimitKey(httpx.ClientAddr(r))
		if !g.allow(addr) {
			hdr.Set("Retry-After", "10")
			http.Error(w, "Too many requests from here; try again in a moment.", http.StatusTooManyRequests)
			return
		}
		if maxBytes > 0 && !g.readBody(w, r, addr, maxBytes) {
			return
		}
		wait := time.NewTimer(Wait)
		defer wait.Stop()
		select {
		case g.busy <- struct{}{}:
		case <-r.Context().Done():
			return
		case <-wait.C:
			hdr.Set("Retry-After", "2")
			http.Error(w, "Busy; try again in a moment.", http.StatusServiceUnavailable)
			return
		}
		held := &placeWriter{ResponseWriter: w, release: func() { <-g.busy }}
		defer held.free()
		ctx, cancel := context.WithTimeout(r.Context(), Timeout)
		defer cancel()
		next(held, r.WithContext(ctx))
	}
}

// readBody replaces r's body with its bytes read whole, or answers why not: too many arriving at once from addr or
// from everyone, too large, or too slow.
func (g *Gate) readBody(w http.ResponseWriter, r *http.Request, addr string, maxBytes int64) bool {
	if r.ContentLength < 0 || r.ContentLength > maxBytes {
		http.Error(w, "The request is too large.", http.StatusRequestEntityTooLarge)
		return false
	}
	if !g.arrive(addr, 1) {
		w.Header().Set("Retry-After", "5")
		http.Error(w, "Too many requests from here; try again in a moment.", http.StatusTooManyRequests)
		return false
	}
	defer g.arrive(addr, -1)
	select {
	case g.uploads <- struct{}{}:
		defer func() { <-g.uploads }()
	default:
		w.Header().Set("Retry-After", "5")
		http.Error(w, "Busy; try again in a moment.", http.StatusServiceUnavailable)
		return false
	}
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(uploadWait(r.ContentLength)))
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBytes))
	_ = rc.SetReadDeadline(time.Time{})
	if err != nil {
		http.Error(w, "The request did not arrive whole in time.", http.StatusRequestTimeout)
		return false
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	return true
}

// uploadWait is how long a body of length bytes may take to arrive.
func uploadWait(length int64) time.Duration {
	return min(UploadWait, uploadGrace+time.Duration(length)*time.Second/uploadRate)
}

// arrive counts a body of addr starting (1) or done (-1), refusing one past AddressUploads.
func (g *Gate) arrive(addr string, n int) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if n > 0 && g.arriving[addr] >= AddressUploads {
		return false
	}
	g.arriving[addr] += n
	if g.arriving[addr] <= 0 {
		delete(g.arriving, addr)
	}
	return true
}

func (g *Gate) allow(addr string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	l, ok := g.limits[addr]
	if !ok {
		if len(g.limits) >= addresses {
			g.limits = map[string]*rate.Limiter{}
		}
		l = rate.NewLimiter(PerSecond, Burst)
		g.limits[addr] = l
	}
	return l.Allow()
}

// placeWriter gives its request's place back at the first byte of the answer: the reads are done by then, and a slow
// reader's download must not hold a place every route shares.
type placeWriter struct {
	http.ResponseWriter
	release func()
	once    sync.Once
}

func (p *placeWriter) free() { p.once.Do(p.release) }

func (p *placeWriter) WriteHeader(code int) {
	p.free()
	p.ResponseWriter.WriteHeader(code)
}

func (p *placeWriter) Write(b []byte) (int, error) {
	p.free()
	return p.ResponseWriter.Write(b)
}

// Unwrap lets http.NewResponseController reach the connection beneath.
func (p *placeWriter) Unwrap() http.ResponseWriter { return p.ResponseWriter }

// Flush lets a streamed answer through the place's wrapper.
func (p *placeWriter) Flush() {
	if f, ok := p.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// LimitKey is whose budget a request spends: its IPv4 address, or its IPv6 /64, which one subscriber holds whole.
func LimitKey(addr string) string {
	ip, err := netip.ParseAddr(addr)
	if err != nil || ip.Unmap().Is4() {
		return addr
	}
	p, err := ip.Prefix(64)
	if err != nil {
		return addr
	}
	return p.String()
}
