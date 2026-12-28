// Package backoff is the wait between attempts that every retry loop takes, doubling up to a limit.
package backoff

import (
	"context"
	"math/rand/v2"
	"time"
)

// Backoff waits Base after the first failure and twice as long after each next one, at most Max, plus up to half of that
// at random, so clients cut off together don't return together. Exact leaves the random part out, for a test.
type Backoff struct {
	Base, Max time.Duration
	Exact     bool
}

// Delay is the wait after attempt, counted from zero.
func (b Backoff) Delay(attempt int) time.Duration {
	d := b.Base
	for i := 0; i < attempt && d < b.Max; i++ {
		d *= 2
	}
	d = min(d, b.Max)
	if b.Exact || d < 2 {
		return d
	}
	return d + rand.N(d/2)
}

// Wait blocks for the attempt's delay, or answers false as soon as ctx ends.
func (b Backoff) Wait(ctx context.Context, attempt int) bool {
	t := time.NewTimer(b.Delay(attempt))
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
