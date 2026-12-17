package wake

import (
	"context"
	"time"
)

// Sleep waits for committed to close or wait to pass, forever when wait is negative, and reports false once ctx ends.
func Sleep(ctx context.Context, wait time.Duration, committed <-chan struct{}) bool {
	var due <-chan time.Time
	if wait >= 0 {
		timer := time.NewTimer(wait)
		defer timer.Stop()
		due = timer.C
	}
	select {
	case <-ctx.Done():
		return false
	case <-due:
	case <-committed:
	}
	return true
}
