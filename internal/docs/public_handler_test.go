package docs

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// One address spends one budget across every public route, an IPv6 /64 counts as one address, and another address
// keeps its own: a stranger can't lock out other readers, nor get a fresh budget per IPv6 address.
func TestPublicRoutes_LimitEachAddressAcrossEverySite(t *testing.T) {
	h := NewPublicHandler(NewService(nil, nil, nil), slog.New(slog.NewTextHandler(io.Discard, nil))).Routes()
	get := func(addr, path string) int {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.RemoteAddr = addr
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	site := func(i int) string { return "/pub/" + strings.Repeat(string(rune('A'+i%26)), 22) + "/llms.txt" }
	for i := range publicBurst {
		assert.Equal(t, http.StatusNotFound, get("[2001:db8::1]:1", site(i)), "within the burst a missing site is simply not found")
	}
	assert.Equal(t, http.StatusTooManyRequests, get("[2001:db8::2]:1", site(0)), "another address in the same /64 shares the budget")
	assert.Equal(t, http.StatusNotFound, get("[2001:db8:0:1::1]:1", site(0)), "the next /64 has its own")
	assert.Equal(t, http.StatusNotFound, get("203.0.113.7:1", site(0)), "and so does an IPv4 reader")
}

// Strangers together never run more than publicRequests requests at once, but one more waits for a place rather than
// being refused, so a page's images all load; it is refused only after waiting publicWait. A place is held for the
// reads, not while a slow reader downloads the answer, so four slow downloads never hold every site.
func TestPublicRoutes_CapTheRequestsRunningAtOnce(t *testing.T) {
	svc := NewService(nil, nil, nil)
	svc.SetPublishing(Publishing{Repo: twentyOneGuides()})
	ph := NewPublicHandler(svc, slog.New(slog.NewTextHandler(io.Discard, nil)))
	h := ph.Routes()
	get := func(w http.ResponseWriter, addr string) {
		r := httptest.NewRequest(http.MethodGet, "/pub/"+strings.Repeat("A", 22)+"/llms.txt", nil)
		r.RemoteAddr = addr
		h.ServeHTTP(w, r)
	}
	code := func(addr string) int {
		w := httptest.NewRecorder()
		get(w, addr)
		return w.Code
	}

	for range publicRequests {
		ph.busy <- struct{}{}
	}
	go func() {
		time.Sleep(50 * time.Millisecond)
		<-ph.busy
	}()
	assert.Equal(t, http.StatusOK, code("203.0.113.8:1"), "a request waits for a place freed while it waits")
	ph.busy <- struct{}{}
	start := time.Now()
	assert.Equal(t, http.StatusServiceUnavailable, code("203.0.113.9:1"), "and is refused only once the wait runs out")
	assert.GreaterOrEqual(t, time.Since(start), publicWait)
	for range publicRequests {
		<-ph.busy
	}

	unblock := make(chan struct{})
	var started sync.WaitGroup
	for i := range publicRequests {
		started.Add(1)
		go get(&slowWriter{ResponseRecorder: httptest.NewRecorder(), writing: &started, unblock: unblock}, fmt.Sprintf("198.51.100.%d:1", i+1))
	}
	started.Wait()
	start = time.Now()
	assert.Equal(t, http.StatusOK, code("203.0.113.10:1"), "four slow downloads hold no place")
	assert.Less(t, time.Since(start), publicWait)
	close(unblock)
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

// A stranger's query is cut before it reaches SQL: at most 8 words of 2 characters or more from its first 200
// characters, so a long query of one-letter words is no search at all.
func TestSearchWords_CapTheQueryBeforeSQL(t *testing.T) {
	assert.Empty(t, searchWords(strings.Repeat("a ", 1040)))
	assert.Equal(t, []string{"ab", "cd", "ef", "gh", "ij", "kl", "mn", "op"}, searchWords("ab cd x ef gh ij kl mn op qr st"))
	assert.Empty(t, searchWords(strings.Repeat(" ", 200)+"never read"), "nothing past 200 characters")
	assert.Equal(t, []string{"stall"}, searchWords("Stall!"))
}
