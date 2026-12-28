package wake

import (
	"context"
	"time"
)

// clockCheck is how often a wait looks at the wall clock, and so how late one can end after the machine slept.
const clockCheck = time.Minute

// Sleep waits for wait or committed and reports false once ctx ends; a negative wait lasts until the commit, so clamp a deadline that has passed.
// It ends by the wall clock too: a timer stands still while the machine is suspended, and knows nothing of a clock set forward.
func Sleep(ctx context.Context, wait time.Duration, committed <-chan struct{}) bool {
	return sleep(ctx, wait, committed, time.Now)
}

func sleep(ctx context.Context, wait time.Duration, committed <-chan struct{}, now func() time.Time) bool {
	if wait < 0 {
		select {
		case <-ctx.Done():
			return false
		case <-committed:
			return true
		}
	}
	began, ends := time.Now(), now().Round(0).Add(wait) // rounded, a time is compared by the wall clock
	timer := time.NewTimer(min(wait, clockCheck))
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-committed:
			return true
		case <-timer.C:
		}
		left := wait - time.Since(began)
		if left <= 0 || !now().Round(0).Before(ends) {
			return true
		}
		timer.Reset(min(left, clockCheck))
	}
}

// Earlier is the time a loop with two things to wait for wakes at.
func Earlier(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}
