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
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// fakeStore is the in-memory store with failures a test can switch on.
type fakeStore struct {
	*MemoryStore
	failAppend bool
	loadErr    error
	resetErr   error
	loaded     func() // runs once a replay is read, before it is returned
	appending  func() // runs as an update is stored
}

func newFakeStore() *fakeStore {
	return &fakeStore{MemoryStore: NewMemoryStore()}
}

func (f *fakeStore) AppendUpdate(ctx context.Context, docID, actorID string, kind UpdateKind, payload string, baseSeq int64) (int64, error) {
	if f.appending != nil {
		f.appending()
	}
	if f.failAppend {
		return 0, errors.New("disk full")
	}
	return f.MemoryStore.AppendUpdate(ctx, docID, actorID, kind, payload, baseSeq)
}

func (f *fakeStore) LoadReplay(ctx context.Context, docID string) (Replay, error) {
	if f.loadErr != nil {
		return Replay{}, f.loadErr
	}
	replay, err := f.MemoryStore.LoadReplay(ctx, docID)
	if f.loaded != nil {
		f.loaded()
	}
	return replay, err
}

func (f *fakeStore) Reset(ctx context.Context, docID string) (int64, error) {
	if f.resetErr != nil {
		return 0, f.resetErr
	}
	return f.MemoryStore.Reset(ctx, docID)
}

// fakeWriter records canonical-body commits.
type fakeWriter struct {
	mu          sync.Mutex
	start       string
	calls       []commitCall
	fail        bool
	tooLong     bool // the body alone is refused
	locked      bool
	asked       func() // runs once as the lock is asked for
	sittings    [][]string
	failSitting bool
	order       []string
	sat         chan []string // when set, each sitting is also sent here, for tests that cross a real connection
}

type commitCall struct {
	docID, title, body, by string
}

func (f *fakeWriter) CommitCollab(_ context.Context, docID, title, body string) (bool, error) {
	if f.tooLong {
		return title != "", errors.New("at most 2 MB")
	}
	err := f.commit(commitCall{docID: docID, title: title, body: body})
	return err == nil && title != "", err
}

func (f *fakeWriter) CommitLeftover(_ context.Context, docID, body, typedBy string) error {
	return f.commit(commitCall{docID: docID, body: body, by: typedBy})
}

// SavedText is the body last written, or the one a test starts from.
func (f *fakeWriter) SavedText(context.Context, string) (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	body := f.start
	if len(f.calls) > 0 {
		body = f.calls[len(f.calls)-1].body
	}
	return body, body == "", nil
}

func (f *fakeWriter) commit(c commitCall) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return errors.New("commit rejected")
	}
	f.calls = append(f.calls, c)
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
	if asked := f.asked; asked != nil {
		f.asked = nil
		asked()
	}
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
		blank:    true, // a room of a blank text lacks none, so its peers may type at once
	}
}

// join puts c in the room without the replay a real one gets first.
func (s *session) join(c *client) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clients[c] = struct{}{}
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
	s := newTestSession(store)
	a := newTestClient("alice")
	b := newTestClient("bob")
	s.join(a)
	s.handleUpdate(context.Background(), a, ClientMsg{Type: msgUpdate, Update: "c2VlZA=="})
	s.join(b)
	store.failAppend = true

	s.handleUpdate(context.Background(), a, ClientMsg{Type: msgUpdate, Update: "dXNlcg=="})

	got := drain(t, b)
	assert.Equal(t, msgUpdate, got.Type)
	assert.Equal(t, int64(0), got.Seq)
}

// A room is seeded once: again if its seed was not stored, or everybody after would open it blank, and never twice, which
// would show the text twice.
func TestSessionSeed_IsHandedOnOnlyWhenItWasNotStored(t *testing.T) {
	for name, tt := range map[string]struct {
		fails          bool
		leaves         func(store *fakeStore, w *fakeWriter, leave func())
		handedOn, hung bool
	}{
		"the store fails": {fails: true, handedOn: true, hung: true},
		"the seeder drops as it is stored": {
			leaves: func(store *fakeStore, _ *fakeWriter, leave func()) { store.appending = leave }},
		"the seeder drops as the store refuses": {fails: true, handedOn: true, hung: true,
			leaves: func(store *fakeStore, _ *fakeWriter, leave func()) { store.appending = leave }},
		"the seeder drops before it is stored": {handedOn: true,
			leaves: func(_ *fakeStore, w *fakeWriter, leave func()) { w.asked = leave }},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			store, writer := newFakeStore(), &fakeWriter{start: "saved"}
			store.failAppend = tt.fails
			s := newTestSession(store)
			s.writer = writer
			alice, bob := newTestClient("alice"), newTestClient("bob")
			hungUp := false
			alice.hangUp = func() { hungUp = true }
			require.NoError(t, s.sendInit(ctx, alice))
			require.NoError(t, s.sendInit(ctx, bob))
			require.Equal(t, msgInit, drain(t, bob).Type)
			if tt.leaves != nil {
				tt.leaves(store, writer, func() { s.leave(alice) })
			}

			s.handleUpdate(ctx, alice, ClientMsg{Type: msgUpdate, Update: "c2VlZA=="})

			var got []string
			for len(bob.send) > 0 {
				m := drain(t, bob)
				got = append(got, m.Type+m.Body)
			}
			assert.Equal(t, tt.hung, hungUp, "whoever's seed is lost joins again")
			if tt.handedOn {
				assert.Equal(t, []string{msgLeave, msgSeed + "saved"}, got)
				return
			}
			assert.Equal(t, []string{msgLeave, msgUpdate}, got)
		})
	}
}

// Somebody renames the doc before the text is in, and the store fails: the room holds nothing yet, so it is still seeded.
func TestSessionSeed_ACommitThatWasNotStoredDoesNotStandInForIt(t *testing.T) {
	ctx := t.Context()
	store := newFakeStore()
	s := newTestSession(store)
	s.writer = &fakeWriter{start: "saved"}
	alice, bob := newTestClient("alice"), newTestClient("bob")
	require.NoError(t, s.sendInit(ctx, alice))
	require.NoError(t, s.sendInit(ctx, bob))
	store.failAppend = true
	s.handleCommit(ctx, bob, ClientMsg{Type: msgCommit, Update: "AAA=", Title: "Renamed", Body: "saved"})
	s.leave(alice)

	var last ServerMsg
	for len(bob.send) > 0 {
		last = drain(t, bob)
	}
	assert.Equal(t, []string{msgSeed, "saved"}, []string{last.Type, last.Body})
}

func types(t *testing.T, c *client) []string {
	t.Helper()
	var got []string
	for len(c.send) > 0 {
		got = append(got, drain(t, c).Type)
	}
	return got
}

// What is typed into the editor before the text is there was taken for all of it: nobody loaded the text any more, and the
// first save took its place.
func TestSessionSeed_NothingGoesInBeforeTheText(t *testing.T) {
	ctx := t.Context()
	store, writer := newFakeStore(), &fakeWriter{start: "saved"}
	s := newTestSession(store)
	s.writer = writer
	alice, bob, carol := newTestClient("alice"), newTestClient("bob"), newTestClient("carol")
	require.NoError(t, s.sendInit(ctx, alice))
	assert.False(t, drain(t, alice).Awaits)
	require.NoError(t, s.sendInit(ctx, bob))
	assert.True(t, drain(t, bob).Awaits, "his browser shows the saved text until it is in")

	s.handleCommit(ctx, bob, ClientMsg{Type: msgCommit, Update: "AAA=", Title: "Renamed", Body: "his page's older copy"})
	assert.Equal(t, []commitCall{{docID: "doc-1", title: "Renamed", body: "saved"}}, writer.calls, "a rename is saved, with the saved text")
	refused := drain(t, bob)
	assert.True(t, refused.Refused && refused.Behind, "he commits again once the text is in")
	s.handleUpdate(ctx, bob, ClientMsg{Type: msgUpdate, Update: "eA=="})
	assert.Equal(t, []string{msgReset}, types(t, bob), "only a tab from before the wait lets him type; it starts afresh and offers his words as a copy")
	s.handleUpdate(ctx, bob, ClientMsg{Type: msgUpdate, Update: "eQ=="})
	replay, err := store.LoadReplay(ctx, "doc-1")
	require.NoError(t, err)
	assert.Equal(t, Replay{}, replay)

	require.NoError(t, s.sendInit(ctx, carol))
	s.leave(alice)
	assert.Equal(t, []string{msgInit, msgLeave, msgSeed}, types(t, carol))
	s.handleUpdate(ctx, carol, ClientMsg{Type: msgUpdate, Update: "c2VlZA=="})
	dave := newTestClient("dave")
	require.NoError(t, s.sendInit(ctx, dave))
	init := drain(t, dave)
	assert.Len(t, init.Updates, 1)
	assert.False(t, init.Awaits)
}

// The late seeder's page holds its own copy of the text by now, so refusing that copy is not enough: it would merge the
// other one into it and send both.
func TestSessionSeed_ALateSeederIsHungUpOnOnceSomebodyElseCanSeed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		store := newFakeStore()
		s := newTestSession(store)
		s.writer = &fakeWriter{start: "saved"}
		alice, vera, bob := newTestClient("alice"), newTestClient("vera"), newTestClient("bob")
		vera.mode = ModeView
		hungUp := false
		alice.hangUp = func() { hungUp = true }
		require.NoError(t, s.sendInit(ctx, alice))
		require.NoError(t, s.sendInit(ctx, vera))
		time.Sleep(seedWithin + time.Second)
		synctest.Wait()
		assert.Equal(t, []string{msgInit, msgSeed}, types(t, alice), "the only editor, it stays hers")
		assert.False(t, hungUp)
		require.NoError(t, s.sendInit(ctx, bob))
		time.Sleep(seedWithin + time.Second)
		synctest.Wait()
		assert.True(t, hungUp)
		assert.Equal(t, []string{msgInit, msgLeave, msgSeed}, types(t, bob))

		s.handleUpdate(ctx, bob, ClientMsg{Type: msgUpdate, Update: "c2VlZA=="})
		s.handleUpdate(ctx, alice, ClientMsg{Type: msgUpdate, Update: "bGF0ZQ=="})
		replay, err := store.LoadReplay(ctx, "doc-1")
		require.NoError(t, err)
		require.Len(t, replay.Increments, 1, "the text goes in once")
		assert.Equal(t, "bob", replay.Increments[0].ActorID)
		s.leave(vera)
		s.leave(bob)
	})
}

// Two people who both need longer than the wait to load the text took it from each other for ever.
func TestSessionSeed_TwoSlowSeedersGetTheTextIn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		store := newFakeStore()
		s := newTestSession(store)
		s.writer = &fakeWriter{start: "saved"}
		done := make(chan struct{})
		var people sync.WaitGroup
		for _, name := range []string{"alice", "bob"} {
			people.Go(func() {
				for {
					c := newTestClient(name)
					gone := make(chan struct{})
					c.hangUp = func() { close(gone) }
					if !assert.NoError(t, s.sendInit(ctx, c)) {
						return
					}
					for here := true; here; {
						select {
						case <-done:
							s.leave(c)
							return
						case <-gone:
							here = false
						case data := <-c.send:
							var m ServerMsg
							assert.NoError(t, json.Unmarshal(data, &m))
							if m.Type == msgSeed {
								people.Go(func() {
									time.Sleep(3 * seedWithin)
									s.handleUpdate(ctx, c, ClientMsg{Type: msgUpdate, Update: "c2VlZA=="})
								})
							}
						}
					}
					time.Sleep(time.Second)
				}
			})
		}
		time.Sleep(10 * time.Minute)
		replay, err := store.LoadReplay(ctx, "doc-1")
		require.NoError(t, err)
		assert.Len(t, replay.Increments, 1)
		close(done)
		people.Wait()
	})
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

// Two people commit at once: the second was sent before the first was heard of, so its text would take the first's letters out
// of the saved one. Its author's own next commit, sent just as early, holds them.
func TestSessionCommit_BasedBelowAnothersSnapshot_SavesTheTitleAloneAndSaysToCommitAgain(t *testing.T) {
	store := NewMemoryStore()
	writer := &fakeWriter{}
	s := newTestSession(store)
	s.writer = writer
	alice, bob := newTestClient("alice"), newTestClient("bob")
	s.join(alice)
	s.join(bob)
	ctx := t.Context()

	s.handleUpdate(ctx, bob, ClientMsg{Type: msgUpdate, Update: "Ym9i"})
	drain(t, alice)
	s.handleCommit(ctx, alice, ClientMsg{Type: msgCommit, Update: "Zmlyc3Q=", Body: `{"v":1}`})
	s.handleCommit(ctx, bob, ClientMsg{Type: msgCommit, Update: "YmVoaW5k", Title: "Bob's", Body: `{"lacks":1}`})
	s.handleCommit(ctx, alice, ClientMsg{Type: msgCommit, Update: "c2Vjb25k", Body: `{"v":2}`})

	assert.Equal(t, []commitCall{{docID: "doc-1", body: `{"v":1}`}, {docID: "doc-1", title: "Bob's", body: `{"v":1}`}, {docID: "doc-1", body: `{"v":2}`}}, writer.calls)
	require.Equal(t, int64(2), drain(t, bob).Seq, "he hears of alice's commit first")
	refused := drain(t, bob)
	assert.True(t, refused.Refused && refused.Behind)
	assert.Equal(t, int64(1), refused.BaseSeq, "a commit that goes as far as his last update holds all of his")
	assert.Equal(t, "Bob's", refused.Title)
	replay, err := store.LoadReplay(ctx, "doc-1")
	require.NoError(t, err)
	assert.Equal(t, "Zmlyc3Q=", replay.Snapshot.Payload, "alice's second may lack an update she had not heard of")

	s.handleCommit(ctx, bob, ClientMsg{Type: msgCommit, Update: "YWdhaW4=", BaseSeq: 2, Body: `{"v":3}`})
	assert.Equal(t, `{"v":3}`, writer.calls[3].body, "sent again after both frames, it is not behind")
}

// Without this a line of slow people all commit once more, one round trip each, after the last key.
func TestSessionCommit_BasedBelowASnapshotThatHoldsAllItsAuthorTyped_IsAnsweredAsSaved(t *testing.T) {
	writer := &fakeWriter{}
	s := newTestSession(NewMemoryStore())
	s.writer = writer
	alice, bob := newTestClient("alice"), newTestClient("bob")
	s.join(alice)
	s.join(bob)
	s.handleUpdate(t.Context(), bob, ClientMsg{Type: msgUpdate, Update: "Ym9i"})
	s.handleCommit(t.Context(), alice, ClientMsg{Type: msgCommit, Update: "Zmlyc3Q=", BaseSeq: 1, Body: `{"v":1}`})
	s.handleCommit(t.Context(), bob, ClientMsg{Type: msgCommit, Update: "YmVoaW5k", Body: `{"lacks":1}`})

	assert.Equal(t, 1, writer.count())
	drain(t, bob)
	answer := drain(t, bob)
	assert.False(t, answer.Refused)
	assert.Equal(t, int64(2), answer.Seq)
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

// Who typed learns that it was not saved, so a write from elsewhere never drops it unsaid, and nobody hears of a title that
// is not stored.
func TestSessionCommit_ABodyTheDocRefuses_IsAnsweredAsRefusedWithTheTitleOnlyWhenItWasSaved(t *testing.T) {
	for name, tc := range map[string]struct {
		w     *fakeWriter
		title string
	}{
		"a body past the length limit": {&fakeWriter{tooLong: true}, "Renamed"},
		"a save that failed whole":     {&fakeWriter{fail: true}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			s := newTestSession(newFakeStore())
			s.writer = tc.w
			alice, bob := newTestClient("alice"), newTestClient("bob")
			s.join(alice)
			s.join(bob)
			s.setClientID(alice, 7)
			s.handleUpdate(t.Context(), alice, ClientMsg{Type: msgUpdate, Update: "dXA="})
			drain(t, bob)
			s.handleCommit(t.Context(), alice, ClientMsg{Type: msgCommit, Update: "cm93", Title: "Renamed", Body: `{"type":"doc"}`})
			for _, c := range []*client{alice, bob} {
				assert.Equal(t, ServerMsg{Type: msgCommit, From: "alice", ClientID: 7, BaseSeq: 1, Title: tc.title, Refused: true}, drain(t, c), c.id)
			}
		})
	}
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

	writer.fail = false
	s.handleCommit(context.Background(), c, ClientMsg{
		Type: msgCommit, Update: "YWxpY2Utc25hcHNob3Q=", BaseSeq: 0, Title: "T", Body: `{"type":"doc"}`,
	})
	assert.Equal(t, 1, writer.count(), "sent again, a body that was not saved is saved")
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
	_, err := store.AppendUpdate(ctx, "doc-1", "bob", KindUpdate, "dXA9MQ==", 0)
	require.NoError(t, err)
	_, err = store.AppendUpdate(ctx, "doc-1", "alice", KindSnapshot, "c25hcA==", 1)
	require.NoError(t, err)
	_, err = store.AppendUpdate(ctx, "doc-1", "carol", KindUpdate, "dXA9Mg==", 0)
	require.NoError(t, err)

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

// A crash or a full disk between the text and the snapshot: the rows stay marked unsaved, never the other way round, where the
// snapshot would hold words the saved text lacks and nothing would say so.
func TestSessionCommit_ASnapshotIsKeptOnlyOnceItsTextIsSaved(t *testing.T) {
	store := newFakeStore()
	writer := &fakeWriter{start: "saved", fail: true}
	s := newTestSession(store)
	s.writer = writer
	c := newTestClient("alice")
	s.join(c)
	commit := ClientMsg{Type: msgCommit, Update: "c25hcA==", Body: `{"type":"doc"}`}
	s.handleUpdate(t.Context(), c, ClientMsg{Type: msgUpdate, Update: "c2VlZA=="})
	s.handleUpdate(t.Context(), c, ClientMsg{Type: msgUpdate, Update: "dHlwZWQ="})

	s.handleCommit(t.Context(), c, commit)
	assert.True(t, drain(t, c).Refused)
	replay, err := store.LoadReplay(t.Context(), "doc-1")
	require.NoError(t, err)
	assert.Equal(t, []string{"alice"}, unsavedTypers(replay, false), "the next opening saves it")

	writer.fail, store.failAppend = false, true
	s.handleCommit(t.Context(), c, commit)
	assert.True(t, drain(t, c).Refused, "sent again until the room holds it too")
	assert.Equal(t, 1, writer.count())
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
