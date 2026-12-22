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

	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/netguard"
	"github.com/otal-labs/nexul/internal/platform/ratelimit"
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
	// UploadWait is the longest a stranger's body may take to arrive unless it keeps coming at uploadRate, before it
	// holds a place or starts its Timeout.
	UploadWait = 30 * time.Second
	// A body gets uploadGrace plus the time its declared length takes at uploadRate bytes a second, so a stalled form
	// is cut in seconds while a few megabytes of images keep the whole UploadWait.
	uploadGrace = 5 * time.Second
	uploadRate  = 32 << 10
	// arrivedRate extends a body's wait for each byte that arrives, the slowest a phone's upload still keeps going.
	arrivedRate = 16 << 10
	// Uploads is how many bodies arrive at once across every route; one more is told to retry.
	Uploads = 16
	// AddressUploads is how many of them one address may hold, so stalling its own shuts nobody else's.
	AddressUploads = 4
	// NetworkUploads is how many one IPv6 /56 may hold, the block one subscriber is given: its /64s together hold
	// half the places, so they leave the other half to everyone else.
	NetworkUploads = Uploads / 2
	// UploadBytes bounds the bodies arriving at once by their declared lengths, which the gate holds in memory whole.
	UploadBytes = 64 << 20
	// NetworkUploadBytes is the share of those bytes one IPv6 /56 may hold.
	NetworkUploadBytes = UploadBytes / 4
)

// Gate admits a stranger's request: one per server, shared by every public route, so a status page and a doc site
// spend the same budget.
type Gate struct {
	// busy holds a place for each public request running now.
	busy chan struct{}
	mu   sync.Mutex
	// limits is by address; behind a proxy that hides addresses everyone shares one.
	limits *ratelimit.Keyed
	// arriving counts the bodies each address is sending now, apart from busy so a slow sender holds none of the
	// reads' places; nets and netBytes count them by IPv6 /56, arrivingAll and bytesAll across everyone.
	arriving    map[string]int
	nets        map[string]int
	netBytes    map[string]int64
	arrivingAll int
	bytesAll    int64
}

func NewGate() *Gate {
	return &Gate{limits: ratelimit.NewKeyed(PerSecond, Burst, addresses), arriving: map[string]int{}, nets: map[string]int{}, netBytes: map[string]int64{},
		busy: make(chan struct{}, Requests)}
}

// Wrap limits the address and the requests reading at once (one more waits up to Wait for a place), bounds the request
// by Timeout, and marks every answer uncached, unindexed and unable to run anything. The place is given back at the answer's first
// byte, so a slow reader's download holds none.
func (g *Gate) Wrap(next http.HandlerFunc) http.HandlerFunc {
	return g.wrap(gated{next: next})
}

// WrapUpload is Wrap for a request with a body of at most maxBytes: the body is read whole within UploadWait before the
// request takes a place or starts its Timeout, so stalled senders shut no other public route.
func (g *Gate) WrapUpload(maxBytes int64, next http.HandlerFunc) http.HandlerFunc {
	return g.wrap(gated{maxBytes: maxBytes, next: next})
}

// WrapPage is Wrap for a page that asks again by itself: its addresses have a budget of their own, named by budget, and
// refused, given the status, answers one that is over it or finds every place taken, so that the page can go on asking.
func (g *Gate) WrapPage(budget string, refused func(w http.ResponseWriter, r *http.Request, status int), next http.HandlerFunc) http.HandlerFunc {
	return g.wrap(gated{budget: budget + " ", refused: refused, next: next})
}

// gated is a route behind the gate.
type gated struct {
	maxBytes int64
	// budget sets the route's addresses apart from the other routes'.
	budget  string
	refused func(w http.ResponseWriter, r *http.Request, status int)
	next    http.HandlerFunc
}

func (t gated) refuse(w http.ResponseWriter, r *http.Request, retryAfter, msg string, status int) {
	w.Header().Set("Retry-After", retryAfter)
	if t.refused != nil {
		t.refused(w, r, status)
		return
	}
	RefuseUnread(w, r, msg, status)
}

func (g *Gate) wrap(t gated) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		hdr := w.Header()
		hdr.Set("Cache-Control", "no-store")
		hdr.Set("X-Robots-Tag", "noindex, nofollow")
		hdr.Set("X-Content-Type-Options", "nosniff")
		// Not no-referrer: under it a browser posts a page's own form with "Origin: null", which reads as another site's.
		hdr.Set("Referrer-Policy", "same-origin")
		hdr.Set("Content-Security-Policy", "default-src 'none'; img-src 'self' https:; style-src 'unsafe-inline'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
		addr := httpx.LimitKey(httpx.ClientAddr(r))
		if !g.limits.Of(t.budget + addr).Allow() {
			t.refuse(w, r, "10", "Too many requests from here; try again in a moment.", http.StatusTooManyRequests)
			return
		}
		if t.maxBytes > 0 && !g.readBody(w, r, addr, t.maxBytes) {
			return
		}
		wait := time.NewTimer(Wait)
		defer wait.Stop()
		select {
		case g.busy <- struct{}{}:
		case <-r.Context().Done():
			return
		case <-wait.C:
			t.refuse(w, r, "2", "Busy; try again in a moment.", http.StatusServiceUnavailable)
			return
		}
		held := &placeWriter{ResponseWriter: w, release: func() { <-g.busy }}
		defer held.free()
		ctx, cancel := context.WithTimeout(r.Context(), Timeout)
		defer cancel()
		t.next(held, r.WithContext(ctx))
	}
}

// readBody replaces r's body with its bytes read whole, or answers why not: too many arriving at once from addr or
// from everyone, too large, or too slow.
func (g *Gate) readBody(w http.ResponseWriter, r *http.Request, addr string, maxBytes int64) bool {
	if r.ContentLength < 0 || r.ContentLength > maxBytes {
		RefuseUnread(w, r, "The request is too large.", http.StatusRequestEntityTooLarge)
		return false
	}
	net := networkKey(httpx.ClientAddr(r))
	switch g.arrive(addr, net, r.ContentLength) {
	case overShare:
		w.Header().Set("Retry-After", "5")
		RefuseUnread(w, r, "Too many requests from here; try again in a moment.", http.StatusTooManyRequests)
		return false
	case overGate:
		w.Header().Set("Retry-After", "5")
		RefuseUnread(w, r, "Busy; try again in a moment.", http.StatusServiceUnavailable)
		return false
	}
	defer g.leave(addr, net, r.ContentLength)
	body, err := readWhole(w, r, maxBytes)
	if err != nil {
		RefuseUnread(w, r, "The request did not arrive whole in time.", http.StatusRequestTimeout)
		return false
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	return true
}

// RefuseUnread answers a request whose body was not read whole and gives its connection up: the server would
// otherwise wait for the rest of the body, before the answer and again after it, for as long as the sender stalls.
func RefuseUnread(w http.ResponseWriter, r *http.Request, msg string, code int) {
	if r.ContentLength != 0 {
		w.Header().Set("Connection", "close")
		_ = http.NewResponseController(w).SetReadDeadline(time.Now()) //nolint:errcheck // a writer that cannot take a deadline still closes the connection after the answer
	}
	http.Error(w, msg, code)
}

// readWhole reads the body under a deadline that moves with what has arrived.
func readWhole(w http.ResponseWriter, r *http.Request, maxBytes int64) ([]byte, error) {
	// The gate's rule is the tighter one: it replaces the server's own for this body (ADR 0322).
	httpx.OwnBodyDeadline(r)
	rc := http.NewResponseController(w)
	src := http.MaxBytesReader(w, r.Body, maxBytes)
	start := time.Now()
	var body bytes.Buffer
	chunk := make([]byte, 32<<10)
	for {
		_ = rc.SetReadDeadline(start.Add(allowance(r.ContentLength, int64(body.Len())))) //nolint:errcheck // a connection that cannot take a deadline is read under the server's own timeouts
		n, err := src.Read(chunk)
		body.Write(chunk[:n])
		if err == io.EOF {
			_ = rc.SetReadDeadline(time.Time{}) //nolint:errcheck // a connection that cannot take a deadline never had one
			return body.Bytes(), nil
		}
		if err != nil {
			return nil, err
		}
	}
}

// allowance is how long a body may take so far: uploadWait for its declared length, plus the bytes that have arrived
// at arrivedRate, so a steady upload on a poor connection is not cut at UploadWait while a stalled one is.
func allowance(declared, arrived int64) time.Duration {
	return uploadWait(declared) + time.Duration(arrived)*time.Second/arrivedRate
}

// uploadWait is how long a body of length bytes may take to arrive.
func uploadWait(length int64) time.Duration {
	return min(UploadWait, uploadGrace+time.Duration(length)*time.Second/uploadRate)
}

// Why a body may not start arriving: past its address's or network's share, or past the gate's.
const (
	admitted = iota
	overShare
	overGate
)

// arrive counts a body of size bytes from addr, in IPv6 network net ("" for IPv4), unless that passes a share.
func (g *Gate) arrive(addr, net string, size int64) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.arriving[addr] >= AddressUploads || net != "" && (g.nets[net] >= NetworkUploads || g.netBytes[net]+size > NetworkUploadBytes) {
		return overShare
	}
	if g.arrivingAll >= Uploads || g.bytesAll+size > UploadBytes {
		return overGate
	}
	g.arriving[addr]++
	g.arrivingAll++
	g.bytesAll += size
	if net != "" {
		g.nets[net]++
		g.netBytes[net] += size
	}
	return admitted
}

// leave counts out a body arrive admitted.
func (g *Gate) leave(addr, net string, size int64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.arrivingAll--
	g.bytesAll -= size
	if g.arriving[addr]--; g.arriving[addr] <= 0 {
		delete(g.arriving, addr)
	}
	if net == "" {
		return
	}
	g.netBytes[net] -= size
	if g.nets[net]--; g.nets[net] <= 0 {
		delete(g.nets, net)
		delete(g.netBytes, net)
	}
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

// networkKey is the IPv6 /56 addr is in, the block one subscriber is given, or "" for an IPv4 address.
func networkKey(addr string) string {
	ip, err := netip.ParseAddr(addr)
	if err != nil || netguard.Plain(ip).Is4() {
		return ""
	}
	p, err := ip.Prefix(56)
	if err != nil {
		return ""
	}
	return p.String()
}
