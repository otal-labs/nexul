package collab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/opensocket/opensockettest"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// serveHub wraps a hub in an httptest server that injects the acting actor and mounts the id wildcard exactly like production (RequireWS + withIdentity + GET /ws/collab/{id}).
func serveHub(t *testing.T, hub *Hub, actorID string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle("GET /ws/collab/{id}", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(identity.WithActor(r.Context(), identity.Actor{ID: actorID}))
		hub.ServeHTTP(w, r)
	}))
	srv := httptest.NewServer(opensockettest.Hold(mux))
	t.Cleanup(srv.Close)
	return srv
}

func dial(t *testing.T, srv *httptest.Server, path string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, srv.URL+path, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close(websocket.StatusNormalClosure, "") }) //nolint:errcheck // a close error says nothing about what the test checks
	return conn
}

// recv decodes one server frame within a bound.
func recv(t *testing.T, conn *websocket.Conn) ServerMsg {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, data, err := conn.Read(ctx)
	require.NoError(t, err)
	var m ServerMsg
	require.NoError(t, json.Unmarshal(data, &m))
	return m
}

// recvRaw reads one server frame's undecoded bytes so tests can assert the literal wire shape, since Go's json.Unmarshal matches untagged field names case-insensitively and would hide a wrong-case bug a browser's strict-cased JS reader would not tolerate.
func recvRaw(t *testing.T, conn *websocket.Conn) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, data, err := conn.Read(ctx)
	require.NoError(t, err)
	return data
}

func sendJSON(t *testing.T, conn *websocket.Conn, m ClientMsg) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	data, err := json.Marshal(m)
	require.NoError(t, err)
	require.NoError(t, conn.Write(ctx, websocket.MessageText, data))
}

// dialExpectError asserts a join attempt is refused with the given status: coder/websocket returns the response alongside the error on non-101.
func dialExpectError(t *testing.T, srv *httptest.Server, path string, wantStatus int) {
	t.Helper()
	_, resp, err := websocket.Dial(context.Background(), srv.URL+path, nil)
	require.Error(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, wantStatus, resp.StatusCode)
	_ = resp.Body.Close() //nolint:errcheck // a close error says nothing about what the test checks
}

func TestHubRejectsJoinWithoutPermission(t *testing.T) {
	hub := NewHub(testLogger(), newFakeStore(), &fakeAccess{allowed: false, err: nil}, &fakeWriter{}, permissions.DocsWrite, permissions.DocsRead)
	srv := serveHub(t, hub, "alice")

	dialExpectError(t, srv, "/ws/collab/doc-1?mode=edit", http.StatusForbidden)
}

func TestHubRejectsUnknownMode(t *testing.T) {
	hub := NewHub(testLogger(), newFakeStore(), &fakeAccess{allowed: true}, &fakeWriter{}, permissions.DocsWrite, permissions.DocsRead)
	srv := serveHub(t, hub, "alice")

	// The ServeMux pattern requires a non-empty {id}, so the "missing room id" guard is unreachable through routing; the unknown-mode guard is reachable and enforced before the join gate.
	dialExpectError(t, srv, "/ws/collab/doc-1?mode=admin", http.StatusBadRequest)
}

// TestHubRelayAndCommit drives two real sessions: alice's update reaches bob (with its stored seq), alice's commit writes the canonical body, and a late joiner replays the snapshot instead of the trimmed increments.
func TestHubRelayAndCommit(t *testing.T) {
	store := newFakeStore()
	writer := &fakeWriter{}
	hub := NewHub(testLogger(), store, &fakeAccess{allowed: true}, writer, permissions.DocsWrite, permissions.DocsRead)
	srv := serveHub(t, hub, "alice")

	alice := dial(t, srv, "/ws/collab/doc-1?mode=edit")
	bob := dial(t, srv, "/ws/collab/doc-1?mode=view")
	recv(t, alice) // init (empty state)
	recv(t, bob)   // init

	sendJSON(t, alice, ClientMsg{Type: msgHello, ClientID: 101})
	sendJSON(t, alice, ClientMsg{Type: msgUpdate, Update: "YWxpY2UtdXBkYXRl"})

	relay := recv(t, bob)
	assert.Equal(t, msgUpdate, relay.Type)
	assert.Equal(t, "alice", relay.From)
	assert.Equal(t, "YWxpY2UtdXBkYXRl", relay.Payload)
	assert.Equal(t, int64(1), relay.Seq)

	sendJSON(t, alice, ClientMsg{Type: msgCommit, Update: "YWxpY2Utc25hcA==", BaseSeq: 1, Title: "T", Body: `{"type":"doc"}`})
	committed := recv(t, bob)
	assert.Equal(t, msgCommit, committed.Type)

	require.Eventually(t, func() bool { return writer.count() == 1 }, time.Second, 10*time.Millisecond)
	require.Equal(t, `{"type":"doc"}`, writer.calls[0].body)

	// A title-only edit commits with an unchanged body — it must still write
	// (the title lives outside the Y.Doc, so the body-based dedupe alone
	// silently dropped renames), while a fully identical commit stays deduped.
	sendJSON(t, alice, ClientMsg{Type: msgCommit, Update: "YWxpY2Utc25hcA==", BaseSeq: 2, Title: "Renamed", Body: `{"type":"doc"}`})
	renamed := recv(t, bob)
	assert.Equal(t, "Renamed", renamed.Title, "the commit relay must carry the rename so peers update their title inputs")
	require.Eventually(t, func() bool { return writer.count() == 2 }, time.Second, 10*time.Millisecond)
	require.Equal(t, "Renamed", writer.calls[1].title)

	sendJSON(t, alice, ClientMsg{Type: msgCommit, Update: "YWxpY2Utc25hcA==", BaseSeq: 3, Title: "Renamed", Body: `{"type":"doc"}`})
	recv(t, bob)
	sendJSON(t, alice, ClientMsg{Type: msgCommit, Update: "YWxpY2Utc25hcA==", BaseSeq: 4, Title: "Third", Body: `{"type":"doc"}`})
	recv(t, bob)
	require.Eventually(t, func() bool { return writer.count() >= 3 }, time.Second, 10*time.Millisecond)
	assert.Equal(t, "Third", writer.calls[2].title, "an identical title+body commit must stay deduped")

	carol := dial(t, srv, "/ws/collab/doc-1?mode=view")
	init := recv(t, carol)
	require.NotNil(t, init.Snapshot)
	assert.Equal(t, "YWxpY2Utc25hcA==", init.Snapshot.Payload)
	assert.Empty(t, init.Updates)
}

// TestHubInitSnapshotWireShapeMatchesFrontendContract pins the ws-25 conflict-banner bug scenario (commit persists a snapshot, a fresh session replays it) and inspects the raw wire bytes because the browser (protocol.ts) reads init.snapshot.payload as a case-sensitive JS property with no server-side renaming, so a round-trip through ServerMsg (as recv does) would not catch a wrong-case regression since Go's json.Unmarshal matches untagged fields case-insensitively.
func TestHubInitSnapshotWireShapeMatchesFrontendContract(t *testing.T) {
	store := newFakeStore()
	hub := NewHub(testLogger(), store, &fakeAccess{allowed: true}, &fakeWriter{}, permissions.DocsWrite, permissions.DocsRead)
	srv := serveHub(t, hub, "alice")

	alice := dial(t, srv, "/ws/collab/doc-1?mode=edit")
	recv(t, alice) // init (empty state, first-ever open)

	sendJSON(t, alice, ClientMsg{Type: msgHello, ClientID: 101})
	sendJSON(t, alice, ClientMsg{
		Type: msgCommit, Update: "YWxpY2Utc25hcHNob3Q=", BaseSeq: 0, Title: "T", Body: `{"type":"doc"}`,
	})
	require.NoError(t, alice.Close(websocket.StatusNormalClosure, ""))

	// Navigate back: a brand new session for the same doc replays the
	// snapshot just committed.
	require.Eventually(t, func() bool {
		hub.mu.Lock()
		defer hub.mu.Unlock()
		_, ok := hub.sessions["doc-1"]
		return !ok
	}, time.Second, 10*time.Millisecond)
	bob := dial(t, srv, "/ws/collab/doc-1?mode=edit")
	raw := recvRaw(t, bob)

	var wire map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(raw, &wire))
	var snapshot map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(wire["snapshot"], &snapshot))

	var payload string
	require.NoError(t, json.Unmarshal(snapshot["payload"], &payload),
		"init.snapshot.payload must exist in lowercase on the wire (frontend contract, protocol.ts): got raw snapshot %s", snapshot)
	assert.Equal(t, "YWxpY2Utc25hcHNob3Q=", payload)
}

func TestHubPresenceRosterAndLeave(t *testing.T) {
	hub := NewHub(testLogger(), newFakeStore(), &fakeAccess{allowed: true}, &fakeWriter{}, permissions.DocsWrite, permissions.DocsRead)
	srv := serveHub(t, hub, "alice")

	alice := dial(t, srv, "/ws/collab/doc-1?mode=edit")
	recv(t, alice) // init

	// bob joins first so alice's presence RELAY is observable: the relayed frame is the ordering point that proves the hub stored the presence before any late joiner's roster snapshot.
	bob := dial(t, srv, "/ws/collab/doc-1?mode=view")
	recv(t, bob) // init

	sendJSON(t, alice, ClientMsg{Type: msgHello, ClientID: 101})
	sendJSON(t, alice, ClientMsg{Type: msgPresence, ClientID: 101, Payload: "YXdhcmVuZXNz"})

	relayed := recv(t, bob)
	assert.Equal(t, msgPresence, relayed.Type)
	assert.Equal(t, 101, relayed.ClientID)

	carol := dial(t, srv, "/ws/collab/doc-1?mode=view")
	init := recv(t, carol)
	require.Len(t, init.Presence, 1)
	assert.Equal(t, 101, init.Presence[0].ClientID)

	// Closing alice's socket must broadcast leave with her client id.
	require.NoError(t, alice.Close(websocket.StatusNormalClosure, ""))
	leave := recv(t, carol)
	assert.Equal(t, msgLeave, leave.Type)
	assert.Equal(t, 101, leave.ClientID)
}

func TestHubDispatchGuards(t *testing.T) {
	hub := NewHub(testLogger(), newFakeStore(), &fakeAccess{allowed: true}, &fakeWriter{}, permissions.DocsWrite, permissions.DocsRead)
	srv := serveHub(t, hub, "alice")

	alice := dial(t, srv, "/ws/collab/doc-1?mode=edit")
	bob := dial(t, srv, "/ws/collab/doc-1?mode=view")
	recv(t, alice) // init
	recv(t, bob)   // init

	// Guarded frames (presence before hello, unknown types) are dropped: the first frame bob sees after init must be the presence relay of the post-hello message, not any of the guarded ones.
	sendJSON(t, alice, ClientMsg{Type: msgPresence, ClientID: 99, Payload: "YXdhcmVuZXNz"})
	sendJSON(t, alice, ClientMsg{Type: "ping"})
	sendJSON(t, alice, ClientMsg{Type: msgHello, ClientID: 99})
	sendJSON(t, alice, ClientMsg{Type: msgPresence, ClientID: 99, Payload: "YXdhcmVuZXNz"})
	got := recv(t, bob)
	assert.Equal(t, msgPresence, got.Type)
	assert.Equal(t, 99, got.ClientID)
}

func TestHubRoomReclaimedAfterLastLeave(t *testing.T) {
	hub := NewHub(testLogger(), newFakeStore(), &fakeAccess{allowed: true}, &fakeWriter{}, permissions.DocsWrite, permissions.DocsRead)
	srv := serveHub(t, hub, "alice")

	alice := dial(t, srv, "/ws/collab/doc-1?mode=edit")
	recv(t, alice) // init
	require.NoError(t, alice.Close(websocket.StatusNormalClosure, ""))

	require.Eventually(t, func() bool {
		hub.mu.Lock()
		defer hub.mu.Unlock()
		_, ok := hub.sessions["doc-1"]
		return !ok
	}, time.Second, 10*time.Millisecond)
}

// TestHubSeedsAnEmptyRoomOnce guards against a body shown twice: of two editors opening a doc with no stored state
// only the first loads the body into the room, and if it leaves before doing so the other takes over.
func TestHubSeedsAnEmptyRoomOnce(t *testing.T) {
	hub := NewHub(testLogger(), newFakeStore(), &fakeAccess{allowed: true}, &fakeWriter{}, permissions.DocsWrite, permissions.DocsRead)
	srv := serveHub(t, hub, "alice")

	alice := dial(t, srv, "/ws/collab/doc-1?mode=edit")
	assert.Equal(t, msgInit, recv(t, alice).Type)
	assert.Equal(t, msgSeed, recv(t, alice).Type)
	bob := dial(t, srv, "/ws/collab/doc-1?mode=edit")
	assert.Equal(t, msgInit, recv(t, bob).Type)

	// alice's presence relay is bob's next frame, so bob was never told to seed.
	sendJSON(t, alice, ClientMsg{Type: msgHello, ClientID: 1})
	sendJSON(t, alice, ClientMsg{Type: msgPresence, ClientID: 1, Payload: "cA=="})
	assert.Equal(t, msgPresence, recv(t, bob).Type)

	require.NoError(t, alice.Close(websocket.StatusNormalClosure, ""))
	assert.Equal(t, msgLeave, recv(t, bob).Type)
	assert.Equal(t, msgSeed, recv(t, bob).Type, "the seed passes to the editor still waiting")
}

// TestHubRejoinAfterAMissedResetIsToldToReset covers an editor that was offline when a server-side write reset the
// room: merging its old state into the reseeded room would show the doc twice, so it is told to reset instead.
func TestHubRejoinAfterAMissedResetIsToldToReset(t *testing.T) {
	writer := &fakeWriter{}
	hub := NewHub(testLogger(), newFakeStore(), &fakeAccess{allowed: true}, writer, permissions.DocsWrite, permissions.DocsRead)
	srv := serveHub(t, hub, "alice")
	alice := dial(t, srv, "/ws/collab/doc-1?mode=edit")
	before := recv(t, alice)
	require.Equal(t, msgSeed, recv(t, alice).Type)

	require.NoError(t, hub.Reset(t.Context(), "doc-1", func(context.Context) error { return nil }))
	reset := recv(t, alice)
	require.Equal(t, msgReset, reset.Type)

	stale := dial(t, srv, fmt.Sprintf("/ws/collab/doc-1?mode=edit&since=%d", before.Seq))
	assert.Equal(t, msgReset, recv(t, stale).Type)
	current := dial(t, srv, fmt.Sprintf("/ws/collab/doc-1?mode=edit&since=%d", reset.Seq))
	assert.Equal(t, msgInit, recv(t, current).Type)

	// A page that rejoins without naming its seq still cannot commit state from before the reset.
	legacy := dial(t, srv, "/ws/collab/doc-1?mode=edit")
	recv(t, legacy) // init
	sendJSON(t, legacy, ClientMsg{Type: msgCommit, Update: "b2xk", BaseSeq: before.Seq, Body: `{"type":"doc"}`})
	sendJSON(t, legacy, ClientMsg{Type: msgHello, ClientID: 3})
	sendJSON(t, legacy, ClientMsg{Type: msgPresence, ClientID: 3, Payload: "cA=="})
	for frame := recv(t, current); frame.Type != msgPresence; frame = recv(t, current) {
		assert.NotEqual(t, msgCommit, frame.Type)
	}
	assert.Zero(t, writer.count())
}

func TestHubResetFailures(t *testing.T) {
	writeErr := errors.New("disk full")
	tests := []struct {
		name     string
		write    error
		resetErr error
		want     error
	}{
		{"a failed write leaves the room alone", writeErr, nil, writeErr},
		{"a failed store reset is reported", nil, writeErr, writeErr},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newFakeStore()
			store.resetErr = tt.resetErr
			_, err := store.AppendUpdate(t.Context(), "doc-1", "alice", KindUpdate, "dXA=", 0)
			require.NoError(t, err)
			hub := NewHub(testLogger(), store, &fakeAccess{allowed: true}, &fakeWriter{}, permissions.DocsWrite, permissions.DocsRead)

			err = hub.Reset(t.Context(), "doc-1", func(context.Context) error { return tt.write })
			require.ErrorIs(t, err, tt.want)
			replay, err := store.LoadReplay(t.Context(), "doc-1")
			require.NoError(t, err)
			assert.Len(t, replay.Increments, 1, "the stored state survives a reset that did not happen")
		})
	}
}

// gatedWriter refuses edit joins, as the docs writer does for an agent on a doc whose folder requires review.
type gatedWriter struct{ fakeWriter }

func (*gatedWriter) RefuseEdit(context.Context, string) error { return errors.New("review required") }

// TestHubRefusesAnEditJoinItsWriterGates keeps the shared state from ever taking a commit the doc would refuse; viewing stays open.
func TestHubRefusesAnEditJoinItsWriterGates(t *testing.T) {
	hub := NewHub(testLogger(), newFakeStore(), &fakeAccess{allowed: true}, &gatedWriter{}, permissions.DocsWrite, permissions.DocsRead)
	srv := serveHub(t, hub, "alice")

	dialExpectError(t, srv, "/ws/collab/doc-1?mode=edit", http.StatusForbidden)
	recv(t, dial(t, srv, "/ws/collab/doc-1?mode=view"))
}

// TestHubCommitTellsTheCommitterItsSeq: an editor alone hears no peer frames, so only the commit's own reply moves its
// base; without it every later snapshot is based below the stored one and refused, and the log is never trimmed again.
func TestHubCommitTellsTheCommitterItsSeq(t *testing.T) {
	store := NewMemoryStore()
	hub := NewHub(testLogger(), store, &fakeAccess{allowed: true}, &fakeWriter{}, permissions.DocsWrite, permissions.DocsRead)
	srv := serveHub(t, hub, "alice")
	alice := dial(t, srv, "/ws/collab/doc-1?mode=edit")
	recv(t, alice) // init
	require.Equal(t, msgSeed, recv(t, alice).Type)

	sendJSON(t, alice, ClientMsg{Type: msgUpdate, Update: "YQ=="})
	sendJSON(t, alice, ClientMsg{Type: msgCommit, Update: "czE=", BaseSeq: 1, Body: `{"type":"doc"}`})
	first := recv(t, alice)
	require.Equal(t, msgCommit, first.Type)
	require.Positive(t, first.Seq)
	assert.Empty(t, first.Title, "the committer's own title never comes back over a newer edit")

	sendJSON(t, alice, ClientMsg{Type: msgUpdate, Update: "Yg=="})
	sendJSON(t, alice, ClientMsg{Type: msgCommit, Update: "czI=", BaseSeq: first.Seq + 1, Body: `{"type":"doc","n":2}`})
	second := recv(t, alice)
	assert.Greater(t, second.Seq, first.Seq, "the second snapshot is stored, not refused as behind the first")

	replay, err := store.LoadReplay(t.Context(), "doc-1")
	require.NoError(t, err)
	require.NotNil(t, replay.Snapshot)
	assert.Equal(t, "czI=", replay.Snapshot.Payload)
	assert.Empty(t, replay.Increments)
}

// Two renames in the same second cross on the wire: whoever's lands last must not be left with the other's title.
func TestHubCommit_ARenameOverAPeersIsSaidToItsOwnCommitter(t *testing.T) {
	hub := NewHub(testLogger(), NewMemoryStore(), &fakeAccess{allowed: true}, &fakeWriter{}, permissions.DocsWrite, permissions.DocsRead)
	srv := serveHub(t, hub, "alice")
	first := dial(t, srv, "/ws/collab/doc-1?mode=edit")
	recv(t, first) // init
	require.Equal(t, msgSeed, recv(t, first).Type)
	second := dial(t, srv, "/ws/collab/doc-1?mode=edit")
	recv(t, second) // init
	sendJSON(t, first, ClientMsg{Type: msgUpdate, Update: "YQ=="})
	require.Equal(t, msgUpdate, recv(t, second).Type)

	rename := func(conn *websocket.Conn, base int64, title string) {
		sendJSON(t, conn, ClientMsg{Type: msgCommit, Update: "czE=", BaseSeq: base, Title: title, Body: `{"type":"doc"}`})
	}
	rename(first, 1, "Hers")
	assert.Empty(t, recv(t, first).Title)
	assert.Equal(t, "Hers", recv(t, second).Title)

	rename(second, 1, "His")
	assert.Equal(t, "His", recv(t, second).Title, "his own rename came last, after hers had reached him")
	assert.Equal(t, "His", recv(t, first).Title)

	rename(second, 10, "His again")
	assert.Empty(t, recv(t, second).Title, "nobody renamed in between, so nothing comes back over a newer edit")
}

// TestHubAJoinRacingTheLastLeaveSharesTheRoom guards an editor stranded in a room the hub dropped: it would never hear
// its co-editors or a server-side write, so its commits would overwrite edits it never saw.
func TestHubAJoinRacingTheLastLeaveSharesTheRoom(t *testing.T) {
	ctx := t.Context()
	writer := &fakeWriter{}
	hub := NewHub(testLogger(), NewMemoryStore(), &fakeAccess{allowed: true}, writer, permissions.DocsWrite, permissions.DocsRead)
	alice := newTestClient("alice")
	first := hub.session("doc-1")
	first.join(alice)
	require.NoError(t, first.sendInit(ctx, alice))

	bobRoom := hub.session("doc-1") // bob's join has looked the room up
	first.leave(alice)              // when alice's last leave runs
	first.endSittingIfUnattended(ctx)
	hub.removeSession("doc-1")
	bob := newTestClient("bob")
	bobRoom.join(bob)
	require.NoError(t, bobRoom.sendInit(ctx, bob))
	require.Equal(t, msgInit, drain(t, bob).Type)
	require.Equal(t, msgSeed, drain(t, bob).Type)

	carol := newTestClient("carol")
	carolRoom := hub.session("doc-1")
	carolRoom.join(carol)
	require.NoError(t, carolRoom.sendInit(ctx, carol))
	carolRoom.handleUpdate(ctx, carol, ClientMsg{Type: msgUpdate, Update: "Y2Fyb2w="})
	assert.Len(t, bob.send, 1, "bob hears carol's edit")

	require.NoError(t, hub.Reset(ctx, "doc-1", func(context.Context) error { return nil }))
	bobRoom.handleCommit(ctx, bob, ClientMsg{Type: msgCommit, Update: "Ym9i", BaseSeq: 0, Body: `{"bob":"pre-write"}`})
	assert.Zero(t, writer.count(), "bob's commit from before the server-side write is dropped")
}

// TestHubResetFencesARoomOpenedDuringItsWrite guards an opening that reads the text before a server-side write and seeds
// the room with it after: the room would replay the old text and the next commit would write it back over the new one.
func TestHubResetFencesARoomOpenedDuringItsWrite(t *testing.T) {
	ctx := t.Context()
	store := NewMemoryStore()
	hub := NewHub(testLogger(), store, &fakeAccess{allowed: true}, &fakeWriter{}, permissions.DocsWrite, permissions.DocsRead)
	alice := newTestClient("alice")
	var room *session
	opened := make(chan error, 1)
	write := func(context.Context) error {
		visitor := newTestClient("bob") // opens and closes the doc mid-write, which must not drop the fenced room
		hub.session("doc-1").join(visitor)
		hub.session("doc-1").leave(visitor)
		hub.removeSession("doc-1")
		hub.removeSession("doc-1")

		room = hub.session("doc-1")
		alice.openedAt = room.lastReset()
		go func() { opened <- room.sendInit(ctx, alice) }()
		if room.writeMu.TryLock() { // an opening taking it now would send the text from before the write
			room.writeMu.Unlock()
			t.Error("the room opened during the write is not fenced")
		}
		return nil
	}
	require.NoError(t, hub.Reset(ctx, "doc-1", write))
	require.NoError(t, <-opened)
	assert.Equal(t, msgReset, drain(t, alice).Type, "her page fetched the text the write replaced, so it reloads")
	assert.Empty(t, alice.send)
}

// TestHubAnOpeningThatWaitedForAWriteReloads is the same through the socket, as a browser opens a room.
func TestHubAnOpeningThatWaitedForAWriteReloads(t *testing.T) {
	hub := NewHub(testLogger(), NewMemoryStore(), &fakeAccess{allowed: true}, &fakeWriter{start: "old"}, permissions.DocsWrite, permissions.DocsRead)
	srv := serveHub(t, hub, "alice")
	var alice *websocket.Conn
	require.NoError(t, hub.Reset(t.Context(), "doc-1", func(context.Context) error {
		alice = dial(t, srv, "/ws/collab/doc-1?mode=edit")
		require.Eventually(t, func() bool {
			hub.mu.Lock()
			defer hub.mu.Unlock()
			return hub.sessions["doc-1"].holds == 2
		}, 5*time.Second, time.Millisecond)
		return nil
	}))
	assert.Equal(t, msgReset, recv(t, alice).Type)
}

// TestHubAWriteDuringAnOpeningWaitsForIt: a server-side write between an opening's read of the room and its answer left the
// emptied room marked as holding text, so nobody was told to load it and everybody after opened a blank editor, whose
// first save took the place of the text.
func TestHubAWriteDuringAnOpeningWaitsForIt(t *testing.T) {
	ctx := t.Context()
	store := newFakeStore()
	hub := NewHub(testLogger(), store, &fakeAccess{allowed: true}, &fakeWriter{}, permissions.DocsWrite, permissions.DocsRead)
	room := hub.session("doc-1")
	room.writer = &fakeWriter{start: "new"}
	_, err := store.AppendUpdate(ctx, "doc-1", "alice", KindSnapshot, "b2xk", 0)
	require.NoError(t, err)
	wrote := make(chan error, 1)
	store.loaded = func() {
		store.loaded = nil
		go func() { wrote <- hub.Reset(ctx, "doc-1", func(context.Context) error { return nil }) }()
		select {
		case err := <-wrote:
			wrote <- err
		case <-time.After(50 * time.Millisecond): // it waits, as it should
		}
	}
	alice, bob := newTestClient("alice"), newTestClient("bob")
	require.NoError(t, room.sendInit(ctx, alice))
	require.NoError(t, <-wrote)

	assert.Equal(t, msgInit, drain(t, alice).Type)
	assert.Equal(t, msgReset, drain(t, alice).Type)
	bob.openedAt = room.lastReset()
	require.NoError(t, room.sendInit(ctx, bob))
	assert.Equal(t, msgInit, drain(t, bob).Type)
	seed := drain(t, bob)
	assert.Equal(t, []string{msgSeed, "new"}, []string{seed.Type, seed.Body}, "bob is told to load the saved text, not his page's copy, into the emptied room")
}

// TestHubNothingReachesAJoinerBeforeItsReplay: what a peer sends while the replay is read comes after it, or the browser
// would go back to the older place the replay names.
func TestHubNothingReachesAJoinerBeforeItsReplay(t *testing.T) {
	ctx := t.Context()
	store := newFakeStore()
	hub := NewHub(testLogger(), store, &fakeAccess{allowed: true}, &fakeWriter{}, permissions.DocsWrite, permissions.DocsRead)
	room := hub.session("doc-1")
	alice, bob := newTestClient("alice"), newTestClient("bob")
	require.NoError(t, room.sendInit(ctx, alice))
	typed := make(chan struct{})
	store.loaded = func() {
		store.loaded = nil
		room.handlePresence(alice, ClientMsg{Type: msgPresence, ClientID: 7, Payload: "YQ=="})
		go func() {
			defer close(typed)
			room.handleUpdate(ctx, alice, ClientMsg{Type: msgUpdate, Update: "YWJj"})
		}()
		select {
		case <-typed:
		case <-time.After(50 * time.Millisecond): // it waits, as it should
		}
	}
	require.NoError(t, room.sendInit(ctx, bob))
	<-typed

	init := drain(t, bob)
	assert.Equal(t, msgInit, init.Type)
	assert.Len(t, init.Presence, 1)
	update := drain(t, bob)
	assert.Equal(t, []any{msgUpdate, int64(1)}, []any{update.Type, update.Seq})
}
