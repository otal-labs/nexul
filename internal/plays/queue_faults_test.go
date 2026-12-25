package plays_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/plays"
)

// faultyQueue is the real queue whose nth call by the dispatcher fails once, as a busy or full disk does.
type faultyQueue struct {
	plays.QueueRepo
	failAt, calls int
	failed        string
}

func (q *faultyQueue) fault(call string) error {
	q.calls++
	if q.calls != q.failAt {
		return nil
	}
	q.failed = call
	return errors.New("database is locked")
}

func (q *faultyQueue) QueuedPeople(ctx context.Context, now time.Time) ([]string, error) {
	if err := q.fault("QueuedPeople"); err != nil {
		return nil, err
	}
	return q.QueueRepo.QueuedPeople(ctx, now)
}

func (q *faultyQueue) ListDue(ctx context.Context, personID string, now time.Time) ([]*plays.QueueItem, error) {
	if err := q.fault("ListDue"); err != nil {
		return nil, err
	}
	return q.QueueRepo.ListDue(ctx, personID, now)
}

func (q *faultyQueue) MoveQueueItem(ctx context.Context, it *plays.QueueItem, from plays.QueueStatus, evts ...eventbus.OutboxEvent) error {
	if err := q.fault("MoveQueueItem from " + string(from) + " to " + string(it.Status)); err != nil {
		return err
	}
	return q.QueueRepo.MoveQueueItem(ctx, it, from, evts...)
}

func (q *faultyQueue) LockHeld(ctx context.Context, lockKey, exceptID string) (bool, error) {
	if err := q.fault("LockHeld"); err != nil {
		return false, err
	}
	return q.QueueRepo.LockHeld(ctx, lockKey, exceptID)
}

func (q *faultyQueue) RunCaps(ctx context.Context, workspaceID string) (plays.RunCaps, error) {
	if err := q.fault("RunCaps"); err != nil {
		return plays.RunCaps{}, err
	}
	return q.QueueRepo.RunCaps(ctx, workspaceID)
}

func (q *faultyQueue) NextNotBefore(ctx context.Context, after time.Time) (time.Time, bool, error) {
	if err := q.fault("NextNotBefore"); err != nil {
		return time.Time{}, false, err
	}
	return q.QueueRepo.NextNotBefore(ctx, after)
}

func TestDispatch_AStoreCallThatFailsOnce_StillStartsTheRunWithoutAnotherKick(t *testing.T) {
	for n := 1; ; n++ {
		store := openStore(t)
		q := &faultyQueue{QueueRepo: store.PlayQueue}
		r := newRig(t, store)
		r.QueueRig = plays.NewQueueRig(store.Plays, store.PlayTrails, q, ws, project, func() time.Time { return r.clock })
		r.runsAtOnce(1)
		r.Grant(dev)
		r.autoPlay(t, r.play(t, "Fix it").ID, plays.MomentTicketUnblocked, func(a *plays.AutoPlay) { a.OneAtATime = true })
		r.ticket("t-1")
		r.ticket("t-2")
		// The first pass meets an offline computer, so putting a run back is among the calls that fail.
		r.Offline(true)
		r.unblock(t, "t-1")
		q.failAt = n

		// Each pass runs when the last one asked for it, as RunQueue does; nothing else wakes the queue.
		for range 6 {
			wait, err := r.Dispatch(t.Context())
			if err != nil {
				wait = 5 * time.Second
			}
			if wait < 0 {
				break
			}
			r.clock = r.clock.Add(wait)
			r.Offline(false)
		}
		if q.failed == "" {
			return
		}
		assert.Equal(t, plays.QueueStarted, r.only(t, "t-1").Status, "the queue went to sleep after %s failed", q.failed)

		// What the run holds is let go with it, so the next one of its auto play goes.
		r.endRuns(t, "t-1")
		r.unblock(t, "t-2")
		r.dispatch(t)
		assert.Equal(t, plays.QueueStarted, r.only(t, "t-2").Status, "the run after the one %s failed for", q.failed)
	}
}
