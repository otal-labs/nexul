package wake

import (
	"context"
	"time"
)

// Sleep waits for wait or committed and reports false once ctx ends; a negative wait lasts until the commit, so clamp a deadline that has passed.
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
