package logging

import (
	"sync"
	"time"
)

// Occasional bounds a log line anyone can cause: Do writes at most PerSecond times a second and hands the writer how
// many it left out since the last one, so a flood reads as a few lines and a count. The zero value is ready.
type Occasional struct {
	// PerSecond is how many lines one second holds; zero is one.
	PerSecond int

	mu sync.Mutex
	// second is when the second that written counts began.
	second  time.Time
	written int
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
	if now.Sub(o.second) >= time.Second {
		o.second, o.written = now, 0
	}
	if o.written >= max(o.PerSecond, 1) {
		o.skipped++
		o.mu.Unlock()
		return
	}
	suppressed := o.skipped
	o.skipped = 0
	o.written++
	o.mu.Unlock()
	write(suppressed)
}
