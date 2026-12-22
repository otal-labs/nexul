package opensocket_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/opensocket"
	"github.com/otal-labs/nexul/internal/platform/opensocket/opensockettest"
	"github.com/otal-labs/nexul/internal/platform/wake"
)

// people answers for every sign-in and every room, and counts how often each is asked. fail makes that many reads fail
// before the next answers.
type people struct {
	fail                  int
	mu                    sync.Mutex
	signInReads, roomAsks int
	signedOut, shutOut    map[string]bool
	until                 time.Time
}

func (p *people) LiveSocketHolders(_ context.Context, ids []string, now time.Time) (map[string]time.Time, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.signInReads++
	if p.failed() {
		return nil, errors.New("database is locked")
	}
	out := map[string]time.Time{}
	for _, id := range ids {
		if !p.signedOut[id] && (p.until.IsZero() || now.Before(p.until)) {
			out[id] = p.until
		}
	}
	return out, nil
}

// failed spends one of the failures; the caller holds mu.
func (p *people) failed() bool {
	if p.fail == 0 {
		return false
	}
	p.fail--
	return true
}

func (p *people) may(person string) opensocket.Check {
	return func(context.Context) error {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.roomAsks++
		if p.failed() {
			return errors.New("database is locked")
		}
		if p.shutOut[person] {
			return apperrs.ErrNotFound
		}
		return nil
	}
}

func (p *people) set(change func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	change()
}

// counts returns the reads since it was last called.
func (p *people) counts() (signInReads, roomAsks int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	signInReads, roomAsks = p.signInReads, p.roomAsks
	p.signInReads, p.roomAsks = 0, 0
	return signInReads, roomAsks
}

type fixture struct {
	people         *people
	signIn, access *wake.Broadcast
	reg            *opensocket.Registry
}

func newFixture() fixture {
	f := fixture{people: &people{signedOut: map[string]bool{}, shutOut: map[string]bool{}}, signIn: &wake.Broadcast{}, access: &wake.Broadcast{}, reg: &opensocket.Registry{}}
	f.reg.Watch(opensocket.Changes{SignIns: f.people, SignIn: f.signIn, Access: f.access, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	return f
}

// dial opens an echo socket for each person, signed in by a credential of the same name.
func (f fixture) dial(t *testing.T, names ...string) map[string]*websocket.Conn {
	t.Helper()
	srv := httptest.NewServer(opensockettest.HoldIn(f.reg, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := opensocket.Accept(w, r, f.people.may(r.URL.Query().Get("credential")))
		if err != nil {
			return
		}
		defer func() { _ = conn.CloseNow() }() //nolint:errcheck // the test reads the other end
		for {
			typ, p, err := conn.Read(r.Context())
			if err != nil || conn.Write(r.Context(), typ, p) != nil {
				return
			}
		}
	})))
	t.Cleanup(srv.Close)
	out := map[string]*websocket.Conn{}
	for _, name := range names {
		conn, _, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(srv.URL, "http")+"?credential="+name, nil)
		require.NoError(t, err)
		t.Cleanup(func() { _ = conn.CloseNow() }) //nolint:errcheck // a close error says nothing about what the test checks
		out[name] = conn
	}
	return out
}

// echoes reports whether conn still carries a message there and back.
func echoes(t *testing.T, conn *websocket.Conn) bool {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if conn.Write(ctx, websocket.MessageText, []byte("hi")) != nil {
		return false
	}
	_, _, err := conn.Read(ctx)
	require.NoError(t, ctx.Err(), "the socket neither answered nor closed")
	return err == nil
}

// TestSockets_AskAgainOnlyAfterACommitThatCouldChangeTheAnswer: with nothing running between messages, the very next one
// is refused to whoever lost the socket, everyone else keeps theirs, and no other message reads anything.
func TestSockets_AskAgainOnlyAfterACommitThatCouldChangeTheAnswer(t *testing.T) {
	t.Parallel()
	f := newFixture()
	conns := f.dial(t, "alice", "bob", "carol")
	f.people.counts()

	for range 20 {
		require.True(t, echoes(t, conns["alice"]))
	}
	signIns, asks := f.people.counts()
	assert.Zero(t, signIns+asks, "messages with no such commit between them read nothing")

	f.people.set(func() { f.people.shutOut["bob"] = true })
	f.access.Notify()
	assert.False(t, echoes(t, conns["bob"]), "bob lost the room")
	assert.True(t, echoes(t, conns["alice"]))
	assert.True(t, echoes(t, conns["carol"]))
	signIns, asks = f.people.counts()
	assert.Zero(t, signIns, "a role or a rule ends no sign-in")
	assert.Equal(t, 4, asks, "each socket once, and a refusal confirmed")

	f.people.set(func() { f.people.signedOut["carol"] = true })
	f.signIn.Notify()
	assert.False(t, echoes(t, conns["carol"]), "carol signed out")
	assert.True(t, echoes(t, conns["alice"]))
	signIns, asks = f.people.counts()
	assert.Equal(t, 1, signIns, "one read for every socket")
	assert.Zero(t, asks)
}

// TestSockets_Run_EndsAnIdleSocket: a log tail or a terminal may carry nothing for hours, so it must not take a message.
func TestSockets_Run_EndsAnIdleSocket(t *testing.T) {
	t.Parallel()
	f := newFixture()
	go f.reg.Run(t.Context())
	conn := f.dial(t, "alice")["alice"]
	f.people.set(func() { f.people.shutOut["alice"] = true })
	f.access.Notify()

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	_, _, err := conn.Read(ctx)
	require.Error(t, err)
	require.NoError(t, ctx.Err(), "the socket was still open when the wait ran out")
}

func TestHold_ASignInThatEndedWhileItsSocketOpened_IsRefused(t *testing.T) {
	t.Parallel()
	f := newFixture()
	// The sign-in check passed; the sign-out commits and another socket's message spends its wake before this one is held.
	f.people.set(func() { f.people.signedOut["alice"] = true })

	ctx, release := f.reg.Hold(t.Context(), "alice")
	defer release()
	assert.Error(t, ctx.Err())
}

func TestHold_ASignInThatRunsOut_EndsTheSocketThen(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFixture()
		f.people.until = time.Now().Add(time.Hour)
		ctx, release := f.reg.Hold(t.Context(), "alice")
		defer release()

		time.Sleep(30 * time.Minute)
		f.people.set(func() { f.people.until = time.Now().Add(time.Hour) })
		time.Sleep(45 * time.Minute)
		synctest.Wait()
		require.NoError(t, ctx.Err(), "using the session moved its end")
		time.Sleep(15 * time.Minute)
		synctest.Wait()
		assert.Error(t, ctx.Err())
	})
}

// TestSockets_AReadThatFailsOnce_EndsNothing: whoever still has access must not notice one failed read, and one that
// keeps failing closes the socket, since nobody can say its person still holds it.
func TestSockets_AReadThatFailsOnce_EndsNothing(t *testing.T) {
	t.Parallel()
	for name, commit := range map[string]func(fixture) *wake.Broadcast{
		"the sign-in": func(f fixture) *wake.Broadcast { return f.signIn },
		"the room":    func(f fixture) *wake.Broadcast { return f.access },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixture()
			conn := f.dial(t, "alice")["alice"]
			f.people.set(func() { f.people.fail = 1 })
			commit(f).Notify()
			assert.True(t, echoes(t, conn))
			f.people.set(func() { f.people.fail = 2 })
			commit(f).Notify()
			assert.False(t, echoes(t, conn))
		})
	}
}

// TestWriteWithin_TheTimeStartsOnceTheSocketMayCarryTheMessage: a check that is slow for somebody else's socket holds
// the message back, and must not count as this peer being too slow to take it.
func TestWriteWithin_TheTimeStartsOnceTheSocketMayCarryTheMessage(t *testing.T) {
	t.Parallel()
	f := newFixture()
	const limit = time.Second
	var slow atomic.Bool
	written := make(chan error, 1)
	srv := httptest.NewServer(opensockettest.HoldIn(f.reg, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := opensocket.Accept(w, r, func(context.Context) error {
			if slow.Load() {
				// However late this wakes, the check has outlasted the limit; the write behind it only fills a buffer.
				<-time.After(limit + limit/2)
			}
			return nil
		})
		if err != nil {
			return
		}
		slow.Store(true)
		f.access.Notify()
		written <- conn.WriteWithin(r.Context(), limit, websocket.MessageText, []byte("hi"))
	})))
	t.Cleanup(srv.Close)
	conn, _, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.CloseNow() }) //nolint:errcheck // a close error says nothing about what the test checks
	assert.NoError(t, <-written)
}

func TestAccept_OutsideAHoldOrRefused_OpensNothing(t *testing.T) {
	t.Parallel()
	open := func(may opensocket.Check) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, err := opensocket.Accept(w, r, may)
			assert.Error(t, err)
		})
	}
	for name, tt := range map[string]struct {
		handler http.Handler
		want    int
	}{
		"a route nothing holds":      {open(opensocket.EachFrameChecked), http.StatusInternalServerError},
		"a person the check refuses": {opensockettest.Hold(open(func(context.Context) error { return apperrs.ErrNotFound })), http.StatusNotFound},
	} {
		srv := httptest.NewServer(tt.handler)
		_, resp, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
		require.Error(t, err, name)
		require.NotNil(t, resp, name)
		assert.Equal(t, tt.want, resp.StatusCode, name)
		srv.Close()
	}
}
