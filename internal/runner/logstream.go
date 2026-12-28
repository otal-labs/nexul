package runner

import (
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/otal-labs/nexul/internal/platform/logging"
)

// A batch goes out once its first line is logFlushAfter old, once logFlushBytes wait, or when a step ends; a
// job's whole output is capped at logMaxBytes so a runaway build cannot flood the socket or the database.
const (
	logFlushAfter    = 250 * time.Millisecond
	logFlushBytes    = 32 << 10
	logMaxBytes      = 2 << 20
	logTruncatedLine = "… output truncated\n"
)

// A server closes the connection over a longer frame than it takes, and with it ends whatever else the runner has under way.
const (
	// maxFrameBytes is what a frame's texts are cut to, and the most an older server takes.
	maxFrameBytes = 64 << 10
	// maxListFrameBytes is the longest frame a server takes, for an answer that is a list, such as a machine's containers.
	maxListFrameBytes = 1 << 20
)

// wireBytes is how long s is inside a frame, where JSON writes some characters as six.
func wireBytes(s string) int {
	n := 0
	for _, r := range s {
		n += runeWireBytes(r)
	}
	return n
}

func runeWireBytes(r rune) int {
	switch {
	case r < ' ' || r == '<' || r == '>' || r == '&' || r == utf8.RuneError || r == '\u2028' || r == '\u2029':
		return 6
	case r == '"' || r == '\\':
		return 2
	}
	return utf8.RuneLen(r)
}

// cutToWire is the most of s that takes no more than max in a frame, and the rest.
func cutToWire(s string, max int) (head, rest string) {
	n := 0
	for i, r := range s {
		if n += runeWireBytes(r); n > max {
			return s[:i], s[i:]
		}
	}
	return s, ""
}

// logStream batches one job's output into deploy_log frames. Lines arrive from the step's command goroutine and
// the flush timer fires on its own, so every method takes the mutex; a batch never mixes two phases.
type logStream struct {
	id   string
	send func(Frame)

	mu    sync.Mutex
	phase string
	buf   strings.Builder
	timer *time.Timer
	// wire is how long buf is inside a frame.
	wire      int
	total     int
	truncated bool
	closed    bool
}

func newLogStream(id string, send func(Frame)) *logStream {
	return &logStream{id: id, send: send}
}

// step announces a step with its label line and returns the logf its command output streams through.
func (l *logStream) step(phase, label string) func(string) {
	l.write(phase, label+"\n")
	return func(s string) { l.write(phase, s) }
}

func (l *logStream) write(phase, s string) {
	if s == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.truncated || l.closed {
		return
	}
	if phase != l.phase {
		l.flushLocked()
		l.phase = phase
	}
	if l.total+len(s) > logMaxBytes {
		l.truncated = true
		s = logTruncatedLine
	}
	l.total += len(s)
	for s != "" {
		var piece string
		piece, s = cutToWire(s, logFlushBytes/2)
		l.buf.WriteString(piece)
		if l.wire += wireBytes(piece); l.wire >= logFlushBytes {
			l.flushLocked()
		}
	}
	if l.truncated {
		l.flushLocked()
		return
	}
	if l.timer == nil && l.buf.Len() > 0 {
		l.timer = time.AfterFunc(logFlushAfter, func() {
			defer logging.Recover(nil, "log flush")
			l.flush()
		})
	}
}

// flush sends whatever is buffered; every step end calls it so the step's tail never waits on the timer.
func (l *logStream) flush() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.flushLocked()
}

// close sends the last batch and stops the timer; a write after close is dropped rather than sent after the
// terminal result frame.
func (l *logStream) close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.flushLocked()
	l.closed = true
}

func (l *logStream) flushLocked() {
	if l.timer != nil {
		l.timer.Stop()
		l.timer = nil
	}
	if l.buf.Len() == 0 {
		return
	}
	l.send(Frame{Type: FrameDeployLog, ID: l.id, Phase: l.phase, Log: l.buf.String(), TS: time.Now().UnixMilli()})
	l.buf.Reset()
	l.wire = 0
}
