package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/meaning"
	"github.com/otal-labs/nexul/internal/platform/modelservice"
	"github.com/otal-labs/nexul/internal/searchindex"
	"github.com/otal-labs/nexul/internal/tickets"
)

var indexedAt = time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)

func indexSettings(generation string) searchindex.Settings {
	return searchindex.Settings{
		Settings:   modelservice.Settings{URL: "https://models.example.com/v1", Model: "small", Key: "acme-search-key-0001"},
		Generation: generation, Dims: 2, UpdatedBy: "alice", UpdatedAt: indexedAt,
	}
}

// newIndexStore has tickets t-1 and t-2 and doc d-1 waiting to be indexed as generation g-1.
func newIndexStore(t *testing.T) *Store {
	t.Helper()
	s := newTestStore(t)
	for _, id := range []string{"t-1", "t-2"} {
		tk := newTestTicket(id, "")
		tk.Title = "Ticket " + id
		require.NoError(t, s.Tickets.Create(t.Context(), tk))
	}
	require.NoError(t, s.Docs.Create(t.Context(), newTestDoc("d-1")))
	require.NoError(t, s.SearchIndex.Save(t.Context(), indexSettings("g-1"), true))
	return s
}

func indexCounts(t *testing.T, s *Store) searchindex.Counts {
	t.Helper()
	c, err := s.SearchIndex.Counts(t.Context())
	require.NoError(t, err)
	return c
}

// dueItems reads every item that is due by id, with a vector of parts parts on each.
func dueItems(t *testing.T, s *Store, parts int) map[string]searchindex.Item {
	t.Helper()
	items, err := s.SearchIndex.Due(t.Context(), time.Now(), false, 100)
	require.NoError(t, err)
	v, err := meaning.Pack([]float32{1, 2})
	require.NoError(t, err)
	out := map[string]searchindex.Item{}
	for _, it := range items {
		it.Vectors, it.Parts = v, parts
		out[it.ID] = it
	}
	return out
}

func TestSearchIndexRepo_Settings_RoundTripWithTheKeySealed(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	none, err := s.SearchIndex.Settings(t.Context())
	require.NoError(t, err)
	assert.Equal(t, searchindex.Settings{}, none)

	want := indexSettings("g-1")
	require.NoError(t, s.SearchIndex.Save(t.Context(), want, false, plainEvent("index.changed")))
	got, err := s.SearchIndex.Settings(t.Context())
	require.NoError(t, err)
	assert.Equal(t, want, got)
	var stored string
	require.NoError(t, s.db.QueryRowContext(t.Context(), `SELECT api_key FROM search_index_settings`).Scan(&stored))
	assert.NotContains(t, stored, want.Key)
	assert.Equal(t, []string{"index.changed"}, outboxTopicsOf(t, s))

	lost, err := otherKeyStore(s).SearchIndex.Settings(t.Context())
	require.NoError(t, err, "a key sealed on another machine leaves the rest readable")
	assert.True(t, lost.KeyLost)
	assert.Empty(t, lost.Key)
	assert.Equal(t, want.URL, lost.URL)

	want.Key = ""
	require.NoError(t, s.SearchIndex.Save(t.Context(), want, false))
	got, err = s.SearchIndex.Settings(t.Context())
	require.NoError(t, err)
	assert.Equal(t, want, got, "an address may ask for no key, which is not a lost one")
}

func TestSearchIndexRepo_Save_StartsOverOnlyWhenAsked(t *testing.T) {
	t.Parallel()
	s := newIndexStore(t)
	require.NoError(t, s.Docs.Create(t.Context(), newTestDoc("d-archived")))
	require.NoError(t, s.Docs.SetArchived(t.Context(), "d-archived", true))
	items := dueItems(t, s, 3)
	require.Len(t, items, 3)
	require.NoError(t, s.SearchIndex.Store(t.Context(), "g-1", []searchindex.Item{items["t-1"]}))
	require.NoError(t, s.SearchIndex.Refuse(t.Context(), "g-1", items["t-2"], "too long"))
	require.Equal(t, searchindex.Counts{Items: 1, Parts: 3, Waiting: 1, Refused: 1}, indexCounts(t, s))

	require.NoError(t, s.SearchIndex.Save(t.Context(), indexSettings("g-1"), false))
	assert.Equal(t, searchindex.Counts{Items: 1, Parts: 3, Waiting: 2}, indexCounts(t, s), "what was refused is tried again")

	require.NoError(t, s.SearchIndex.Save(t.Context(), indexSettings("g-2"), true))
	assert.Equal(t, searchindex.Counts{Waiting: 3}, indexCounts(t, s), "every ticket and live doc waits again")
}

func TestSearchIndexRepo_WritesWhoseEventCannotBeKeptLeaveTheIndexAsItWas(t *testing.T) {
	t.Parallel()
	s := newIndexStore(t)
	items := dueItems(t, s, 3)
	require.NoError(t, s.SearchIndex.Store(t.Context(), "g-1", []searchindex.Item{items["t-1"]}))
	want := indexCounts(t, s)

	require.Error(t, s.SearchIndex.Save(t.Context(), indexSettings("g-2"), true, unstorable()))
	require.Error(t, s.SearchIndex.Remove(t.Context(), unstorable()))
	require.Error(t, s.SearchIndex.Emit(t.Context(), plainEvent("index.told"), unstorable()))

	assert.Equal(t, want, indexCounts(t, s))
	st, err := s.SearchIndex.Settings(t.Context())
	require.NoError(t, err)
	assert.Equal(t, "g-1", st.Generation)
	assert.Empty(t, outboxTopicsOf(t, s))
}

func TestSearchIndexRepo_Remove_LeavesNothingAndStopsTheQueue(t *testing.T) {
	t.Parallel()
	s := newIndexStore(t)
	require.NoError(t, s.SearchIndex.Store(t.Context(), "g-1", []searchindex.Item{dueItems(t, s, 3)["t-1"]}))

	require.NoError(t, s.SearchIndex.Remove(t.Context(), plainEvent("index.removed")))
	require.NoError(t, s.Tickets.Create(t.Context(), newTestTicket("t-3", "")))

	assert.Equal(t, searchindex.Counts{}, indexCounts(t, s))
	st, err := s.SearchIndex.Settings(t.Context())
	require.NoError(t, err)
	assert.Equal(t, searchindex.Settings{}, st)
	_, ok, err := s.SearchIndex.NextDue(t.Context(), false)
	require.NoError(t, err)
	assert.False(t, ok)
	due, err := s.SearchIndex.Due(t.Context(), time.Now(), false, 10)
	require.NoError(t, err)
	assert.Empty(t, due)
	assert.Equal(t, []string{"index.removed"}, outboxTopicsOf(t, s))
}

func TestSearchIndexRepo_Due_ReadsTheTextsAndInAFullIndexOnlyWhatHoldsAPlace(t *testing.T) {
	t.Parallel()
	s := newIndexStore(t)
	items := dueItems(t, s, 3)
	assert.Equal(t, "Ticket t-1", items["t-1"].Title)
	assert.Equal(t, "Write migrations", items["t-1"].Body)
	assert.Equal(t, searchindex.KindDoc, items["d-1"].Kind)
	assert.Equal(t, "Storage Spine", items["d-1"].Title)
	assert.Equal(t, "SQLite, migrations, FTS5", items["d-1"].Body)
	first, err := s.SearchIndex.Due(t.Context(), time.Now(), false, 2)
	require.NoError(t, err)
	assert.Len(t, first, 2)

	require.NoError(t, s.SearchIndex.Store(t.Context(), "g-1", []searchindex.Item{items["t-1"], items["d-1"]}))
	_, ok, err := s.SearchIndex.NextDue(t.Context(), true)
	require.NoError(t, err)
	assert.False(t, ok, "t-2 waits, but holds no place")
	_, err = s.db.ExecContext(t.Context(), `UPDATE tickets SET title = 'Changed' WHERE id = 't-1'`)
	require.NoError(t, err)

	at, ok, err := s.SearchIndex.NextDue(t.Context(), true)
	require.NoError(t, err)
	assert.True(t, ok)
	assert.True(t, at.After(time.Now()), "a changed text settles before it is sent")
	held, err := s.SearchIndex.Due(t.Context(), at, true, 10)
	require.NoError(t, err)
	require.Len(t, held, 1)
	assert.Equal(t, searchindex.Item{Kind: searchindex.KindTicket, ID: "t-1", Title: "Changed", Body: "Write migrations", Held: 3}, held[0])
	assert.Equal(t, searchindex.Counts{Items: 1, Parts: 3, Held: 3, Waiting: 2}, indexCounts(t, s))
	at, ok, err = s.SearchIndex.NextDue(t.Context(), false)
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, time.Unix(0, 0), at, "with room, what waits longest is next")
}

func TestSearchIndexRepo_AnAnswerForWhatIsNoLongerTrueStoresNothing(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		meanwhile  string
		generation string
		waiting    int
	}{
		{"another model was chosen", "", "g-0", 3},
		{"search by meaning was switched off", `DELETE FROM search_index_settings`, "g-1", 3},
		{"the texts changed", `UPDATE tickets SET body = 'New'; UPDATE docs SET body_md = 'New'`, "g-1", 3},
		{"the items are gone", `DELETE FROM tickets; DELETE FROM docs`, "g-1", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := newIndexStore(t)
			items := dueItems(t, s, 3)
			_, err := s.db.ExecContext(t.Context(), tt.meanwhile)
			require.NoError(t, err)

			require.NoError(t, s.SearchIndex.Store(t.Context(), tt.generation, []searchindex.Item{items["t-1"], items["d-1"]}))
			require.NoError(t, s.SearchIndex.Refuse(t.Context(), tt.generation, items["t-2"], "too long"))

			assert.Equal(t, searchindex.Counts{Waiting: tt.waiting}, indexCounts(t, s))
		})
	}
}

func TestSearchIndexRepo_SetProblem_SaysWhetherItIsNews(t *testing.T) {
	t.Parallel()
	s := newIndexStore(t)
	for _, step := range []struct {
		generation, problem string
		changed             bool
	}{{"g-1", "", false}, {"g-0", "of the old address", false}, {"g-1", "no answer", true}, {"g-1", "no answer", false}} {
		changed, err := s.SearchIndex.SetProblem(t.Context(), step.generation, step.problem)
		require.NoError(t, err)
		assert.Equal(t, step.changed, changed, step.problem)
	}
	st, err := s.SearchIndex.Settings(t.Context())
	require.NoError(t, err)
	assert.Equal(t, "no answer", st.Problem)

	require.NoError(t, s.SearchIndex.Save(t.Context(), indexSettings("g-1"), false))
	st, err = s.SearchIndex.Settings(t.Context())
	require.NoError(t, err)
	assert.Empty(t, st.Problem, "a saved setting starts with none")
	require.NoError(t, s.SearchIndex.Emit(t.Context(), plainEvent("index.told")))
	assert.Equal(t, []string{"index.told"}, outboxTopicsOf(t, s))
}

func TestSearchIndexRepo_AQueryMadeWithAnotherModelFindsNothing(t *testing.T) {
	t.Parallel()
	s := newIndexStore(t)
	items := dueItems(t, s, 1)
	require.NoError(t, s.SearchIndex.Store(t.Context(), "g-1", []searchindex.Item{items["t-1"]}))
	for generation, want := range map[string][]string{"g-1": {"t-1"}, "g-0": nil} {
		near := &meaning.Query{Generation: generation, Vector: items["t-1"].Vectors, Until: time.Now().Add(10 * time.Second)}
		ids, err := s.Tickets.CloseTo(t.Context(), tickets.TicketFilter{Query: "billing"}, tickets.TicketScope{All: true}, near)
		require.NoError(t, err)
		assert.Equal(t, want, ids, generation)
	}
}
