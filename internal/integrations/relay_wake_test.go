package integrations

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/wake"
)

const relayFallback = 5 * time.Second

// queueStore is a DeliveryStore whose queue a test fills; it counts every read of the queue.
type queueStore struct {
	DeliveryStore
	mu        sync.Mutex
	due       []*Delivery
	reads     int
	delivered []string
	nextErr   error
	markErr   error
	// duringDue runs once, after the first read of the queue, as a commit that lands while the relay delivers.
	duringDue func()
}

func (q *queueStore) Due(_ context.Context, limit int, now int64, except []string) ([]*Delivery, error) {
	q.mu.Lock()
	if f := q.duringDue; f != nil {
		q.duringDue = nil
		defer f() // after the unlock below, as defers run last first
	}
	defer q.mu.Unlock()
	q.reads++
	var out []*Delivery
	for _, d := range q.due {
		if d.NextAttemptAt.Unix() <= now && len(out) < limit && !slices.Contains(except, d.InstallID) {
			out = append(out, d)
		}
	}
	return out, nil
}

func (q *queueStore) NextAttempt(_ context.Context, except []string) (time.Time, bool, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.reads++
	i := slices.IndexFunc(q.due, func(d *Delivery) bool { return !slices.Contains(except, d.InstallID) })
	if i < 0 || q.nextErr != nil {
		return time.Time{}, false, q.nextErr
	}
	return q.due[i].NextAttemptAt, true, nil
}

func (q *queueStore) MarkDelivered(_ context.Context, id string, _ int64) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.markErr != nil {
		return q.markErr
	}
	q.delivered = append(q.delivered, id)
	q.due = slices.DeleteFunc(q.due, func(d *Delivery) bool { return d.ID == id })
	return nil
}

func (q *queueStore) MarkFailed(_ context.Context, id string, _ int, next int64, _ string) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	i := slices.IndexFunc(q.due, func(d *Delivery) bool { return d.ID == id })
	q.due[i].NextAttemptAt = time.Unix(next, 0)
	return nil
}

func (q *queueStore) enqueue(d *Delivery) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.due = append(q.due, d)
}

func (q *queueStore) readCount() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.reads
}

func (q *queueStore) deliveredIDs() []string {
	q.mu.Lock()
	defer q.mu.Unlock()
	return append([]string(nil), q.delivered...)
}

type okTransport struct{}

func (okTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(""))}, nil
}

func startRelay(t *testing.T, store *queueStore, commits *wake.Broadcast) {
	t.Helper()
	runRelay(t, store, commits, okTransport{})
}

func runRelay(t *testing.T, store *queueStore, commits *wake.Broadcast, transport http.RoundTripper) {
	t.Helper()
	relay := NewRelay(store, RelayConfig{Wake: commits.Next, Logger: testDiscardLogger()})
	relay.client = &http.Client{Transport: transport}
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	go func() { _ = relay.Run(ctx) }() //nolint:errcheck // it returns only once the test cancels its context
	synctest.Wait()
}

func TestRelay_Run_ACommitWakesItBeforeTheNextPoll(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &queueStore{}
		var commits wake.Broadcast
		startRelay(t, store, &commits)

		store.enqueue(&Delivery{ID: "d1", URL: "https://example.com/hook"})
		commits.Notify()
		synctest.Wait()

		assert.Equal(t, []string{"d1"}, store.deliveredIDs(), "delivered with no time passing")
	})
}

// The relay takes the wake before it reads, so a delivery committed during a pass is not left for the interval.
func TestRelay_Run_ACommitDuringAPassIsNotMissed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &queueStore{}
		var commits wake.Broadcast
		store.duringDue = func() {
			store.enqueue(&Delivery{ID: "late", URL: "https://example.com/hook"})
			commits.Notify()
		}
		startRelay(t, store, &commits)

		assert.Equal(t, []string{"late"}, store.deliveredIDs(), "delivered with no time passing")
	})
}

// NEXUL-504: an idle relay used to read the queue every 5 seconds beside the commit wake.
func TestRelay_Run_AnIdleRelayReadsNothingUntilACommit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &queueStore{}
		var commits wake.Broadcast
		startRelay(t, store, &commits)
		atStart := store.readCount()

		time.Sleep(time.Hour)
		synctest.Wait()
		assert.Equal(t, atStart, store.readCount(), "no read in an idle hour")
	})
}

func TestRelay_Run_ARetryQueuedBeforeTheStartGoesWhenItComesDue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &queueStore{}
		store.enqueue(&Delivery{ID: "d1", URL: "https://example.com/hook", NextAttemptAt: time.Now().Add(30 * time.Second)})
		var commits wake.Broadcast
		startRelay(t, store, &commits)

		time.Sleep(30*time.Second - time.Nanosecond)
		synctest.Wait()
		require.Empty(t, store.deliveredIDs(), "not before its backoff passes")

		time.Sleep(time.Nanosecond)
		synctest.Wait()
		assert.Equal(t, []string{"d1"}, store.deliveredIDs(), "sent when it comes due")
	})
}

func TestRelay_Run_AFailedReadOfTheNextAttemptTriesAgainAfterTheInterval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &queueStore{nextErr: errors.New("disk gone")}
		store.enqueue(&Delivery{ID: "d1", URL: "https://example.com/hook", NextAttemptAt: time.Now().Add(time.Hour)})
		var commits wake.Broadcast
		startRelay(t, store, &commits)
		atStart := store.readCount()

		time.Sleep(relayFallback)
		synctest.Wait()
		assert.Equal(t, atStart+2, store.readCount(), "one pass, a due read and a next read, after the interval")
	})
}

// hangingTransport never answers a post to hangs.example.com, and answers any other at once.
type hangingTransport struct {
	mu    sync.Mutex
	posts map[string]int
}

func (h *hangingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	h.mu.Lock()
	h.posts[req.URL.Host]++
	h.mu.Unlock()
	if req.URL.Host == "hangs.example.com" {
		<-req.Context().Done()
		return nil, req.Context().Err()
	}
	return okTransport{}.RoundTrip(req)
}

func (h *hangingTransport) count(host string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.posts[host]
}

// A receiver that accepts and never answers holds its own deliveries only: the others go at once, though its backlog
// fills more than one read of the queue, and its own go one at a time.
func TestRelay_Run_AReceiverThatNeverAnswersHoldsUpNobodyElse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &queueStore{}
		for i := range 120 {
			store.enqueue(&Delivery{ID: fmt.Sprintf("hung-%d", i), InstallID: "hangs", URL: "https://hangs.example.com/hook"})
		}
		store.enqueue(&Delivery{ID: "d1", InstallID: "answers", URL: "https://example.com/hook"})
		var commits wake.Broadcast
		transport := &hangingTransport{posts: map[string]int{}}
		runRelay(t, store, &commits, transport)
		assert.Equal(t, []string{"d1"}, store.deliveredIDs(), "delivered with no time passing")

		store.enqueue(&Delivery{ID: "d2", InstallID: "answers", URL: "https://example.com/hook"})
		commits.Notify()
		synctest.Wait()
		assert.Equal(t, []string{"d1", "d2"}, store.deliveredIDs(), "and so is one queued while the other still hangs")
		assert.Equal(t, 1, transport.count("hangs.example.com"))
	})
}

// A post whose mark fails is still due: it goes again after the interval, never in a loop.
func TestRelay_Run_AMarkThatFailsPostsAgainOnlyAfterTheInterval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &queueStore{markErr: errors.New("disk full")}
		store.enqueue(&Delivery{ID: "d1", InstallID: "answers", URL: "https://example.com/hook"})
		var commits wake.Broadcast
		transport := &hangingTransport{posts: map[string]int{}}
		runRelay(t, store, &commits, transport)
		assert.Equal(t, 1, transport.count("example.com"))

		time.Sleep(relayFallback)
		synctest.Wait()
		assert.Equal(t, 2, transport.count("example.com"))
	})
}
