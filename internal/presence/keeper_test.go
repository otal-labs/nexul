package presence

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/harness/harnesstest"
	"github.com/otal-labs/nexul/internal/pairing"
)

type fakeConn struct {
	done      chan struct{}
	closeOnce sync.Once
}

func newFakeConn() *fakeConn { return &fakeConn{done: make(chan struct{})} }

func (c *fakeConn) Done() <-chan struct{} { return c.done }

func (c *fakeConn) Close() error {
	c.closeOnce.Do(func() { close(c.done) })
	return nil
}

// dropServerSide simulates T3 closing the socket.
func (c *fakeConn) dropServerSide() { c.closeOnce.Do(func() { close(c.done) }) }

// fakeT3 records dials per computer ID and hands out fakeConns.
type fakeT3 struct {
	mu       sync.Mutex
	dials    map[string]int
	conns    map[string]*fakeConn
	dialErrs map[string]error
	dialed   chan string
}

func newFakeT3() *fakeT3 {
	return &fakeT3{dials: map[string]int{}, conns: map[string]*fakeConn{}, dialErrs: map[string]error{}, dialed: make(chan string, 64)}
}

func (f *fakeT3) hold(_ context.Context, s harness.Session) (harness.Conn, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dials[s.Name]++
	f.dialed <- s.Name
	if err := f.dialErrs[s.Name]; err != nil {
		return nil, err
	}
	c := newFakeConn()
	f.conns[s.Name] = c
	return c, nil
}

func (f *fakeT3) conn(id string) *fakeConn {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.conns[id]
}

func (f *fakeT3) dialCount(id string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.dials[id]
}

func waitDial(t *testing.T, f *fakeT3, want string) {
	t.Helper()
	select {
	case id := <-f.dialed:
		require.Equal(t, want, id)
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for dial of %s", want)
	}
}

func computer(id string) pairing.Computer {
	return pairing.Computer{ID: id, Kind: harness.KindT3Code, Name: id, ServerURL: "https://" + id + ".example.com", TokenExpiresAt: time.Now().Add(time.Hour), BearerToken: "tok-" + id}
}

type sessionsFunc struct {
	mu        sync.Mutex
	computers []pairing.Computer
}

func (s *sessionsFunc) set(cs ...pairing.Computer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.computers = cs
}

func (s *sessionsFunc) list(context.Context, string) ([]pairing.Computer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]pairing.Computer(nil), s.computers...), nil
}

const testLinger = 20 * time.Millisecond

func newTestKeeper(sessions *sessionsFunc, t3 *fakeT3) *Keeper {
	return New(Config{Sessions: sessions.list, Harnesses: harnesstest.Registry(&harnesstest.Client{HoldFn: t3.hold}), Linger: 20 * time.Millisecond})
}

func TestKeeper_ConnectsOnFirstBrowserSocket(t *testing.T) {
	t.Parallel()
	sessions := &sessionsFunc{}
	sessions.set(computer("c1"), computer("c2"))
	t3 := newFakeT3()
	k := newTestKeeper(sessions, t3)

	k.Connected("u1")
	got := map[string]bool{}
	for range 2 {
		select {
		case id := <-t3.dialed:
			got[id] = true
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for dials")
		}
	}
	assert.True(t, got["c1"] && got["c2"], "both computers dialed, got %v", got)
}

func TestKeeper_LastDisconnectClosesAfterLinger(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sessions := &sessionsFunc{}
		sessions.set(computer("c1"))
		t3 := newFakeT3()
		k := newTestKeeper(sessions, t3)

		k.Connected("u1")
		k.Connected("u1") // second tab
		waitDial(t, t3, "c1")

		k.Disconnected("u1")
		conn := t3.conn("c1")
		require.NotNil(t, conn)
		time.Sleep(time.Minute)
		synctest.Wait()
		select {
		case <-conn.done:
			t.Fatal("connection closed while one browser socket remained")
		default:
		}

		k.Disconnected("u1")
		time.Sleep(testLinger)
		synctest.Wait()
		select {
		case <-conn.done:
		default:
			t.Fatal("connection not closed after last disconnect + linger")
		}
	})
}

func TestKeeper_ReconnectWithinLingerKeepsConnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sessions := &sessionsFunc{}
		sessions.set(computer("c1"))
		t3 := newFakeT3()
		k := newTestKeeper(sessions, t3)

		k.Connected("u1")
		waitDial(t, t3, "c1")
		conn := t3.conn("c1")

		k.Disconnected("u1")
		k.Connected("u1") // page refresh inside the linger window
		time.Sleep(4 * testLinger)
		synctest.Wait()
		select {
		case <-conn.done:
			t.Fatal("connection dropped across a page refresh")
		default:
		}
		assert.Equal(t, 1, t3.dialCount("c1"), "no redial across a refresh")

		k.Disconnected("u1")
		time.Sleep(testLinger)
	})
}

func TestKeeper_RedialsWhenServerDrops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sessions := &sessionsFunc{}
		sessions.set(computer("c1"))
		t3 := newFakeT3()
		k := newTestKeeper(sessions, t3)

		k.Connected("u1")
		waitDial(t, t3, "c1")
		t3.conn("c1").dropServerSide()
		waitDial(t, t3, "c1") // redial after backoff

		k.Disconnected("u1")
		time.Sleep(testLinger)
	})
}

func TestKeeper_RefreshPicksUpNewComputerAndDropsDeleted(t *testing.T) {
	t.Parallel()
	sessions := &sessionsFunc{}
	sessions.set(computer("c1"))
	t3 := newFakeT3()
	k := newTestKeeper(sessions, t3)

	k.Connected("u1")
	waitDial(t, t3, "c1")
	c1 := t3.conn("c1")

	sessions.set(computer("c2")) // c1 deleted, c2 paired
	k.Refresh("u1")
	waitDial(t, t3, "c2")
	select {
	case <-c1.done:
	case <-time.After(2 * time.Second):
		t.Fatal("deleted computer's connection not closed")
	}
}

func TestKeeper_AnOlderListReadSlowly_NeverReplacesANewerOne(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sessions := &sessionsFunc{}
		sessions.set(computer("c1"))
		slow := make(chan struct{})
		reads := 0
		t3 := newFakeT3()
		k := New(Config{Harnesses: harnesstest.Registry(&harnesstest.Client{HoldFn: t3.hold}), Linger: testLinger, Sessions: func(ctx context.Context, userID string) ([]pairing.Computer, error) {
			got, err := sessions.list(ctx, userID)
			if reads++; reads == 1 {
				<-slow
			}
			return got, err
		}})

		k.Connected("u1")
		synctest.Wait()
		sessions.set(computer("c1"), computer("c2")) // paired while the first list is on its way
		k.Refresh("u1")
		synctest.Wait()
		conn := t3.conn("c2")
		require.NotNil(t, conn)
		close(slow)
		synctest.Wait()
		select {
		case <-conn.done:
			t.Error("the older list let go of the new computer")
		default:
		}

		k.Disconnected("u1")
		time.Sleep(testLinger)
		synctest.Wait()
	})
}

func TestKeeper_RefreshAfterAKindSwitch_HoldsTheComputerOnItsNewKind(t *testing.T) {
	t.Parallel()
	sessions := &sessionsFunc{}
	sessions.set(computer("c1"))
	v1, v2 := newFakeT3(), newFakeT3()
	k := New(Config{Sessions: sessions.list, Linger: 20 * time.Millisecond, Harnesses: harness.Registry{
		harness.KindT3Code:   &harnesstest.Client{KindValue: harness.KindT3Code, HoldFn: v1.hold},
		harness.KindT3CodeV2: &harnesstest.Client{KindValue: harness.KindT3CodeV2, HoldFn: v2.hold},
	}})

	k.Connected("u1")
	waitDial(t, v1, "c1")
	moved := computer("c1")
	moved.Kind = harness.KindT3CodeV2
	sessions.set(moved)
	k.Refresh("u1")
	waitDial(t, v2, "c1")
	select {
	case <-v1.conn("c1").done:
	case <-time.After(2 * time.Second):
		t.Fatal("the connection held under the old kind was not closed")
	}
}

func TestKeeper_RefreshAfterAMoveToTheRunner_HoldsTheComputerOnItsNewSession(t *testing.T) {
	t.Parallel()
	sessions := &sessionsFunc{}
	sessions.set(computer("c1"))
	t3 := newFakeT3()
	k := newTestKeeper(sessions, t3)

	k.Connected("u1")
	waitDial(t, t3, "c1")
	tunnelConn := t3.conn("c1")
	moved := computer("c1")
	moved.ServerURL = "http://c1.nexul-computer.invalid"
	moved.BearerToken = "tok-runner"
	sessions.set(moved)
	k.Refresh("u1")
	waitDial(t, t3, "c1")
	select {
	case <-tunnelConn.done:
	case <-time.After(2 * time.Second):
		t.Fatal("the connection held through the tunnel was not closed")
	}
}

func TestKeeper_RejectedSession_ReadsRejectedWithoutRedialingUntilRepaired(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sessions := &sessionsFunc{}
		sessions.set(computer("c1"))
		t3 := newFakeT3()
		t3.mu.Lock()
		t3.dialErrs["c1"] = harness.ErrSessionRejected
		t3.mu.Unlock()
		k := newTestKeeper(sessions, t3)

		k.Connected("u1")
		waitDial(t, t3, "c1")
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		assert.Equal(t, 1, t3.dialCount("c1"), "no redial after a rejected session")
		assert.Equal(t, map[string]string{"c1": StateRejected}, k.Status("u1"))

		k.Refresh("u1")
		synctest.Wait()
		assert.Equal(t, 1, t3.dialCount("c1"), "the same rejected session is not dialed again")

		t3.mu.Lock()
		delete(t3.dialErrs, "c1")
		t3.mu.Unlock()
		repaired := computer("c1")
		repaired.BearerToken = "tok-repaired"
		sessions.set(repaired)
		k.Refresh("u1")
		waitDial(t, t3, "c1")

		k.Disconnected("u1")
		time.Sleep(testLinger)
	})
}

func TestKeeper_RefreshWhileOfflineIsNoop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sessions := &sessionsFunc{}
		sessions.set(computer("c1"))
		t3 := newFakeT3()
		k := newTestKeeper(sessions, t3)

		k.Refresh("u1")
		synctest.Wait()
		select {
		case id := <-t3.dialed:
			t.Fatalf("dialed %s for an offline user", id)
		default:
		}
	})
}

func TestKeeper_OnlineFollowsFirstSocketAndLingerEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		k := New(Config{Sessions: (&sessionsFunc{}).list, Linger: 300 * time.Millisecond})
		changed := make(chan string, 8)
		k.SetOnlineChanged(func(userID string) { changed <- userID })

		k.Connected("u1")
		require.Equal(t, "u1", <-changed, "first socket announces the user online")
		k.Connected("u1") // second tab
		k.Disconnected("u1")
		synctest.Wait()
		assert.Empty(t, changed, "a second tab or one of two closing is not a presence change")
		assert.Equal(t, map[string]bool{"u1": true}, k.Online())

		k.Disconnected("u1")
		time.Sleep(299 * time.Millisecond)
		synctest.Wait()
		assert.True(t, k.Online()["u1"], "online through the linger window, so a refresh never reads as offline")
		time.Sleep(time.Millisecond)
		synctest.Wait()
		require.Len(t, changed, 1, "going offline after the linger window was announced")
		assert.Equal(t, "u1", <-changed)
		assert.Empty(t, k.Online())
	})
}

// dialLevels records the level of every failed-dial log line.
type dialLevels struct {
	mu  sync.Mutex
	got []slog.Level
}

func (d *dialLevels) Enabled(context.Context, slog.Level) bool { return true }
func (d *dialLevels) WithAttrs([]slog.Attr) slog.Handler       { return d }
func (d *dialLevels) WithGroup(string) slog.Handler            { return d }

func (d *dialLevels) Handle(_ context.Context, r slog.Record) error {
	if r.Message == "presence: dial failed, retrying" {
		d.mu.Lock()
		d.got = append(d.got, r.Level)
		d.mu.Unlock()
	}
	return nil
}

func (d *dialLevels) levels() []slog.Level {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.got)
}

func TestKeeper_ProtocolRefusal_KeepsRetryingButWarnsOncePerRefusal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sessions := &sessionsFunc{}
		sessions.set(computer("c1"))
		t3 := newFakeT3()
		refuse := func(on bool) {
			t3.mu.Lock()
			defer t3.mu.Unlock()
			delete(t3.dialErrs, "c1")
			if on {
				t3.dialErrs["c1"] = harness.ProtocolRefusal("T3 Code on c1 went back to its old orchestrator; Nexul only moves forward. Update T3 Code there.")
			}
		}
		logs := &dialLevels{}
		k := New(Config{Sessions: sessions.list, Harnesses: harnesstest.Registry(&harnesstest.Client{HoldFn: t3.hold}), Logger: slog.New(logs), Linger: time.Millisecond})

		refuse(true)
		k.Connected("u1")
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		refused := t3.dialCount("c1")
		assert.Greater(t, refused, 3, "keeps retrying, so updating T3 Code recovers on its own")
		levels := logs.levels()
		require.Len(t, levels, refused)
		assert.Equal(t, slog.LevelWarn, levels[0])
		assert.Equal(t, slices.Repeat([]slog.Level{slog.LevelDebug}, refused-1), levels[1:])

		refuse(false)
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		require.Equal(t, map[string]string{"c1": StateConnected}, k.Status("u1"), "the update was picked up without a re-pair")
		refuse(true)
		t3.conn("c1").dropServerSide()
		time.Sleep(time.Minute)
		synctest.Wait()
		assert.Equal(t, slog.LevelWarn, logs.levels()[refused], "going back again after a connection is a new refusal, said once")

		k.Disconnected("u1")
		time.Sleep(time.Second)
	})
}

// watchingT3 is a harness that reports sessions: WatchSessions hands back a conn and reports one update on it.
type watchingT3 struct {
	harnesstest.Client
	update harness.SessionUpdate
	held   chan string
}

func (w *watchingT3) WatchSessions(_ context.Context, s harness.Session, onUpdate func(harness.SessionUpdate)) (harness.Conn, error) {
	w.held <- "watch " + s.Name
	onUpdate(w.update)
	return newFakeConn(), nil
}

func TestKeeper_HarnessThatReportsSessions_PassesEachChangeOnWithItsUserAndComputer(t *testing.T) {
	t.Parallel()
	sessions := &sessionsFunc{}
	sessions.set(computer("c1"))
	heard := make(chan string, 4)
	client := &watchingT3{update: harness.SessionUpdate{SessionID: "th-1", Latest: "run-2", Working: true}, held: make(chan string, 4)}
	client.HoldFn = func(context.Context, harness.Session) (harness.Conn, error) {
		client.held <- "hold"
		return newFakeConn(), nil
	}
	k := New(Config{Sessions: sessions.list, Harnesses: harness.Registry{harness.KindT3Code: client}, Linger: 20 * time.Millisecond})
	k.SetOnSession(func(userID, computerID string, u harness.SessionUpdate) {
		heard <- userID + " " + computerID + " " + u.SessionID + " " + u.Latest
	})

	k.Connected("u1")

	assert.Equal(t, "watch c1", <-client.held, "the held connection is the one that reports sessions")
	assert.Equal(t, "u1 c1 th-1 run-2", <-heard)
}

func TestKeeper_NobodyListening_HoldsWithoutWatchingSessions(t *testing.T) {
	t.Parallel()
	sessions := &sessionsFunc{}
	sessions.set(computer("c1"))
	client := &watchingT3{held: make(chan string, 4)}
	client.HoldFn = func(context.Context, harness.Session) (harness.Conn, error) {
		client.held <- "hold"
		return newFakeConn(), nil
	}
	k := New(Config{Sessions: sessions.list, Harnesses: harness.Registry{harness.KindT3Code: client}, Linger: 20 * time.Millisecond})

	k.Connected("u1")

	assert.Equal(t, "hold", <-client.held)
}

// stateLog records each per-computer state change the keeper announces.
type stateLog struct {
	mu      sync.Mutex
	changes []string
}

func (l *stateLog) record(userID, computerID, state string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.changes = append(l.changes, userID+"/"+computerID+"="+state)
}

func (l *stateLog) all() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.changes)
}

// of is what the listener was told of one computer, in order.
func (l *stateLog) of(computerID string) []string {
	var out []string
	for _, change := range l.all() {
		if state, ok := strings.CutPrefix(change, "u1/"+computerID+"="); ok {
			out = append(out, state)
		}
	}
	return out
}

func TestKeeper_StateChanges_ReachTheListenerOncePerChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sessions := &sessionsFunc{}
		sessions.set(computer("c1"))
		t3 := newFakeT3()
		log := &stateLog{}
		k := New(Config{Sessions: sessions.list, Harnesses: harnesstest.Registry(&harnesstest.Client{HoldFn: t3.hold}), Linger: testLinger, OnState: log.record})

		k.Connected("u1")
		synctest.Wait()
		require.Equal(t, []string{"u1/c1=connecting", "u1/c1=connected"}, log.all())

		t3.conn("c1").dropServerSide()
		synctest.Wait()
		time.Sleep(initialBackoff)
		synctest.Wait()
		require.Equal(t, []string{"u1/c1=connecting", "u1/c1=connected", "u1/c1=connecting", "u1/c1=connected"}, log.all(), "a drop and redial")

		sessions.set()
		k.Refresh("u1")
		synctest.Wait()
		assert.Equal(t, "u1/c1=", log.all()[len(log.all())-1], "an unpaired computer is no longer held")

		k.Disconnected("u1")
		time.Sleep(testLinger)
	})
}

// TestKeeper_StatesReachTheListenerInTheOrderTheyHappened: a browser keeps the last state it is told, so a late
// "connecting" would leave a connected computer reading as still connecting until its connection next drops.
func TestKeeper_StatesReachTheListenerInTheOrderTheyHappened(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var held, repaired []pairing.Computer
		for i := range 20 {
			c := computer(fmt.Sprintf("c%d", i))
			held = append(held, c)
			c.BearerToken += "-new"
			repaired = append(repaired, c)
		}
		sessions := &sessionsFunc{}
		sessions.set(held...)
		t3 := newFakeT3()
		log := &stateLog{}
		k := New(Config{Sessions: sessions.list, Harnesses: harnesstest.Registry(&harnesstest.Client{HoldFn: t3.hold}), Linger: testLinger, OnState: log.record})
		k.Connected("u1")
		synctest.Wait()
		for _, c := range held {
			require.Equal(t, []string{StateConnecting, StateConnected}, log.of(c.ID), c.ID)
		}

		// Each computer is paired again just as its old connection drops.
		sessions.set(repaired...)
		k.Refresh("u1")
		for _, c := range held {
			t3.conn(c.ID).dropServerSide()
		}
		synctest.Wait()
		time.Sleep(initialBackoff)
		synctest.Wait()
		for _, c := range held {
			told := log.of(c.ID)
			require.Equal(t, StateConnected, k.Status("u1")[c.ID], c.ID)
			require.Equal(t, StateConnected, told[len(told)-1], "%s: %v", c.ID, told)
		}

		k.Disconnected("u1")
		time.Sleep(testLinger)
	})
}
