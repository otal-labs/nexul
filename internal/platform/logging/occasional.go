package logging

import (
	"sync"
	"time"
)

// Occasional bounds a log line anyone can cause: Do writes at most once a second and hands the writer how many it
// left out since the last one, so a flood reads as one line and a count. The zero value is ready.
type Occasional struct {
	mu      sync.Mutex
	last    time.Time
	skipped int
	// now is the clock, time.Now unless a test sets it.
	now func() time.Time
}

func (o *Occasional) Do(write func(suppressed int)) {
	o.mu.Lock()
	now := time.Now()
	if o.now != nil {
		now = o.now()
	}
	if now.Sub(o.last) < time.Second {
		o.skipped++
		o.mu.Unlock()
		return
	}
	suppressed := o.skipped
	o.skipped, o.last = 0, now
	o.mu.Unlock()
	write(suppressed)
}
