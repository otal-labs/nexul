package storage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/collab"
)

// collabModel is what a doc's update log must still rebuild: every increment since the last reset, each with its seq.
type collabModel struct {
	increments []collab.StoredUpdate
	seq        int64
	// snapBase is the stored snapshot's base: no increment at or below it stays stored.
	snapBase int64
	// snapSeq is the stored snapshot's seq, below which a commit's base is refused.
	snapSeq int64
	snapped bool
}

// snapshotOf stands in for a Y.js state: the payloads of every increment the author had applied up to base.
func (m *collabModel) snapshotOf(base int64) string {
	var held []string
	for _, u := range m.increments {
		if u.Seq <= base {
			held = append(held, u.Payload)
		}
	}
	return "snap:" + strings.Join(held, ",")
}

// TestCollabStores_AReplayRebuildsEveryIncrementWhateverTheOrderOfCommits drives AppendUpdate, the snapshot trim,
// Reset and LoadReplay in any order on real SQLite and on the in-memory store, and after each step holds both to one
// model: the replay rebuilds every increment while a snapshot leaves no row it covers (NEXUL-469, #1840).
func TestCollabStores_AReplayRebuildsEveryIncrementWhateverTheOrderOfCommits(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	t.Run("sqlite", func(t *testing.T) {
		template, err := os.ReadFile(migratedTemplate(t))
		require.NoError(t, err)
		dir := t.TempDir()
		checks := 0
		rapid.Check(t, func(t *rapid.T) {
			// A store per check: seqs come from one table-wide counter, so a shared one would replay a shrunk case differently.
			checks++
			path := filepath.Join(dir, fmt.Sprintf("check-%d.db", checks))
			if err := os.WriteFile(path, template, 0o600); err != nil {
				t.Fatal(err)
			}
			db, err := OpenDB(path)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = db.Close() }() //nolint:errcheck // a close error says nothing about what the test checks
			s := New(db, testEncKey)
			for _, id := range []string{"doc-1", "doc-2"} {
				if err := s.Docs.Create(ctx, newTestDoc(id)); err != nil {
					t.Fatal(err)
				}
			}
			runCollabModel(ctx, t, s.Collab, func() []collab.StoredUpdate { return collabUpdatesFor(t, s, "doc-1") })
		})
	})
	t.Run("memory", func(t *testing.T) {
		rapid.Check(t, func(t *rapid.T) {
			store := collab.NewMemoryStore()
			runCollabModel(ctx, t, store, func() []collab.StoredUpdate {
				replay, err := store.LoadReplay(ctx, "doc-1")
				if err != nil {
					t.Fatal(err)
				}
				if replay.Snapshot == nil {
					return replay.Increments
				}
				return append([]collab.StoredUpdate{*replay.Snapshot}, replay.Increments...)
			})
		})
	})
}

// runCollabModel applies random steps to store and checks it against the model after each; rows lists doc-1's stored rows.
func runCollabModel(ctx context.Context, t *rapid.T, store collab.Store, rows func() []collab.StoredUpdate) {
	m := &collabModel{}
	writes := 0
	appended := func(seq int64, err error) int64 {
		if err != nil {
			t.Fatal(err)
		}
		if seq <= m.seq {
			t.Fatalf("seq %d after %d", seq, m.seq)
		}
		m.seq = seq
		return seq
	}
	t.Repeat(map[string]func(*rapid.T){
		"update": func(t *rapid.T) {
			writes++
			payload := fmt.Sprintf("u%d", writes)
			seq := appended(store.AppendUpdate(ctx, "doc-1", "alice", collab.KindUpdate, payload, 0))
			m.increments = append(m.increments, collab.StoredUpdate{Seq: seq, Payload: payload})
		},
		"update another doc": func(t *rapid.T) {
			if _, err := store.AppendUpdate(ctx, "doc-2", "carol", collab.KindUpdate, "other", 0); err != nil {
				t.Fatal(err)
			}
		},
		"snapshot": func(t *rapid.T) {
			base := rapid.Int64Range(0, m.seq).Draw(t, "base")
			seq, err := store.AppendUpdate(ctx, "doc-1", "bob", collab.KindSnapshot, m.snapshotOf(base), base)
			if base < m.snapSeq {
				if !errors.Is(err, collab.ErrSnapshotBehind) {
					t.Fatalf("a snapshot based at %d, below the stored one at %d, was taken: seq %d, %v", base, m.snapSeq, seq, err)
				}
				return
			}
			m.snapSeq = appended(seq, err)
			m.snapBase, m.snapped = base, true
		},
		"reset": func(t *rapid.T) {
			seq, err := store.Reset(ctx, "doc-1")
			if err != nil {
				t.Fatal(err)
			}
			*m = collabModel{seq: seq, snapBase: seq}
		},
		"": func(t *rapid.T) {
			checkCollabReplay(ctx, t, store, "doc-1", m)
			checkCollabTrim(t, rows(), m)
		},
	})
}

// checkCollabReplay holds what LoadReplay hands a joiner to the model.
func checkCollabReplay(ctx context.Context, t *rapid.T, store collab.Store, docID string, m *collabModel) {
	replay, err := store.LoadReplay(ctx, docID)
	if err != nil {
		t.Fatal(err)
	}
	if replay.Seq != m.seq {
		t.Fatalf("replay seq %d, want %d", replay.Seq, m.seq)
	}
	rebuilt := map[string]bool{}
	if replay.Snapshot != nil {
		for p := range strings.SplitSeq(strings.TrimPrefix(replay.Snapshot.Payload, "snap:"), ",") {
			rebuilt[p] = p != ""
		}
	}
	for _, u := range replay.Increments {
		rebuilt[u.Payload] = true
	}
	for _, u := range m.increments {
		if !rebuilt[u.Payload] {
			t.Fatalf("increment %s (seq %d) is gone from the replay: snapshot %v, increments %v", u.Payload, u.Seq, replay.Snapshot, replay.Increments)
		}
		delete(rebuilt, u.Payload)
	}
	for p, held := range rebuilt {
		if held {
			t.Fatalf("the replay holds %s, which no increment since the last reset wrote", p)
		}
	}
}

// checkCollabTrim holds the stored rows to one snapshot and the increments it may not hold.
func checkCollabTrim(t *rapid.T, rows []collab.StoredUpdate, m *collabModel) {
	snapshots := slices.IndexFunc(rows, func(u collab.StoredUpdate) bool { return u.Kind == collab.KindSnapshot })
	if snapshots >= 0 && slices.ContainsFunc(rows[snapshots+1:], func(u collab.StoredUpdate) bool { return u.Kind == collab.KindSnapshot }) {
		t.Fatalf("more than one snapshot is stored: %v", rows)
	}
	for _, u := range rows {
		if m.snapped && u.Kind == collab.KindUpdate && u.Seq <= m.snapBase {
			t.Fatalf("increment seq %d stays below the newest snapshot's base %d: %v", u.Seq, m.snapBase, rows)
		}
	}
}
