package shelljob

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/opensocket"
)

// Terminal limits (ADR 0212).
const (
	// MaxTerminalInput is the largest message a terminal takes, such as one paste.
	MaxTerminalInput = 1 << 20
	// AdapterTerminal marks a job that is a terminal, not one command.
	AdapterTerminal = "terminal"
	// TerminalsAtOnce is how many terminals one runner holds open, apart from its commands.
	TerminalsAtOnce = 4
	// AttachWindow is how long an opened terminal waits for the socket of the person who opened it.
	AttachWindow = 30 * time.Second
	// TerminalIdle is how long a terminal inside a container stays open with nobody typing (ADR 0480).
	TerminalIdle = 30 * time.Minute
	// TerminalMaxAge is how long a terminal inside a container stays open at most: its runner's updates wait for it.
	TerminalMaxAge = 12 * time.Hour
	// MaxTerminalSide bounds a terminal's columns and rows.
	MaxTerminalSide = 1000
)

// TerminalSize is a terminal's columns and rows.
type TerminalSize struct {
	Cols int `json:"cols"`
	Rows int `json:"rows"`
}

// Valid reports whether both sides are 1 to MaxTerminalSide.
func (s TerminalSize) Valid() bool {
	return s.Cols >= 1 && s.Cols <= MaxTerminalSide && s.Rows >= 1 && s.Rows <= MaxTerminalSide
}

// TerminalExit is the text message a runner sends when the terminal's shell exits, before it closes.
type TerminalExit struct {
	Exit int `json:"exit"`
}

// TerminalStream is one end of a terminal: binary messages carry its bytes, text messages a TerminalSize towards the
// runner or a TerminalExit from it.
type TerminalStream interface {
	Read(ctx context.Context) (websocket.MessageType, []byte, error)
	Write(ctx context.Context, typ websocket.MessageType, p []byte) error
	Close()
}

// SocketConn is what a TerminalStream needs of a WebSocket, a runner's or a held one.
type SocketConn interface {
	Read(ctx context.Context) (websocket.MessageType, []byte, error)
	Write(ctx context.Context, typ websocket.MessageType, p []byte) error
	CloseNow() error
}

// WebSocketStream is a TerminalStream over a WebSocket; Close drops it at once.
func WebSocketStream(conn SocketConn) TerminalStream {
	return wsStream{conn}
}

type wsStream struct{ conn SocketConn }

func (s wsStream) Read(ctx context.Context) (websocket.MessageType, []byte, error) {
	return s.conn.Read(ctx)
}

func (s wsStream) Write(ctx context.Context, typ websocket.MessageType, p []byte) error {
	return s.conn.Write(ctx, typ, p)
}

func (s wsStream) Close() { _ = s.conn.CloseNow() } //nolint:errcheck // the read loop sees the close and ends the stream

// TerminalOpener opens job's terminal on its runner.
type TerminalOpener func(ctx context.Context, job Job, size TerminalSize) (TerminalStream, error)

// Terminals holds every open terminal: recorded as a job, waiting for its viewer, then relayed until either side ends.
type Terminals struct {
	store Store
	event func(Job) eventbus.OutboxEvent
	now   func() time.Time
	// startError is what a terminal its runner never opened says, from the opener's error.
	startError func(error) string

	mu   sync.Mutex
	open map[string]*terminal
}

type terminal struct {
	job    Job
	stream TerminalStream
	timer  *time.Timer
	// attached is set once its viewer took it; cancel ends its relay, why says why the server ended it.
	attached bool
	cancel   context.CancelFunc
	why      string
	// viewer is where its person watches it, once their socket is open.
	viewer TerminalStream
	done   chan struct{}
}

// NewTerminals builds an empty set of terminals recorded in cfg's store with cfg's events.
func NewTerminals(cfg Config) *Terminals {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Terminals{store: cfg.Store, event: cfg.Event, now: cfg.Now, startError: cfg.StartError, open: map[string]*terminal{}}
}

// Open records job as a terminal and opens it on its runner; its viewer then has AttachWindow to Attach. A runner that
// refuses or cannot be reached leaves a recorded job and an error saying why.
func (t *Terminals) Open(ctx context.Context, job Job, size TerminalSize, open TerminalOpener) (*Job, error) {
	if !size.Valid() {
		return nil, fmt.Errorf("%w: a terminal is 1 to %d columns and rows", apperrs.ErrInvalid, MaxTerminalSide)
	}
	key := job.runnerKey()
	t.mu.Lock()
	n := 0
	for _, o := range t.open {
		if o.job.runnerKey() == key {
			n++
		}
	}
	t.mu.Unlock()
	if n >= TerminalsAtOnce {
		return nil, fmt.Errorf("%w: %d terminals are already open there; close one first", apperrs.ErrConflict, TerminalsAtOnce)
	}
	job.Adapter, job.Status, job.Command, job.TimeoutSeconds = AdapterTerminal, Queued, "terminal", 0
	if err := t.store.InsertShellJob(ctx, job, t.event(job)); err != nil {
		return nil, err
	}
	stream, err := open(ctx, job, size)
	if err != nil {
		why := t.startError(err)
		t.finish(job, End{Status: Refused, Error: why}, nil, false)
		return nil, fmt.Errorf("%w: %s", apperrs.ErrConflict, why)
	}
	at := t.now().UTC()
	job.Status, job.StartedAt = Running, &at
	if _, err := t.store.StartShellJob(ctx, job.ID, at, t.event(job)); err != nil {
		stream.Close()
		t.finish(job, End{Status: Failed, Error: "could not record the terminal's start"}, nil, false)
		return nil, err
	}
	term := &terminal{job: job, stream: stream, done: make(chan struct{})}
	term.timer = time.AfterFunc(AttachWindow, func() {
		defer logging.Recover(nil, "terminal attach timer")
		t.Cancel(job.ID, "nobody opened the terminal")
	})
	t.mu.Lock()
	t.open[job.ID] = term
	t.mu.Unlock()
	return &job, nil
}

// Attach relays the viewer accept gives to the terminal jobID until either side ends, for the person who opened it and
// only once; anyone else, or a second viewer, finds no terminal and accept is never called.
func (t *Terminals) Attach(ctx context.Context, jobID, userID string, accept func() (TerminalStream, error)) error {
	t.mu.Lock()
	term := t.open[jobID]
	if term == nil || term.attached || term.why != "" || term.job.RequesterID != userID {
		t.mu.Unlock()
		return fmt.Errorf("%w: terminal %s", apperrs.ErrNotFound, jobID)
	}
	term.timer.Stop()
	term.attached = true
	request := ctx
	ctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	term.cancel = cancel
	t.mu.Unlock()
	// The relay keeps its own context, but a request ended from outside, its person signed out or refused, takes the
	// terminal with it.
	defer context.AfterFunc(request, func() {
		defer logging.Recover(nil, "terminal request ended")
		cancel()
	})()
	viewer, err := accept()
	if err != nil {
		t.unopened(term)
		return nil
	}
	t.mu.Lock()
	term.viewer = viewer
	t.mu.Unlock()
	t.relay(ctx, request, term, viewer)
	return nil
}

// unopened ends a terminal taken for a viewer whose socket never opened. No relay runs to record its end, which whoever
// cancelled it meanwhile waits for.
func (t *Terminals) unopened(term *terminal) {
	t.mu.Lock()
	term.why = cmp.Or(term.why, "the terminal could not be opened in the browser")
	why := term.why
	t.mu.Unlock()
	term.cancel()
	term.stream.Close()
	t.finish(term.job, End{Status: Cancelled, Error: why}, nil, true)
}

// sayWhy is how long a terminal the server ends waits for its viewer to take the reason.
const sayWhy = time.Second

// end tells the viewer why, on a line of its own as a stopped container's is, and ends the relay whether or not they heard.
func (term *terminal) end(viewer TerminalStream, why string) {
	defer term.cancel()
	if viewer == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), sayWhy)
	defer cancel()
	_ = viewer.Write(ctx, websocket.MessageBinary, []byte("\r\n["+why+"]\r\n")) //nolint:errcheck // a viewer that is gone needs no reason
}

// relay copies the runner's bytes to the viewer, keeping the last MaxOutput of them, and the viewer's keys and sizes to
// the runner, until either side ends; then it records how the terminal ended, revoked when the viewer's request ended.
func (t *Terminals) relay(ctx, request context.Context, term *terminal, viewer TerminalStream) {
	defer term.cancel()
	var (
		out       tail
		exit      *int
		viewerEnd bool
		wg        sync.WaitGroup
	)
	viewer, unwatch := t.closeInTime(term.job, viewer)
	defer unwatch()
	wg.Go(func() {
		defer logging.Recover(nil, "terminal viewer")
		defer term.cancel()
		for {
			typ, p, err := term.stream.Read(ctx)
			if err != nil {
				return
			}
			if typ == websocket.MessageText {
				var e TerminalExit
				if json.Unmarshal(p, &e) == nil {
					exit = &e.Exit
				}
			}
			if typ == websocket.MessageBinary {
				out.write(p)
			}
			if viewer.Write(ctx, typ, p) != nil {
				return
			}
		}
	})
	for {
		typ, p, err := viewer.Read(ctx)
		if err != nil {
			viewerEnd = ctx.Err() == nil
			break
		}
		if typ == websocket.MessageText {
			p = resize(p)
		}
		if p != nil && term.stream.Write(ctx, typ, p) != nil {
			break
		}
	}
	term.cancel()
	wg.Wait()
	term.stream.Close()
	viewer.Close()
	t.mu.Lock()
	why := term.why
	t.mu.Unlock()
	if why == "" && request.Err() != nil {
		why = "access revoked"
	}
	t.finish(term.job, terminalEnd(exit, why, viewerEnd), &out, true)
}

// closeInTime closes job's terminal, when it is one inside a container, once viewer typed nothing for TerminalIdle, and at
// TerminalMaxAge whatever is typed. The relay reads the viewer it returns, and calls the function once it is over.
func (t *Terminals) closeInTime(job Job, viewer TerminalStream) (TerminalStream, func()) {
	if job.Container == "" {
		return viewer, func() {}
	}
	closeAfter := func(d time.Duration, why string) *time.Timer {
		return time.AfterFunc(d, func() {
			defer logging.Recover(nil, "terminal timer")
			t.Cancel(job.ID, why)
		})
	}
	idle := closeAfter(TerminalIdle, fmt.Sprintf("nobody typed for %d minutes", int(TerminalIdle.Minutes())))
	oldest := closeAfter(TerminalMaxAge, fmt.Sprintf("a terminal in a container stays open for at most %d hours", int(TerminalMaxAge.Hours())))
	return typedStream{viewer, idle}, func() {
		idle.Stop()
		oldest.Stop()
	}
}

// typedStream starts idle over with each key its viewer types; a new size is no key.
type typedStream struct {
	TerminalStream
	idle *time.Timer
}

func (s typedStream) Read(ctx context.Context) (websocket.MessageType, []byte, error) {
	typ, p, err := s.TerminalStream.Read(ctx)
	if err == nil && typ == websocket.MessageBinary {
		s.idle.Reset(TerminalIdle)
	}
	return typ, p, err
}

// resize re-encodes a viewer's size message, or drops one that is not a valid size.
func resize(p []byte) []byte {
	var s TerminalSize
	if json.Unmarshal(p, &s) != nil || !s.Valid() {
		return nil
	}
	b, _ := json.Marshal(s) //nolint:errcheck // a valid size of two ints always marshals
	return b
}

// terminalEnd is how a relayed terminal ended: its shell's exit, the server's reason, its viewer closing it, or its
// runner going away.
func terminalEnd(exit *int, why string, viewerClosed bool) End {
	if exit != nil && *exit == 0 {
		return End{Status: Succeeded}
	}
	if exit != nil {
		return End{Status: Failed, ExitCode: *exit}
	}
	if why != "" {
		return End{Status: Cancelled, Error: why}
	}
	if viewerClosed {
		return End{Status: Cancelled, Error: "the terminal was closed"}
	}
	return End{Status: Failed, Error: "the runner closed the terminal"}
}

// finish records job's end with what it printed, and forgets it.
func (t *Terminals) finish(job Job, end End, out *tail, registered bool) {
	if registered {
		t.mu.Lock()
		term := t.open[job.ID]
		delete(t.open, job.ID)
		t.mu.Unlock()
		if term != nil {
			defer close(term.done)
		}
	}
	job.Status, job.Error = end.Status, end.Error
	if end.Status == Succeeded || (end.Status == Failed && end.Error == "") {
		code := end.ExitCode
		job.ExitCode = &code
	}
	if out != nil {
		job.Output, job.OutputTruncated = out.kept(job.Mask), out.truncated
	}
	at := t.now().UTC()
	job.EndedAt = &at
	ctx := context.Background()
	if err := t.store.FinishShellJob(ctx, job, t.event(job)); err != nil {
		logging.FromCtx(ctx).Error("finish terminal", "job_id", job.ID, "error", err)
	}
}

// Live reports whether jobID is an open terminal.
func (t *Terminals) Live(jobID string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.open[jobID] != nil
}

// Matching lists the open terminals match picks that nobody has closed yet.
func (t *Terminals) Matching(match func(Job) bool) []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	var ids []string
	for _, term := range t.open {
		if match(term.job) && term.why == "" {
			ids = append(ids, term.job.ID)
		}
	}
	return ids
}

// Cancel closes the terminal jobID, saying why, and returns once it is recorded; an unknown id is a no-op.
func (t *Terminals) Cancel(jobID, why string) {
	t.CancelWhere(func(j Job) bool { return j.ID == jobID }, why)
}

// CancelWhere closes every open terminal match picks, saying why, and returns once each is recorded.
func (t *Terminals) CancelWhere(match func(Job) bool, why string) {
	why = cmp.Or(why, "stopped by a person")
	t.mu.Lock()
	var waiting, relayed []*terminal
	viewers := map[*terminal]TerminalStream{}
	for _, term := range t.open {
		if !match(term.job) || term.why != "" {
			continue
		}
		term.why = why
		if term.attached {
			relayed, viewers[term] = append(relayed, term), term.viewer
			continue
		}
		term.timer.Stop()
		waiting = append(waiting, term)
	}
	t.mu.Unlock()
	for _, term := range waiting {
		term.stream.Close()
		t.finish(term.job, End{Status: Cancelled, Error: why}, nil, true)
	}
	for _, term := range relayed {
		logging.Go(nil, "terminal end", func() { term.end(viewers[term], why) })
	}
	for _, term := range relayed {
		<-term.done
	}
}

// tail keeps the last MaxOutput bytes written to it.
type tail struct {
	b         []byte
	truncated bool
}

func (t *tail) write(p []byte) {
	t.b = append(t.b, p...)
	if len(t.b) > MaxOutput {
		t.b, t.truncated = t.b[len(t.b)-MaxOutput:], true
		for len(t.b) > 0 && !utf8.RuneStart(t.b[0]) {
			t.b = t.b[1:]
		}
	}
}

// kept is what is stored of the output, its values hidden by mask when it has one. The line a cut left half of may start
// inside a value, which mask would not know, so it goes.
func (t *tail) kept(mask Mask) string {
	if mask == nil {
		return string(t.b)
	}
	b := t.b
	if t.truncated {
		_, b, _ = bytes.Cut(b, []byte("\n"))
	}
	return mask.Replace(string(b))
}

// ServeTerminal attaches the request's WebSocket to a terminal through attach, for as long as may lets its person hold
// it; a refusal answers before the upgrade.
func ServeTerminal(w http.ResponseWriter, r *http.Request, may opensocket.Check, attach func(ctx context.Context, accept func() (TerminalStream, error)) error) {
	accepted := false
	err := attach(r.Context(), func() (TerminalStream, error) {
		accepted = true
		conn, err := opensocket.Accept(w, r, may)
		if err != nil {
			return nil, err
		}
		conn.SetReadLimit(MaxTerminalInput)
		return WebSocketStream(conn), nil
	})
	if err != nil && !accepted {
		httpx.WriteError(w, err)
	}
}
