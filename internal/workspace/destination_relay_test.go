package workspace

import (
	"context"
	"log/slog"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/otal-labs/nexul/internal/platform/wake"
)

// countingQueue is a DestinationRepo with nothing due, whose next send comes due at next; it counts every read.
type countingQueue struct {
	DestinationRepo
	mu    sync.Mutex
	next  time.Time
	reads int
	// duringDue runs once, after the first read of what is due, as a commit that lands while the relay sends.
	duringDue func()
}

func (q *countingQueue) DueDeliveries(context.Context, time.Time, int) ([]*Delivery, error) {
	q.mu.Lock()
	if f := q.duringDue; f != nil {
		q.duringDue = nil
		defer f() // after the unlock below, as defers run last first
	}
	defer q.mu.Unlock()
	q.reads++
	return nil, nil
}

func (q *countingQueue) NextAttempt(context.Context) (time.Time, bool, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.reads++
	if q.next.IsZero() || !time.Now().Before(q.next) {
		return time.Time{}, false, nil
	}
	return q.next, true, nil
}

func (q *countingQueue) readCount() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.reads
}

// NEXUL-504: an idle relay used to read the destination queue every 5 seconds beside the commit wake.
func TestRunDestinationRelay_ReadsOnlyOnACommitOrWhenARetryComesDue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := &countingQueue{next: time.Now().Add(time.Minute)}
		s := &NotificationService{now: time.Now, dest: &destinations{repo: q, sends: sends{inflight: map[string]bool{}}}}
		var commits wake.Broadcast
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go s.RunDestinationRelay(ctx, commits.Next, slog.New(slog.DiscardHandler))
		synctest.Wait()
		atStart := q.readCount()

		time.Sleep(time.Minute - time.Nanosecond)
		synctest.Wait()
		assert.Equal(t, atStart, q.readCount(), "no read before the retry comes due")

		time.Sleep(time.Nanosecond)
		synctest.Wait()
		afterRetry := q.readCount()
		assert.Equal(t, atStart+2, afterRetry, "one pass when the retry comes due")

		time.Sleep(time.Hour)
		synctest.Wait()
		assert.Equal(t, afterRetry, q.readCount(), "no read in an idle hour")

		commits.Notify()
		synctest.Wait()
		assert.Equal(t, afterRetry+2, q.readCount(), "a commit reads once")
	})
}

// The relay takes the wake before it reads, so a commit during a pass runs another pass at once.
func TestRunDestinationRelay_ACommitDuringAPassReadsAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var commits wake.Broadcast
		q := &countingQueue{duringDue: commits.Notify}
		s := &NotificationService{now: time.Now, dest: &destinations{repo: q, sends: sends{inflight: map[string]bool{}}}}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go s.RunDestinationRelay(ctx, commits.Next, slog.New(slog.DiscardHandler))
		synctest.Wait()

		assert.Equal(t, 4, q.readCount(), "two passes of a due read and a next-attempt read, with no time passing")
	})
}
