package collab

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// storedRow is one update a room's store still holds from before a crash.
type storedRow struct {
	by   string
	kind UpdateKind
	base int64
}

// crashedRoom opens a room on what a crash left stored, joined by each opener.
func crashedRoom(t *testing.T, w *fakeWriter, rows []storedRow, openers ...*client) *session {
	t.Helper()
	store := newFakeStore()
	for _, r := range rows {
		_, err := store.AppendUpdate(t.Context(), "doc-1", r.by, r.kind, "cm93", r.base)
		require.NoError(t, err)
	}
	s := newTestSession(store)
	s.writer = w
	for _, c := range openers {
		s.join(c)
		require.NoError(t, s.sendInit(t.Context(), c))
	}
	return s
}

func saveLeftover(t *testing.T, s *session, c *client) {
	t.Helper()
	s.handleCommit(t.Context(), c, ClientMsg{Type: msgCommit, Leftover: true, Update: "bWVyZ2Vk", BaseSeq: s.seq, Title: "Mine", Body: `{"merged":true}`})
}

func TestLeftover_IsSavedOnceAsWhoeverTypedItLast(t *testing.T) {
	tests := []struct {
		name    string
		saved   string
		rows    []storedRow
		by      string
		editors []string
	}{
		{"typed after the last commit", "saved", []storedRow{{"alice", KindSnapshot, 0}, {"bob", KindUpdate, 0}, {"alice", KindUpdate, 0}}, "alice", []string{"bob", "alice"}},
		{"landed too late for the last commit", "saved", []storedRow{{"bob", KindUpdate, 0}, {"alice", KindSnapshot, 0}}, "bob", []string{"bob"}},
		{"typed into a room nobody had committed", "saved", []storedRow{{"carol", KindUpdate, 0}, {"alice", KindUpdate, 0}}, "alice", []string{"alice"}},
		{"pasted into a blank text, which sends no seed", "", []storedRow{{"alice", KindUpdate, 0}}, "alice", []string{"alice"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := &fakeWriter{start: tt.saved}
			dave, erin := newTestClient("dave"), newTestClient("erin")
			s := crashedRoom(t, w, tt.rows, dave, erin)

			saveLeftover(t, s, dave)
			saveLeftover(t, s, erin)

			assert.Equal(t, []commitCall{{docID: "doc-1", body: `{"merged":true}`, by: tt.by}}, w.calls)
			assert.Equal(t, [][]string{tt.editors}, w.sittings)
			replay, err := s.store.LoadReplay(t.Context(), "doc-1")
			require.NoError(t, err)
			assert.Empty(t, unsavedTypers(replay, false), "the next opening finds nothing left")
		})
	}
}

func TestLeftover_IsNotTakenFromARoomWithNothingUnsaved(t *testing.T) {
	tests := []struct {
		name string
		rows []storedRow
	}{
		{"only opened, so it holds a seed", []storedRow{{"alice", KindUpdate, 0}}},
		{"the last commit holds its author's own updates", []storedRow{{"alice", KindUpdate, 0}, {"alice", KindSnapshot, 0}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := &fakeWriter{start: "saved"}
			dave := newTestClient("dave")
			s := crashedRoom(t, w, tt.rows, dave)
			saveLeftover(t, s, dave)
			assert.Empty(t, w.calls)
		})
	}
}

// A save past the length limit is refused, so the room keeps the words and the next opening tries again.
func TestLeftover_ARefusedSaveLeavesItForTheNextOpening(t *testing.T) {
	w := &fakeWriter{fail: true}
	dave := newTestClient("dave")
	s := crashedRoom(t, w, []storedRow{{"alice", KindSnapshot, 0}, {"alice", KindUpdate, 0}}, dave)
	saveLeftover(t, s, dave)

	replay, err := s.store.LoadReplay(t.Context(), "doc-1")
	require.NoError(t, err)
	assert.Equal(t, []string{"alice"}, unsavedTypers(replay, false))
	assert.Empty(t, w.sittings)
	require.Equal(t, msgInit, drain(t, dave).Type)
	answer := drain(t, dave)
	assert.True(t, answer.Refused && answer.Leftover, "whoever reads it learns that it is not saved")
}

func TestLeftover_WithNoTextInItWritesNothing(t *testing.T) {
	w := &fakeWriter{start: "saved"}
	dave := newTestClient("dave")
	s := crashedRoom(t, w, []storedRow{{"alice", KindSnapshot, 0}, {"alice", KindUpdate, 0}}, dave)
	s.handleCommit(t.Context(), dave, ClientMsg{Type: msgCommit, Leftover: true, Update: "bWVyZ2Vk", BaseSeq: s.seq, Title: "Mine"})

	assert.Empty(t, w.calls, "the saved text would be emptied")
	replay, err := s.store.LoadReplay(t.Context(), "doc-1")
	require.NoError(t, err)
	assert.Equal(t, []string{"alice"}, unsavedTypers(replay, false))
}

// Somebody typing first saves the leftover in their own commit, so a leftover sent late must not put their words back.
func TestLeftover_OnceSomebodyTypesTheirCommitHoldsItAndBothAreCredited(t *testing.T) {
	w := &fakeWriter{}
	dave, erin := newTestClient("dave"), newTestClient("erin")
	s := crashedRoom(t, w, []storedRow{{"alice", KindSnapshot, 0}, {"alice", KindUpdate, 0}}, dave, erin)

	typeUpdate(s, erin)
	saveLeftover(t, s, dave)
	assert.Empty(t, w.calls)

	s.leave(dave)
	s.leave(erin)
	s.endSittingIfUnattended(t.Context())
	assert.Equal(t, [][]string{{"alice", "erin"}}, w.sittings)
}
