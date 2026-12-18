package publicweb

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
)

// One address spends one budget across every public route, an IPv6 /64 counts as one address, and another address
// keeps its own: a stranger can't lock out other readers, nor get a fresh budget per IPv6 address.
func TestGate_LimitsEachAddressAcrossEveryRoute(t *testing.T) {
	g := NewGate()
	missing := g.Wrap(func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) })
	get := func(addr, path string) int {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.RemoteAddr = addr
		w := httptest.NewRecorder()
		missing(w, r)
		return w.Code
	}
	for i := range Burst {
		assert.Equal(t, http.StatusNotFound, get("[2001:db8::1]:1", fmt.Sprintf("/pub/%d", i)), "within the burst a missing page is simply not found")
	}
	assert.Equal(t, http.StatusTooManyRequests, get("[2001:db8::2]:1", "/pub/status/x"), "another address in the same /64 shares the budget")
	assert.Equal(t, http.StatusNotFound, get("[2001:db8:0:1::1]:1", "/pub/0"), "the next /64 has its own")
	assert.Equal(t, http.StatusNotFound, get("203.0.113.7:1", "/pub/0"), "and so does an IPv4 reader")
}

// Strangers together never run more than Requests requests at once, but one more waits for a place rather than being
// refused, so a page's images all load; it is refused only after waiting Wait. A place is held for the reads, not while
// a slow reader downloads the answer, so four slow downloads never hold every route.
func TestGate_CapsTheRequestsRunningAtOnce(t *testing.T) {
	// In a bubble the wait for a place runs on the virtual clock, so its length is exact and costs nothing.
	synctest.Test(t, func(t *testing.T) {
		g := NewGate()
		ok := g.Wrap(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) }) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		get := func(w http.ResponseWriter, addr string) {
			r := httptest.NewRequest(http.MethodGet, "/pub/status/x", nil)
			r.RemoteAddr = addr
			ok(w, r)
		}
		code := func(addr string) int {
			w := httptest.NewRecorder()
			get(w, addr)
			return w.Code
		}

		for range Requests {
			g.busy <- struct{}{}
		}
		go func() {
			time.Sleep(50 * time.Millisecond)
			<-g.busy
		}()
		assert.Equal(t, http.StatusOK, code("203.0.113.8:1"), "a request waits for a place freed while it waits")
		g.busy <- struct{}{}
		start := time.Now()
		assert.Equal(t, http.StatusServiceUnavailable, code("203.0.113.9:1"), "and is refused only once the wait runs out")
		assert.GreaterOrEqual(t, time.Since(start), Wait)
		for range Requests {
			<-g.busy
		}

		unblock := make(chan struct{})
		var started sync.WaitGroup
		for i := range Requests {
			started.Add(1)
			go get(&slowWriter{ResponseRecorder: httptest.NewRecorder(), writing: &started, unblock: unblock}, fmt.Sprintf("198.51.100.%d:1", i+1))
		}
		started.Wait()
		start = time.Now()
		assert.Equal(t, http.StatusOK, code("203.0.113.10:1"), "four slow downloads hold no place")
		assert.Less(t, time.Since(start), Wait)
		close(unblock)
	})
}

// slowWriter is a reader whose connection takes the answer slowly: its first write blocks until unblocked.
type slowWriter struct {
	*httptest.ResponseRecorder
	writing *sync.WaitGroup
	unblock chan struct{}
	once    sync.Once
}

func (w *slowWriter) Write(b []byte) (int, error) {
	w.once.Do(w.writing.Done)
	<-w.unblock
	return w.ResponseRecorder.Write(b)
}
