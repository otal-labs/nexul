package live

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/opensocket/opensockettest"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// serveHub wraps a hub in an httptest server. The handler blocks in the hub's
// read loop until the client disconnects, so Close is how tests end it.
func serveHub(t *testing.T, hub *Hub) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(opensockettest.Hold(hub))
	t.Cleanup(srv.Close)
	return srv
}

// dialClient connects a browser-style client and waits until the hub has
// registered it, so a subsequent Publish is guaranteed to arrive.
func dialClient(t *testing.T, hub *Hub, srv *httptest.Server) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	conn, _, err := websocket.Dial(ctx, "ws"+srv.URL[len("http"):], nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.CloseNow() }) //nolint:errcheck // a close error says nothing about what the test checks

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		hub.mu.Lock()
		n := len(hub.clients)
		hub.mu.Unlock()
		if n == 1 {
			return conn
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("hub never registered the client")
	return nil
}

func readFrame(t *testing.T, conn *websocket.Conn) Frame {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, data, err := conn.Read(ctx)
	require.NoError(t, err)
	var f Frame
	require.NoError(t, json.Unmarshal(data, &f))
	return f
}

// everyone is an audience that lets every socket read every frame.
func everyone(string, any) func(context.Context) bool {
	return func(context.Context) bool { return true }
}

func TestHub_PublishFansOutToConnectedClients(t *testing.T) {
	hub := New(testLogger())
	hub.SetAudience(everyone)
	srv := serveHub(t, hub)
	conn := dialClient(t, hub, srv)

	require.NoError(t, hub.Publish(context.Background(), "runner.connected", map[string]any{"runner_id": "r-1", "labels": []string(nil)}))
	f := readFrame(t, conn)
	assert.Equal(t, "runner.connected", f.Topic)
	assert.Equal(t, "event", f.Type)
	assert.Equal(t, map[string]any{"runner_id": "r-1", "labels": []any{}}, f.Payload, "a nil slice reaches the browser as []")
}

// TestHub_PublishWithNoAudienceReachesNobody: a hub nobody gave an audience sends no frame, so a wiring that forgets the
// read checks leaks nothing.
func TestHub_PublishWithNoAudienceReachesNobody(t *testing.T) {
	hub := New(testLogger())
	srv := serveHub(t, hub)
	conn := dialClient(t, hub, srv)
	require.NoError(t, hub.Publish(context.Background(), "secret", map[string]string{"body": "x"}))
	hub.SetAudience(everyone)
	require.NoError(t, hub.Publish(context.Background(), "public", nil))
	assert.Equal(t, "public", readFrame(t, conn).Topic, "the first frame the socket gets is the one after the audience")
}

func TestHub_PublishWithNoClientsIsNoOp(t *testing.T) {
	hub := New(testLogger())
	require.NoError(t, hub.Publish(context.Background(), "runner.connected", map[string]string{"runner_id": "r-1"}))
}

func TestHub_PublishUnencodablePayloadErrors(t *testing.T) {
	hub := New(testLogger())
	hub.SetAudience(everyone)
	err := hub.Publish(context.Background(), "runner.connected", make(chan int))
	require.Error(t, err)
}

// TestHub_AudienceKeepsAFrameFromSocketsItRefuses has two people connected and an audience that lets one of them
// read the frame: only that socket receives it, and the next frame the other may read still arrives.
func TestHub_AudienceKeepsAFrameFromSocketsItRefuses(t *testing.T) {
	hub := New(testLogger())
	hub.SetAudience(func(topic string, _ any) func(context.Context) bool {
		return func(ctx context.Context) bool {
			actor, _ := identity.ActorFromCtx(ctx)
			return topic == "public" || actor.ID == "alice"
		}
	})
	srv := httptest.NewServer(opensockettest.Hold(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := identity.WithActor(r.Context(), identity.Actor{ID: r.URL.Query().Get("user")})
		hub.ServeHTTP(w, r.WithContext(ctx))
	})))
	t.Cleanup(srv.Close)
	dial := func(user string) *websocket.Conn {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		t.Cleanup(cancel)
		conn, _, err := websocket.Dial(ctx, "ws"+srv.URL[len("http"):]+"?user="+user, nil)
		require.NoError(t, err)
		t.Cleanup(func() { _ = conn.CloseNow() }) //nolint:errcheck // a close error says nothing about what the test checks
		return conn
	}
	alice, bob := dial("alice"), dial("bob")
	require.Eventually(t, func() bool {
		hub.mu.Lock()
		defer hub.mu.Unlock()
		return len(hub.clients) == 2
	}, 3*time.Second, 5*time.Millisecond)

	require.NoError(t, hub.Publish(context.Background(), "private", map[string]string{"title": "secret"}))
	require.NoError(t, hub.Publish(context.Background(), "public", map[string]string{"id": "1"}))

	assert.Equal(t, "private", readFrame(t, alice).Topic)
	assert.Equal(t, "public", readFrame(t, alice).Topic)
	assert.Equal(t, "public", readFrame(t, bob).Topic, "bob's first frame is the one he may read")
}

func TestHub_Publish_ChecksTheAudienceOncePerPersonNotPerSocket(t *testing.T) {
	hub := New(testLogger())
	var prepares, checks int
	hub.SetAudience(func(string, any) func(context.Context) bool {
		prepares++
		return func(context.Context) bool {
			checks++
			return false
		}
	})
	for _, user := range []string{"alice", "alice", "alice", "bob"} {
		hub.add(t.Context(), &client{userID: user})
	}

	require.NoError(t, hub.Publish(context.Background(), "chat.agent.stream", map[string]string{"conversation_id": "c-1"}))

	assert.Equal(t, 2, checks)
	assert.Equal(t, 1, prepares, "the frame is prepared once for everyone")
}

// TestHub_Publish_ASocketThatStopsReadingHoldsUpNobody fills a socket that never reads: publishing carries on for
// the reader beside it, and the stalled socket is dropped so it reconnects.
func TestHub_Publish_ASocketThatStopsReadingHoldsUpNobody(t *testing.T) {
	hub := New(testLogger())
	hub.SetAudience(everyone)
	srv := serveHub(t, hub)
	ctx := t.Context()
	stalled, _, err := websocket.Dial(ctx, "ws"+srv.URL[len("http"):], nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = stalled.CloseNow() }) //nolint:errcheck // a close error says nothing about what the test checks
	reader, _, err := websocket.Dial(ctx, "ws"+srv.URL[len("http"):], nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = reader.CloseNow() }) //nolint:errcheck // a close error says nothing about what the test checks
	reader.SetReadLimit(1 << 20)
	require.Eventually(t, func() bool {
		hub.mu.Lock()
		defer hub.mu.Unlock()
		return len(hub.clients) == 2
	}, 3*time.Second, 5*time.Millisecond)

	const frames = 400
	received := make(chan struct{})
	read := make(chan struct{})
	got := 0
	go func() {
		defer close(received)
		for range frames {
			if _, _, err := reader.Read(ctx); err != nil {
				return
			}
			got++
			read <- struct{}{}
		}
	}()
	payload := map[string]string{"text": strings.Repeat("x", 64<<10)}
	published := make(chan struct{})
	// Each frame waits for the reader, so only the socket that never reads can fall behind, however loaded the machine.
	go func() {
		defer close(published)
		for range frames {
			_ = hub.Publish(ctx, "chat.agent.stream", payload) //nolint:errcheck // the test checks what the reader gets, not the publish
			select {
			case <-read:
			case <-received:
				return
			}
		}
	}()

	for _, done := range []chan struct{}{received, published} {
		select {
		case <-done:
		case <-time.After(WriteTimeout / 2):
			t.Fatal("the reader waited on the stalled socket")
		}
	}
	assert.Equal(t, frames, got, "the reader got every frame")
	// Publish drops a full client before it returns, so the last Publish returning is the signal that it is gone.
	hub.mu.Lock()
	defer hub.mu.Unlock()
	assert.Len(t, hub.clients, 1, "the stalled socket was dropped")
}

// openSockets is how many sockets hub knows.
func openSockets(hub *Hub) int {
	hub.mu.Lock()
	defer hub.mu.Unlock()
	return len(hub.clients)
}

// serveAs serves hub to sockets that name their person in the query, and dials them.
func serveAs(t *testing.T, hub *Hub) func(user string) *websocket.Conn {
	t.Helper()
	srv := httptest.NewServer(opensockettest.Hold(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hub.ServeHTTP(w, r.WithContext(identity.WithActor(r.Context(), identity.Actor{ID: r.URL.Query().Get("user")})))
	})))
	t.Cleanup(srv.Close)
	return func(user string) *websocket.Conn {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		t.Cleanup(cancel)
		before := openSockets(hub)
		conn, _, err := websocket.Dial(ctx, "ws"+srv.URL[len("http"):]+"?user="+user, nil)
		require.NoError(t, err)
		t.Cleanup(func() { _ = conn.CloseNow() }) //nolint:errcheck // a close error says nothing about what the test checks
		require.Eventually(t, func() bool { return openSockets(hub) == before+1 }, 3*time.Second, 5*time.Millisecond)
		return conn
	}
}

func TestHub_GoneHearsOfAPersonOnlyWhenTheirLastSocketCloses(t *testing.T) {
	hub := New(testLogger())
	gone := make(chan string, 4)
	hub.SetGone(func(userID string) { gone <- userID })
	dial := serveAs(t, hub)
	tab, phone := dial("alice"), dial("alice")
	dial("bob")

	require.NoError(t, tab.Close(websocket.StatusNormalClosure, ""))
	require.Eventually(t, func() bool { return openSockets(hub) == 2 }, 3*time.Second, 5*time.Millisecond)
	assert.Empty(t, gone, "alice still has her phone connected")

	require.NoError(t, phone.Close(websocket.StatusNormalClosure, ""))
	select {
	case who := <-gone:
		assert.Equal(t, "alice", who)
	case <-time.After(3 * time.Second):
		t.Fatal("nobody heard that alice's last socket closed")
	}
	assert.Empty(t, gone)
}

// A socket that opens from a mark is sent what was published since it, once and in order, ahead of the live frames, and
// only what its person may read as it opens.
func TestHub_ASocketOpenedFromAMark_GetsTheFramesPublishedSince(t *testing.T) {
	hub := New(testLogger())
	hub.SetPassing("passing")
	var refused atomic.Value
	refused.Store("")
	hub.SetAudience(func(topic string, _ any) func(context.Context) bool {
		return func(ctx context.Context) bool {
			actor, _ := identity.ActorFromCtx(ctx)
			return actor.ID == "alice" && topic != refused.Load()
		}
	})
	var mark int64
	srv := httptest.NewServer(opensockettest.Hold(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := identity.WithActor(r.Context(), identity.Actor{ID: "alice"})
		if r.URL.Query().Has("marked") {
			ctx = WithMark(ctx, mark)
		}
		hub.ServeHTTP(w, r.WithContext(ctx))
	})))
	t.Cleanup(srv.Close)
	open := func(query string) *websocket.Conn {
		before := openSockets(hub)
		conn, _, err := websocket.Dial(t.Context(), "ws"+srv.URL[len("http"):]+query, nil)
		require.NoError(t, err)
		t.Cleanup(func() { _ = conn.CloseNow() }) //nolint:errcheck // a close error says nothing about what the test checks
		require.Eventually(t, func() bool { return openSockets(hub) == before+1 }, 3*time.Second, 5*time.Millisecond)
		return conn
	}
	publish := func(topic string) {
		require.NoError(t, hub.Publish(t.Context(), topic, map[string]string{"id": topic}))
	}

	publish("nobody waits")
	hub.Mark(time.Minute)
	publish("before the mark")
	mark = hub.Mark(time.Minute)
	for _, topic := range []string{"first", "taken away", "passing", "second"} {
		publish(topic)
	}
	refused.Store("taken away")
	marked, unmarked := open("?marked"), open("")
	publish("live")

	for _, want := range []string{"first", "second", "live"} {
		f := readFrame(t, marked)
		assert.Equal(t, want, f.Topic)
		assert.Equal(t, map[string]any{"id": want}, f.Payload)
	}
	assert.Equal(t, "live", readFrame(t, unmarked).Topic, "a socket with no mark gets nothing from before it opened")

	for range heldFrames + 1 {
		publish("more than are held")
	}
	behind := open("?marked")
	publish("live")
	missed := readFrame(t, behind)
	assert.Equal(t, "missed", missed.Type, "told to read everything again, instead of a part of what it missed")
	assert.Equal(t, "live", readFrame(t, behind).Topic)
}

// Frames are held for a socket still opening and for nobody else, and never more than the newest few.
func TestHub_HoldsFramesOnlyWhileASocketMayOpen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hub := New(testLogger())
		hub.SetAudience(everyone)
		publish := func(n int) {
			for range n {
				require.NoError(t, hub.Publish(t.Context(), "t", nil))
			}
		}
		publish(3)
		assert.Empty(t, hub.held, "nobody waits")

		mark := hub.Mark(time.Second)
		publish(heldFrames + 5)
		assert.Len(t, hub.held, heldFrames)
		assert.Equal(t, mark+heldFrames+5, hub.held[len(hub.held)-1].seq, "the newest are kept")

		time.Sleep(2 * time.Second)
		publish(1)
		assert.Empty(t, hub.held, "the ticket ran out")
	})
}
