package automations

import (
	"context"
	"slices"
	"sync"
)

// tailBatch is how many of the log's newest events one read of the tail looks at.
const tailBatch = 500

// logTail follows the end of the event log for every connection at once, so a commit costs one small read however many
// automations are connected. It only says which have something to read: a pass still reads the log from its automation's
// own cursor and holds each event to its own rules, so what the tail says too often costs a pass and never an event.
type logTail struct {
	log      EventLogReader
	appended func() <-chan struct{}

	mu        sync.Mutex
	listeners map[*automationConn]*listener
	// at is the newest event looked at, while known; the events up to it have been told to everyone who listens.
	at    Cursor
	known bool
	// places is how far each automation's newest connection has read the log for what it follows. The stored cursor trails
	// that while its topics are quiet.
	places map[string]*place
	// since closes once an event was added after the last look began; nil when that look failed, so it is made again.
	since <-chan struct{}
}

// listener is what one connection waits for: any event until its topics are known, and due once one was added.
type listener struct {
	topics []string
	asked  bool
	due    bool
}

// place is by the connection it belongs to; one it replaced follows older topics, and may no longer say.
type place struct {
	of *automationConn
	at Cursor
}

func newLogTail(log EventLogReader, appended func() <-chan struct{}) *logTail {
	return &logTail{log: log, appended: appended, listeners: map[*automationConn]*listener{}, places: map[string]*place{}}
}

// join has c listen from now on. It comes before c's first pass, which reads everything up to then.
func (t *logTail) join(ctx context.Context, c *automationConn) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.listeners[c] = &listener{}
	if !t.known {
		_ = t.start(ctx) //nolint:errcheck // still unknown then, and the next look starts it
	}
}

// leave forgets c, and with the last one the place in the log, which nobody keeps up with from then on.
func (t *logTail) leave(c *automationConn) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.listeners, c)
	if len(t.listeners) == 0 {
		t.at, t.known, t.since = Cursor{}, false, nil
	}
}

// passing says c is about to read the log, which covers whatever made it due.
func (t *logTail) passing(c *automationConn) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if l := t.listeners[c]; l != nil {
		l.due = false
	}
}

// failed says c's pass did not get through the log, so it is still due.
func (t *logTail) failed(c *automationConn) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if l := t.listeners[c]; l != nil {
		l.due = true
	}
}

// follow makes c its automation's newest connection and returns how far the one before had read, zero when that is unknown.
func (t *logTail) follow(c *automationConn) Cursor {
	t.mu.Lock()
	defer t.mu.Unlock()
	before := t.places[c.id]
	t.places[c.id] = &place{of: c}
	if before == nil {
		return Cursor{}
	}
	return before.at
}

// read is how far each automation's newest connection has read.
func (t *logTail) read() map[string]Cursor {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make(map[string]Cursor, len(t.places))
	for id, p := range t.places {
		out[id] = p.at
	}
	return out
}

// listens names the topics c follows, read before the log it is about to read: a later change of them wakes it by itself.
func (t *logTail) listens(c *automationConn, topics []string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if l := t.listeners[c]; l != nil {
		l.topics, l.asked = topics, true
	}
}

// due reports whether an event c may be handed was added since its last pass. When that can't be read it may have been.
func (t *logTail) due(ctx context.Context, c *automationConn) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.fresh() && t.look(ctx) != nil {
		return true
	}
	l := t.listeners[c]
	if l == nil || l.due {
		return true
	}
	if p := t.places[c.id]; p != nil && p.of == c {
		p.at = t.at
	}
	return false
}

// fresh is whether nothing was added since the last look began. Called under mu.
func (t *logTail) fresh() bool {
	if t.since == nil {
		return false
	}
	select {
	case <-t.since:
		return false
	default:
		return true
	}
}

// look tells of every event added since the last one. Called under mu.
func (t *logTail) look(ctx context.Context) error {
	since := t.appended()
	t.since = nil
	for t.known {
		heads, err := t.log.HeadsFrom(ctx, t.at.ID, tailBatch)
		if err != nil {
			return err
		}
		if len(heads) == 0 { // the clean-up took the event it stood on, and with it the place
			t.known = false
			break
		}
		t.tell(heads[1:])
		t.at = heads[len(heads)-1].Cursor
		if len(heads) < tailBatch {
			t.since = since
			return nil
		}
	}
	return t.start(ctx)
}

// start stands at the end of the log and has everyone read up to it. Called under mu.
func (t *logTail) start(ctx context.Context) error {
	since := t.appended()
	latest, _, err := t.log.Latest(ctx)
	if err != nil {
		return err
	}
	t.at, t.known, t.since = latest, true, since
	for _, l := range t.listeners {
		l.due = true
	}
	return nil
}

// tell marks who listens for one of heads. A topic is all it goes by; the pass asks the rest. Called under mu.
func (t *logTail) tell(heads []LogHead) {
	for _, l := range t.listeners {
		l.due = l.due || slices.ContainsFunc(heads, func(e LogHead) bool { return !l.asked || slices.Contains(l.topics, e.Topic) })
	}
}
