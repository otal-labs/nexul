package collab

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// fakeStore is an in-memory Store: per-doc update log with a shared seq counter in which a snapshot replaces the rows before it, mirroring the storage repo's contract so session tests stay hermetic.
type fakeStore struct {
	mu         sync.Mutex
	seq        int64
	byDoc      map[string][]StoredUpdate
	failAppend bool
	loadErr    error
	resetErr   error
}

func newFakeStore() *fakeStore {
	return &fakeStore{byDoc: make(map[string][]StoredUpdate)}
}

func (f *fakeStore) AppendUpdate(_ context.Context, docID, actorID string, kind UpdateKind, payload string, _ int64) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failAppend {
		return 0, errors.New("disk full")
	}
	f.seq++
	row := StoredUpdate{Seq: f.seq, Kind: kind, ActorID: actorID, Payload: payload, CreatedAt: time.Now().UTC()}
	if kind == KindSnapshot {
		f.byDoc[docID] = nil
	}
	f.byDoc[docID] = append(f.byDoc[docID], row)
	return f.seq, nil
}

func (f *fakeStore) LoadReplay(_ context.Context, docID string) (Replay, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.loadErr != nil {
		return Replay{}, f.loadErr
	}
	rows := f.byDoc[docID]
	var replay Replay
	replay.Seq = f.seq
	for i := range rows {
		r := rows[i]
		if r.Kind == KindSnapshot {
			r := r
			replay.Snapshot = &r
			replay.Increments = nil
			continue
		}
		replay.Increments = append(replay.Increments, r)
	}
	return replay, nil
}

func (f *fakeStore) Reset(_ context.Context, docID string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.resetErr != nil {
		return 0, f.resetErr
	}
	delete(f.byDoc, docID)
	f.seq++
	return f.seq, nil
}

// fakeWriter records canonical-body commits.
type fakeWriter struct {
	mu          sync.Mutex
	calls       []commitCall
	fail        bool
	locked      bool
	sittings    [][]string
	failSitting bool
	order       []string
	sat         chan []string // when set, each sitting is also sent here, for tests that cross a real connection
}

type commitCall struct {
	docID, title, body string
}

func (f *fakeWriter) CommitCollab(_ context.Context, docID, title, body string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return errors.New("commit rejected")
	}
	f.calls = append(f.calls, commitCall{docID: docID, title: title, body: body})
	return nil
}

// CommitSitting records each sitting's editors in the same log as a test's server-side writes, so order is visible.
func (f *fakeWriter) CommitSitting(_ context.Context, _ string, editorIDs []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failSitting {
		return errors.New("sitting rejected")
	}
	f.sittings = append(f.sittings, editorIDs)
	f.order = append(f.order, "sitting")
	if f.sat != nil {
		f.sat <- editorIDs
	}
	return nil
}

func (f *fakeWriter) sittingsSoFar() [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.sittings)
}

func (f *fakeWriter) Locked(context.Context, string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.locked, nil
}

func (f *fakeWriter) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

type fakeAccess struct {
	allowed bool
	err     error
}

func (f *fakeAccess) Can(context.Context, string, string, permissions.Action) (bool, error) {
	return f.allowed, f.err
}

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func newTestClient(id string) *client {
	return &client{id: id, mode: ModeEdit, send: make(chan []byte, sendBuffer), done: make(chan struct{}), hangUp: func() {}}
}

func newTestSession(store Store) *session {
	return &session{
		log:      testLogger(),
		docID:    "doc-1",
		store:    store,
		writer:   &fakeWriter{},
		clients:  make(map[*client]struct{}),
		presence: make(map[int]string),
	}
}

// drain reads one frame from a client's queue with a bound, so tests never hang.
func drain(t *testing.T, c *client) ServerMsg {
	t.Helper()
	select {
	case raw := <-c.send:
		var m ServerMsg
		require.NoError(t, json.Unmarshal(raw, &m))
		return m
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for frame")
		return ServerMsg{}
	}
}

func TestSessionUpdateRelaysToOthersOnly(t *testing.T) {
	s := newTestSession(newFakeStore())
	a := newTestClient("alice")
	b := newTestClient("bob")
	s.join(a)
	s.join(b)

	s.handleUpdate(context.Background(), a, ClientMsg{Type: msgUpdate, Update: "dXNlcg=="})

	got := drain(t, b)
	assert.Equal(t, msgUpdate, got.Type)
	assert.Equal(t, "alice", got.From)
	assert.Equal(t, "dXNlcg==", got.Payload)
	assert.Equal(t, int64(1), got.Seq)

	select {
	case raw := <-a.send:
		t.Fatalf("sender received its own relay: %s", raw)
	default:
	}
}

func TestSessionRefusesWritesFromAViewerOrToALockedDoc(t *testing.T) {
	tests := []struct {
		name   string
		mode   Mode
		locked bool
	}{
		{"an editor on a locked doc", ModeEdit, true},
		{"a viewer on an unlocked doc", ModeView, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newFakeStore()
			writer := &fakeWriter{locked: tt.locked}
			s := newTestSession(store)
			s.writer = writer
			a := newTestClient("alice")
			a.mode = tt.mode
			b := newTestClient("bob")
			s.join(a)
			s.join(b)

			s.handleUpdate(context.Background(), a, ClientMsg{Type: msgUpdate, Update: "dXNlcg=="})
			s.handleCommit(context.Background(), a, ClientMsg{Type: msgCommit, Update: "c25hcA==", Title: "T", Body: `{"type":"doc"}`})

			replay, err := store.LoadReplay(context.Background(), "doc-1")
			require.NoError(t, err)
			assert.Nil(t, replay.Snapshot, "no snapshot is stored")
			assert.Empty(t, replay.Increments, "no update is stored")
			assert.Zero(t, writer.count(), "the canonical body is not written")
			select {
			case raw := <-b.send:
				t.Fatalf("a refused write reached a peer: %s", raw)
			default:
			}
		})
	}
}

func TestSessionUpdatePersistenceFailureStillRelays(t *testing.T) {
	store := newFakeStore()
	store.failAppend = true
	s := newTestSession(store)
	a := newTestClient("alice")
	b := newTestClient("bob")
	s.join(a)
	s.join(b)

	s.handleUpdate(context.Background(), a, ClientMsg{Type: msgUpdate, Update: "dXNlcg=="})

	got := drain(t, b)
	assert.Equal(t, msgUpdate, got.Type)
	assert.Equal(t, int64(0), got.Seq)
}

func TestSessionCommitWritesBodyAndReplacesTheLog(t *testing.T) {
	store := newFakeStore()
	writer := &fakeWriter{}
	s := newTestSession(store)
	s.writer = writer
	alice := newTestClient("alice")
	bob := newTestClient("bob")
	s.join(alice)
	s.join(bob)

	// bob's update lands at seq 1 and is relayed to alice, who applies it (baseSeq 1) then commits a full state that includes it.
	s.handleUpdate(context.Background(), bob, ClientMsg{Type: msgUpdate, Update: "Ym9iLXVwZGF0ZQ=="})
	relay := drain(t, alice)
	assert.Equal(t, msgUpdate, relay.Type)
	s.handleCommit(context.Background(), alice, ClientMsg{
		Type: msgCommit, Update: "YWxpY2Utc25hcHNob3Q=", BaseSeq: 1, Title: "T", Body: `{"type":"doc"}`,
	})

	require.Equal(t, 1, writer.count())
	call := writer.calls[0]
	assert.Equal(t, "doc-1", call.docID)
	assert.Equal(t, "T", call.title)
	assert.Equal(t, `{"type":"doc"}`, call.body)

	replay, err := store.LoadReplay(context.Background(), "doc-1")
	require.NoError(t, err)
	require.NotNil(t, replay.Snapshot)
	assert.Equal(t, KindSnapshot, replay.Snapshot.Kind)
	assert.Empty(t, replay.Increments, "the snapshot replaces the increments before it")

	got := drain(t, bob)
	assert.Equal(t, msgCommit, got.Type)
	assert.Equal(t, "alice", got.From)
	assert.Equal(t, int64(2), got.Seq)
}

// A commit built before bob's update landed may not hold it, so a joiner still replays bob's update (NEXUL-469).
func TestSessionCommit_AJoinerReplaysAnUpdateThatLandedAfterTheCommitsBase(t *testing.T) {
	store := NewMemoryStore()
	s := newTestSession(store)
	alice, bob := newTestClient("alice"), newTestClient("bob")
	s.join(alice)
	s.join(bob)
	ctx := context.Background()

	s.handleUpdate(ctx, alice, ClientMsg{Type: msgUpdate, Update: "YWxpY2U="})
	s.handleUpdate(ctx, bob, ClientMsg{Type: msgUpdate, Update: "Ym9i"})
	s.handleCommit(ctx, alice, ClientMsg{Type: msgCommit, Update: "YWxpY2Utc25hcA==", BaseSeq: 1, Body: `{"type":"doc"}`})

	replay, err := store.LoadReplay(ctx, "doc-1")
	require.NoError(t, err)
	require.NotNil(t, replay.Snapshot)
	assert.Equal(t, "YWxpY2Utc25hcA==", replay.Snapshot.Payload)
	require.Len(t, replay.Increments, 1, "alice's own update is in her snapshot; bob's, above her base, may not be")
	assert.Equal(t, "Ym9i", replay.Increments[0].Payload)
}

// A lone editor never hears its own commit, so its next commit is based below the stored snapshot: the store keeps that
// snapshot, which may hold what the newer one lacks (NEXUL-512), and the body is still written.
func TestSessionCommit_ACommitBasedBelowTheStoredSnapshotStillWritesTheBody(t *testing.T) {
	store := NewMemoryStore()
	writer := &fakeWriter{}
	s := newTestSession(store)
	s.writer = writer
	alice, bob := newTestClient("alice"), newTestClient("bob")
	s.join(alice)
	s.join(bob)
	ctx := t.Context()

	s.handleCommit(ctx, alice, ClientMsg{Type: msgCommit, Update: "Zmlyc3Q=", BaseSeq: 0, Body: `{"v":1}`})
	drain(t, bob)
	s.handleCommit(ctx, alice, ClientMsg{Type: msgCommit, Update: "c2Vjb25k", BaseSeq: 0, Body: `{"v":2}`})

	require.Equal(t, 2, writer.count())
	assert.Equal(t, `{"v":2}`, writer.calls[1].body)
	assert.Equal(t, msgCommit, drain(t, bob).Type)
	replay, err := store.LoadReplay(ctx, "doc-1")
	require.NoError(t, err)
	require.NotNil(t, replay.Snapshot)
	assert.Equal(t, "Zmlyc3Q=", replay.Snapshot.Payload)
}

func TestSessionCommitDedupesIdenticalBody(t *testing.T) {
	writer := &fakeWriter{}
	s := newTestSession(newFakeStore())
	s.writer = writer
	c := newTestClient("alice")
	s.join(c)

	for range 3 {
		s.handleCommit(context.Background(), c, ClientMsg{
			Type: msgCommit, Update: "YWxpY2Utc25hcHNob3Q=", BaseSeq: 0, Title: "T", Body: `{"type":"doc"}`,
		})
	}
	require.Equal(t, 1, writer.count(), "identical commits must write the canonical body once")
}

func TestSessionCommitWriterFailureKeepsSessionAlive(t *testing.T) {
	writer := &fakeWriter{fail: true}
	s := newTestSession(newFakeStore())
	s.writer = writer
	c := newTestClient("alice")
	b := newTestClient("bob")
	s.join(c)
	s.join(b)

	s.handleCommit(context.Background(), c, ClientMsg{
		Type: msgCommit, Update: "YWxpY2Utc25hcHNob3Q=", BaseSeq: 0, Title: "T", Body: `{"type":"doc"}`,
	})
	got := drain(t, b)
	assert.Equal(t, msgCommit, got.Type)
}

func TestSessionPresenceRelaysAndJoinerGetsRoster(t *testing.T) {
	s := newTestSession(newFakeStore())
	alice := newTestClient("alice")
	bob := newTestClient("bob")
	s.join(alice)
	s.join(bob)
	alice.clientID = 11

	s.handlePresence(alice, ClientMsg{Type: msgPresence, ClientID: 11, Payload: "YXdhcmVuZXNz"})

	got := drain(t, bob)
	assert.Equal(t, msgPresence, got.Type)
	assert.Equal(t, 11, got.ClientID)
	assert.Equal(t, "alice", got.From)
	assert.Equal(t, "YXdhcmVuZXNz", got.Payload)

	carol := newTestClient("carol")
	s.join(carol)
	require.NoError(t, s.sendInit(context.Background(), carol))
	init := drain(t, carol)
	require.Len(t, init.Presence, 1)
	assert.Equal(t, 11, init.Presence[0].ClientID)
}

func TestSessionLeaveBroadcastsAndClearsPresence(t *testing.T) {
	s := newTestSession(newFakeStore())
	alice := newTestClient("alice")
	bob := newTestClient("bob")
	s.join(alice)
	s.join(bob)
	alice.clientID = 11
	s.handlePresence(alice, ClientMsg{Type: msgPresence, ClientID: 11, Payload: "YXdhcmVuZXNz"})
	drain(t, bob)

	s.leave(alice)
	got := drain(t, bob)
	assert.Equal(t, msgLeave, got.Type)
	assert.Equal(t, 11, got.ClientID)
}

// TestSessionReset_AnUpdateFromAPeerInTheRoomIsDropped guards a server-side write overwritten by an editor who keeps
// typing on the state before it: an increment carries no base seq, so only the stale mark stops it.
func TestSessionReset_AnUpdateFromAPeerInTheRoomIsDropped(t *testing.T) {
	store := NewMemoryStore()
	s := newTestSession(store)
	bob, carol := newTestClient("bob"), newTestClient("carol")
	s.join(bob)
	s.join(carol)

	s.reset(42)
	require.Equal(t, msgReset, drain(t, bob).Type)
	require.Equal(t, msgReset, drain(t, carol).Type)
	s.handleUpdate(t.Context(), bob, ClientMsg{Type: msgUpdate, Update: "b2xk"})

	replay, err := store.LoadReplay(t.Context(), "doc-1")
	require.NoError(t, err)
	assert.Empty(t, replay.Increments, "nothing stored from the pre-reset peer")
	assert.Empty(t, carol.send, "nothing relayed to the room")
}

func TestSessionInitReplayShape(t *testing.T) {
	store := newFakeStore()
	ctx := context.Background()
	_, _ = store.AppendUpdate(ctx, "doc-1", "bob", KindUpdate, "dXA9MQ==", 0)
	_, _ = store.AppendUpdate(ctx, "doc-1", "alice", KindSnapshot, "c25hcA==", 0)
	_, _ = store.AppendUpdate(ctx, "doc-1", "carol", KindUpdate, "dXA9Mg==", 0)

	s := newTestSession(store)
	c := newTestClient("dave")
	s.join(c)
	require.NoError(t, s.sendInit(ctx, c))
	init := drain(t, c)

	require.NotNil(t, init.Snapshot)
	assert.Equal(t, int64(2), init.Snapshot.Seq)
	assert.Equal(t, KindSnapshot, init.Snapshot.Kind)
	require.Len(t, init.Updates, 1)
	assert.Equal(t, "dXA9Mg==", init.Updates[0].Payload)
	assert.Equal(t, int64(3), init.Seq)
}

func TestSendToDeadPeerErrors(t *testing.T) {
	s := newTestSession(newFakeStore())
	c := newTestClient("alice")
	s.join(c)
	close(c.done)

	err := s.sendInit(context.Background(), c)
	require.ErrorIs(t, err, errPeerGone)
}

func TestSessionInitStoreErrorPropagates(t *testing.T) {
	store := newFakeStore()
	store.loadErr = errors.New("db down")
	s := newTestSession(store)
	c := newTestClient("alice")
	s.join(c)

	err := s.sendInit(context.Background(), c)
	require.ErrorIs(t, err, store.loadErr)
}

func TestSessionCommitPersistFailureSkipsWriteAndRelay(t *testing.T) {
	store := newFakeStore()
	store.failAppend = true
	writer := &fakeWriter{}
	s := newTestSession(store)
	s.writer = writer
	c := newTestClient("alice")
	b := newTestClient("bob")
	s.join(c)
	s.join(b)

	s.handleCommit(context.Background(), c, ClientMsg{
		Type: msgCommit, Update: "YWxpY2Utc25hcHNob3Q=", BaseSeq: 0, Title: "T", Body: `{"type":"doc"}`,
	})
	assert.Zero(t, writer.count(), "a failed snapshot must not reach the canonical doc")
	select {
	case raw := <-b.send:
		t.Fatalf("no commit relay after a failed snapshot: %s", raw)
	default:
	}
}

// TestSessionBroadcastDropsStuckPeerLikeALeave guards against a dropped peer that stops receiving edits but can still
// commit its stale body: the drop runs the whole leave path, so its presence goes, the seed moves on, and its writes are refused.
func TestSessionBroadcastDropsStuckPeerLikeALeave(t *testing.T) {
	writer := &fakeWriter{}
	s := newTestSession(newFakeStore())
	s.writer = writer
	bob := newTestClient("bob")
	s.join(bob)
	require.NoError(t, s.sendInit(t.Context(), bob))
	assert.Equal(t, msgInit, drain(t, bob).Type)
	assert.Equal(t, msgSeed, drain(t, bob).Type)
	bob.clientID = 7
	s.handlePresence(bob, ClientMsg{Type: msgPresence, ClientID: 7, Payload: "Ym9i"})
	hungUp := false
	bob.hangUp = func() { hungUp = true }
	alice, carol := newTestClient("alice"), newTestClient("carol")
	alice.mode = ModeView
	s.join(alice)
	s.join(carol)

	for range sendBuffer {
		bob.send <- []byte(`{}`)
	}
	s.handlePresence(alice, ClientMsg{Type: msgPresence, ClientID: 11, Payload: "YWxpY2U="})

	assert.Equal(t, msgPresence, drain(t, carol).Type)
	leave := drain(t, carol)
	assert.Equal(t, msgLeave, leave.Type)
	assert.Equal(t, 7, leave.ClientID)
	assert.Equal(t, msgSeed, drain(t, carol).Type, "the dropped seeder hands the seed on")
	assert.True(t, hungUp, "the dropped peer's socket is closed so it reconnects")
	s.leave(bob)
	assert.Zero(t, len(carol.send), "the read loop's own leave after the hang-up is a no-op")

	s.handleCommit(t.Context(), bob, ClientMsg{Type: msgCommit, Update: "c3RhbGU=", Title: "T", Body: `{"stale":true}`})
	assert.Equal(t, 0, writer.count(), "a dropped peer's commit must not reach the canonical body")

	dave := newTestClient("dave")
	s.join(dave)
	require.NoError(t, s.sendInit(t.Context(), dave))
	init := drain(t, dave)
	require.Len(t, init.Presence, 1, "the dropped peer's presence is cleared")
	assert.Equal(t, 11, init.Presence[0].ClientID)
}
