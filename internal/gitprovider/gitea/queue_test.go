package gitea

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/gitprovider"
	apperrors "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus/deadletter"
	"github.com/otal-labs/nexul/internal/platform/wake"
)

// memoryQueue holds one delivery.
type memoryQueue struct {
	mu      sync.Mutex
	payload []byte
	waiting *gitprovider.HostDelivery
	failed  *deadletter.DeadLetter
	tried   []time.Time
	writes  wake.Broadcast
}

func (q *memoryQueue) Add(_ context.Context, d gitprovider.HostDelivery) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.waiting = &d
	return nil
}

func (q *memoryQueue) BranchWaits(context.Context, string, int64) (bool, error) { return false, nil }

func (q *memoryQueue) Next(context.Context) ([]gitprovider.HostDelivery, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.waiting == nil {
		return nil, nil
	}
	return []gitprovider.HostDelivery{*q.waiting}, nil
}

func (q *memoryQueue) Payload(context.Context, string) ([]byte, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.tried = append(q.tried, time.Now())
	return q.payload, nil
}

func (q *memoryQueue) Postpone(_ context.Context, d gitprovider.HostDelivery) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.waiting = &d
	q.writes.Notify()
	return nil
}

func (q *memoryQueue) Finish(_ context.Context, _ string, failed *deadletter.DeadLetter) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.waiting, q.failed = nil, failed
	q.writes.Notify()
	return nil
}

// failingHosts answers with err until up.
type failingHosts struct {
	*attachments
	err error
	up  time.Time
}

func (h failingHosts) Open(context.Context, string, int64) (Attachment, *Client, error) {
	if time.Now().Before(h.up) {
		return Attachment{}, nil, h.err
	}
	return Attachment{}, nil, apperrors.ErrNotFound
}

func TestQueue_AHostThatIsDownIsAskedAgainOverMinutes(t *testing.T) {
	h := newReceiver(t, nil, widgets)
	require.Equal(t, http.StatusOK, deliver(h.mux, widgets.Path(), perRepo(widgets), "status", "d1", []byte(`{"sha":"h1","repository":{"id":1,"name":"widgets","owner":{"login":"acme"}}}`)))
	envelope := h.envelope()
	down := errors.New("git.example.com could not be reached")
	run := func(t *testing.T, err error, outage time.Duration) *memoryQueue {
		t.Helper()
		q := &memoryQueue{payload: envelope}
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			q.waiting = &gitprovider.HostDelivery{EventID: "ev-1", Host: widgets.Host, RepoID: 1, NextAttempt: time.Now()}
			tr := NewTranslator(failingHosts{err: err, up: time.Now().Add(outage)}, h.rec, tickets{}, h.heads, q)
			ended := make(chan struct{})
			go func() { defer close(ended); tr.Run(ctx, q.writes.Next, slog.New(slog.DiscardHandler)) }()
			time.Sleep(3 * time.Hour)
			cancel()
			<-ended
		})
		require.Nil(t, q.waiting)
		return q
	}

	q := run(t, down, 20*time.Minute)
	assert.Nil(t, q.failed, "a host that is back within the hour loses nothing")

	q = run(t, down, 2*time.Hour)
	require.NotNil(t, q.failed)
	assert.Equal(t, "ev-1", q.failed.ID, "under the event's own id, so Replay queues it again")
	assert.Equal(t, maxAttempts, q.failed.Attempts)
	assert.Len(t, q.tried, maxAttempts)
	assert.Greater(t, q.tried[len(q.tried)-1].Sub(q.tried[0]), 45*time.Minute)

	q = run(t, &apperrors.RetryAfterError{Wait: 30 * time.Minute, Err: down}, time.Minute)
	require.Len(t, q.tried, 2)
	assert.Equal(t, 30*time.Minute, q.tried[1].Sub(q.tried[0]), "a host that says when is asked then")

	q = run(t, apperrors.Fatal(down), 2*time.Hour)
	assert.Len(t, q.tried, 1)
	assert.NotNil(t, q.failed)
}
