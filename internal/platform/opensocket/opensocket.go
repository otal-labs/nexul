// Package opensocket holds every WebSocket a person has open with the checks that admitted it, and asks them again
// after a commit that could change an answer, so what someone loses on a request they lose on a socket too (ADR 0331).
package opensocket

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/wake"
)

// ErrEnded is what a socket's reads and writes answer once a check refused its person.
var ErrEnded = errors.New("the socket's person may no longer hold it")

// Check reports whether the person behind ctx may still hold a socket, nil when they may. It only reads.
type Check func(ctx context.Context) error

// EachFrameChecked is the Check of a socket whose every frame is checked for its reader as it is sent, the live feed.
func EachFrameChecked(context.Context) error { return nil }

// SignIns answers which of ids, sessions and tokens alike, still sign their person in for a socket, and until when; the
// zero time never runs out.
type SignIns interface {
	LiveSocketHolders(ctx context.Context, ids []string, now time.Time) (map[string]time.Time, error)
}

// Changes is what a Registry listens to and asks.
type Changes struct {
	SignIns SignIns
	// SignIn wakes on a commit that could end a sign-in, Access on one that could change what a person holds.
	SignIn, Access *wake.Broadcast
	// Share starts one pass over the sockets; what it returns lets their checks share the reads they have in common.
	Share func() func(context.Context) context.Context
	Log   *slog.Logger
}

// Registry is the open sockets. The zero value holds them and never asks again, until Watch.
type Registry struct {
	// asking lets one pass run at a time, so a frame never goes out while a pass that may end its socket is under way.
	asking                   sync.Mutex
	changes                  Changes
	signInFence, accessFence <-chan struct{}

	mu   sync.Mutex
	open map[*socket]struct{}
}

type socket struct {
	reg        *Registry
	credential string
	ctx        context.Context
	end        context.CancelFunc
	// may, viewer and expiry are guarded by the registry's mu. viewer is the context Accept was called with, which names
	// the person: asked without one, a check answers for the server itself, which may do anything.
	may    Check
	viewer context.Context
	expiry *time.Timer
}

type socketKey struct{}

// Watch makes the registry ask its sockets again after the commits c names.
func (r *Registry) Watch(c Changes) {
	r.asking.Lock()
	defer r.asking.Unlock()
	r.changes, r.signInFence, r.accessFence = c, c.SignIn.Next(), c.Access.Next()
}

// Hold keeps the request behind ctx as an open socket until release, signed in by credential, a session's or token's id,
// or "" for none. The context it returns ends when a check refuses; it has ended already if the sign-in has.
func (r *Registry) Hold(ctx context.Context, credential string) (held context.Context, release func()) {
	ctx, end := context.WithCancel(ctx)
	s := &socket{reg: r, credential: credential, end: end}
	s.ctx = context.WithValue(ctx, socketKey{}, s)
	r.mu.Lock()
	if r.open == nil {
		r.open = map[*socket]struct{}{}
	}
	r.open[s] = struct{}{}
	r.mu.Unlock()
	// Asked once it is held: a sign-in that ended between its own check and here is on no later pass.
	r.askSignInsOf(s)
	return s.ctx, func() {
		r.mu.Lock()
		delete(r.open, s)
		if s.expiry != nil {
			s.expiry.Stop()
		}
		r.mu.Unlock()
		end()
	}
}

// Accept upgrades a request Hold keeps, once may admits its person, and keeps may to ask again for as long as the socket
// is open. Any error it returns is already answered. No socket opens outside a Hold.
func Accept(w http.ResponseWriter, r *http.Request, may Check) (*Conn, error) {
	s, ok := r.Context().Value(socketKey{}).(*socket)
	if !ok {
		err := errors.New("a socket opened outside opensocket.Hold")
		httpx.WriteError(w, err)
		return nil, err
	}
	// Kept before it is asked, so a commit during the answer is on the next pass.
	s.reg.mu.Lock()
	s.may, s.viewer = may, context.WithoutCancel(r.Context())
	s.reg.mu.Unlock()
	if err := may(r.Context()); err != nil {
		httpx.WriteError(w, err)
		return nil, err
	}
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return nil, fmt.Errorf("upgrade socket: %w", err)
	}
	return &Conn{ws: ws, s: s}, nil
}

// Run asks after each commit that could change an answer, until ctx ends, so an idle socket ends too.
func (r *Registry) Run(ctx context.Context) {
	for {
		signIn, access := r.changes.SignIn.Next(), r.changes.Access.Next()
		r.settle()
		select {
		case <-ctx.Done():
			return
		case <-signIn:
		case <-access:
		}
	}
}

// AskAccess asks every socket's check now, for a change no table Changes.Access watches tells apart, such as a doc moved
// to another folder.
func (r *Registry) AskAccess() {
	r.asking.Lock()
	defer r.asking.Unlock()
	r.askAccess()
}

// settle asks again if a commit since the last pass could change an answer, and returns once every refused socket ended.
func (r *Registry) settle() {
	r.asking.Lock()
	defer r.asking.Unlock()
	if spent(&r.signInFence, r.changes.SignIn) {
		r.askSignIns(r.sockets())
	}
	if spent(&r.accessFence, r.changes.Access) {
		r.askAccess()
	}
}

// spent reports whether b notified since fence was taken, and takes the next one.
func spent(fence *<-chan struct{}, b *wake.Broadcast) bool {
	select {
	case <-*fence:
		*fence = b.Next()
		return true
	default:
		return false
	}
}

func (r *Registry) sockets() []*socket {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]*socket, 0, len(r.open))
	for s := range r.open {
		out = append(out, s)
	}
	return out
}

func (r *Registry) askSignInsOf(s *socket) {
	r.asking.Lock()
	defer r.asking.Unlock()
	r.askSignIns([]*socket{s})
}

// askSignIns ends the sockets whose sign-in is over, in one read however many there are; the caller holds asking.
func (r *Registry) askSignIns(sockets []*socket) {
	var ids []string
	for _, s := range sockets {
		if s.credential != "" {
			ids = append(ids, s.credential)
		}
	}
	if len(ids) == 0 || r.changes.SignIns == nil {
		return
	}
	now := time.Now()
	still, err := r.changes.SignIns.LiveSocketHolders(context.Background(), ids, now)
	if err != nil {
		still, err = r.changes.SignIns.LiveSocketHolders(context.Background(), ids, now)
	}
	if err != nil {
		// Fail closed: a sign-in that cannot be checked is not kept open; a browser reconnects and signs in again.
		r.changes.Log.Warn("open sockets: sign-ins could not be checked; closing them", "error", err)
	}
	ended := 0
	for _, s := range sockets {
		until, ok := still[s.credential]
		if s.credential != "" && !ok {
			s.end()
			ended++
			continue
		}
		if !until.IsZero() {
			r.askAt(s, until.Sub(now))
		}
	}
	if ended > 0 {
		r.changes.Log.Info("open sockets closed with their sign-in", "sockets", ended)
	}
}

// askAt asks s's sign-in again in d, when it runs out: no commit announces that.
func (r *Registry) askAt(s *socket, d time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, open := r.open[s]; !open {
		return
	}
	if s.expiry != nil {
		s.expiry.Reset(d)
		return
	}
	s.expiry = time.AfterFunc(d, func() {
		defer logging.Recover(r.changes.Log, "open socket expiry")
		r.askSignInsOf(s)
	})
}

// askAccess ends the sockets whose check now refuses or cannot answer; the caller holds asking.
func (r *Registry) askAccess() {
	share := func(ctx context.Context) context.Context { return ctx }
	if r.changes.Share != nil {
		share = r.changes.Share()
	}
	for _, s := range r.sockets() {
		r.mu.Lock()
		may, viewer := s.may, s.viewer
		r.mu.Unlock()
		if may == nil || s.ctx.Err() != nil {
			continue
		}
		ctx := share(viewer)
		if may(ctx) == nil {
			continue
		}
		// Asked once more, since a check may answer a read that failed as a refusal; a real one comes from the memo.
		if err := may(ctx); err != nil {
			s.end()
			r.changes.Log.Info("open socket closed: its person may no longer hold it", "reason", err)
		}
	}
}

// admitted reports whether the socket may still carry a message, asking first if a commit could have changed that.
func (s *socket) admitted() bool {
	s.reg.settle()
	return s.ctx.Err() == nil
}

// Conn is an open socket that carries nothing in either direction once a check refused its person.
type Conn struct {
	ws *websocket.Conn
	s  *socket
}

// Read reads the next message; ending ctx, or the socket's person losing it, closes the connection.
func (c *Conn) Read(ctx context.Context) (websocket.MessageType, []byte, error) {
	typ, p, err := c.ws.Read(ctx)
	if err != nil {
		return 0, nil, err
	}
	if !c.s.admitted() {
		return 0, nil, ErrEnded
	}
	return typ, p, nil
}

// WriteWithin is Write that gives the peer d to take the message. The time starts once the socket may carry it, so a
// slow check of another socket never counts against this one.
func (c *Conn) WriteWithin(ctx context.Context, d time.Duration, typ websocket.MessageType, p []byte) error {
	if !c.s.admitted() {
		return ErrEnded
	}
	ctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	return c.ws.Write(ctx, typ, p)
}

// Write sends one message, waiting as long as ctx lets the peer take to read it.
func (c *Conn) Write(ctx context.Context, typ websocket.MessageType, p []byte) error {
	if !c.s.admitted() {
		return ErrEnded
	}
	return c.ws.Write(ctx, typ, p)
}

// CloseRead reads and drops what the peer sends, for a socket that only writes; the context it returns ends with it.
func (c *Conn) CloseRead(ctx context.Context) context.Context { return c.ws.CloseRead(ctx) }

// SetReadLimit bounds the largest message Read takes.
func (c *Conn) SetReadLimit(n int64) { c.ws.SetReadLimit(n) }

// Close ends the socket with a close frame.
func (c *Conn) Close(code websocket.StatusCode, reason string) error { return c.ws.Close(code, reason) }

// CloseNow drops the socket at once.
func (c *Conn) CloseNow() error { return c.ws.CloseNow() }
