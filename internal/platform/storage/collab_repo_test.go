package storage

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/collab"
)

// collabUpdatesFor inspects the raw rows behind the repo, so tests pin which rows a snapshot replaces.
func collabUpdatesFor(t rapid.TB, s *Store, docID string) []collab.StoredUpdate {
	t.Helper()
	rows, err := s.db.Query(`SELECT seq, kind, actor_id, payload, created_at FROM collab_updates WHERE doc_id = ? ORDER BY seq`, docID)
	require.NoError(t, err)
	defer func() { require.NoError(t, rows.Close()) }()
	var out []collab.StoredUpdate
	for rows.Next() {
		var u collab.StoredUpdate
		var created int64
		require.NoError(t, rows.Scan(&u.Seq, &u.Kind, &u.ActorID, &u.Payload, &created))
		u.CreatedAt = time.Unix(created, 0).UTC()
		out = append(out, u)
	}
	require.NoError(t, rows.Err())
	return out
}

func TestCollabRepo_AppendAndReplay(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	require.NoError(t, s.Docs.Create(ctx, newTestDoc("doc-1")))

	seq1, err := s.Collab.AppendUpdate(ctx, "doc-1", "alice", collab.KindUpdate, "dXA9MQ==", 0)
	require.NoError(t, err)
	seq2, err := s.Collab.AppendUpdate(ctx, "doc-1", "bob", collab.KindUpdate, "dXA9Mg==", 0)
	require.NoError(t, err)
	_, err = s.Collab.AppendUpdate(ctx, "doc-1", "alice", collab.KindSnapshot, "c25hcA==", seq2)
	require.NoError(t, err)
	seq4, err := s.Collab.AppendUpdate(ctx, "doc-1", "carol", collab.KindUpdate, "dXA9NA==", 0)
	require.NoError(t, err)

	replay, err := s.Collab.LoadReplay(ctx, "doc-1")
	require.NoError(t, err)
	require.NotNil(t, replay.Snapshot)
	assert.Equal(t, "c25hcA==", replay.Snapshot.Payload)
	assert.Equal(t, collab.KindSnapshot, replay.Snapshot.Kind)
	require.Len(t, replay.Increments, 1)
	assert.Equal(t, "dXA9NA==", replay.Increments[0].Payload)
	assert.Equal(t, seq4, replay.Seq)
	assert.Less(t, seq1, seq2, "seqs share one counter per doc")

	// No state at all for an untouched doc: empty replay, no snapshot.
	empty, err := s.Collab.LoadReplay(ctx, "doc-empty")
	require.NoError(t, err)
	assert.Nil(t, empty.Snapshot)
	assert.Empty(t, empty.Increments)
	assert.Zero(t, empty.Seq)
}

// TestCollabRepo_ASnapshotReplacesEverythingBeforeIt: a replay reads only the newest snapshot and the increments after
// it, so a doc edited for days keeps one snapshot, not one per commit (each can be megabytes).
func TestCollabRepo_ASnapshotReplacesEverythingBeforeIt(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	require.NoError(t, s.Docs.Create(ctx, newTestDoc("doc-1")))
	require.NoError(t, s.Docs.Create(ctx, newTestDoc("doc-2")))
	_, err := s.Collab.AppendUpdate(ctx, "doc-2", "bob", collab.KindSnapshot, "b3RoZXI=", 0)
	require.NoError(t, err)
	for i := range 20 {
		applied, err := s.Collab.AppendUpdate(ctx, "doc-1", "alice", collab.KindUpdate, fmt.Sprintf("dXA9%d", i), 0)
		require.NoError(t, err)
		_, err = s.Collab.AppendUpdate(ctx, "doc-1", "alice", collab.KindSnapshot, fmt.Sprintf("c25hcA%d", i), applied)
		require.NoError(t, err)
	}
	last, err := s.Collab.AppendUpdate(ctx, "doc-1", "bob", collab.KindUpdate, "dXA9bGFzdA==", 0)
	require.NoError(t, err)

	rows := collabUpdatesFor(t, s, "doc-1")
	require.Len(t, rows, 2, "the newest snapshot and the increment after it")
	assert.Equal(t, "c25hcA19", rows[0].Payload)
	assert.Equal(t, last, rows[1].Seq)
	assert.Len(t, collabUpdatesFor(t, s, "doc-2"), 1, "another doc's snapshot stays")
	replay, err := s.Collab.LoadReplay(ctx, "doc-1")
	require.NoError(t, err)
	assert.Equal(t, "c25hcA19", replay.Snapshot.Payload)
	require.Len(t, replay.Increments, 1)
	assert.Equal(t, last, replay.Seq)
}

// TestCollabRepo_ASnapshotKeepsAnIncrementAboveItsBase: bob's update landed after the state alice's snapshot was built
// from, so the snapshot may not hold it and a joiner replays it until a snapshot whose base covers it (NEXUL-469).
func TestCollabRepo_ASnapshotKeepsAnIncrementAboveItsBase(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	require.NoError(t, s.Docs.Create(ctx, newTestDoc("doc-1")))
	base, err := s.Collab.AppendUpdate(ctx, "doc-1", "alice", collab.KindUpdate, "YWxpY2U=", 0)
	require.NoError(t, err)
	_, err = s.Collab.AppendUpdate(ctx, "doc-1", "bob", collab.KindUpdate, "Ym9i", 0)
	require.NoError(t, err)
	_, err = s.Collab.AppendUpdate(ctx, "doc-1", "alice", collab.KindSnapshot, "c25hcA==", base)
	require.NoError(t, err)
	carol, err := s.Collab.AppendUpdate(ctx, "doc-1", "carol", collab.KindUpdate, "Y2Fyb2w=", 0)
	require.NoError(t, err)

	replay, err := s.Collab.LoadReplay(ctx, "doc-1")
	require.NoError(t, err)
	require.NotNil(t, replay.Snapshot)
	assert.Equal(t, "c25hcA==", replay.Snapshot.Payload)
	payloads := []string{}
	for _, u := range replay.Increments {
		payloads = append(payloads, u.Payload)
	}
	assert.Equal(t, []string{"Ym9i", "Y2Fyb2w="}, payloads, "bob's update is replayed, alice's own is in her snapshot")

	_, err = s.Collab.AppendUpdate(ctx, "doc-1", "dave", collab.KindSnapshot, "bmV4dA==", carol)
	require.NoError(t, err)
	rows := collabUpdatesFor(t, s, "doc-1")
	require.Len(t, rows, 1, "a snapshot whose base covers every increment leaves only itself")
	assert.Equal(t, "bmV4dA==", rows[0].Payload)
}

// TestCollabRepo_ASnapshotBasedBelowTheStoredOneIsRefused: alice committed before carol's update reached her, after
// bob's snapshot had trimmed it, so taking alice's snapshot would drop carol's update from every replay (NEXUL-512).
func TestCollabRepo_ASnapshotBasedBelowTheStoredOneIsRefused(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	require.NoError(t, s.Docs.Create(ctx, newTestDoc("doc-1")))
	carol, err := s.Collab.AppendUpdate(ctx, "doc-1", "carol", collab.KindUpdate, "Y2Fyb2w=", 0)
	require.NoError(t, err)
	_, err = s.Collab.AppendUpdate(ctx, "doc-1", "bob", collab.KindSnapshot, "Ym9iK2Nhcm9s", carol)
	require.NoError(t, err)

	_, err = s.Collab.AppendUpdate(ctx, "doc-1", "alice", collab.KindSnapshot, "YWxpY2U=", carol-1)

	replay, loadErr := s.Collab.LoadReplay(ctx, "doc-1")
	require.NoError(t, loadErr)
	require.NotNil(t, replay.Snapshot)
	assert.Equal(t, "Ym9iK2Nhcm9s", replay.Snapshot.Payload, "bob's snapshot, the only place carol's update lives, stays")
	require.ErrorIs(t, err, collab.ErrSnapshotBehind)
}

func TestCollabRepo_UpdateLogCascadesWithDocDelete(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	require.NoError(t, s.Docs.Create(ctx, newTestDoc("doc-1")))
	_, err := s.Collab.AppendUpdate(ctx, "doc-1", "alice", collab.KindUpdate, "dXA9MQ==", 0)
	require.NoError(t, err)

	require.NoError(t, s.Docs.Delete(ctx, "doc-1"))
	assert.Empty(t, collabUpdatesFor(t, s, "doc-1"))
}

// TestCollabRepo_ResetDropsLogAndRaisesSeq pins what a reset promises the hub: nothing left to replay, and a seq no
// pre-reset client can have seen, which every later append is above (NEXUL-511).
func TestCollabRepo_ResetDropsLogAndRaisesSeq(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	require.NoError(t, s.Docs.Create(ctx, newTestDoc("doc-1")))
	_, err := s.Collab.AppendUpdate(ctx, "doc-1", "alice", collab.KindUpdate, "dXA9MQ==", 0)
	require.NoError(t, err)
	last, err := s.Collab.AppendUpdate(ctx, "doc-1", "alice", collab.KindSnapshot, "c25hcA==", 1)
	require.NoError(t, err)
	// An older build could leave last_seq below the doc's rows; the reset must still land above them.
	_, err = s.db.ExecContext(ctx, `UPDATE collab_sessions SET last_seq = 1 WHERE doc_id = 'doc-1'`)
	require.NoError(t, err)

	seq, err := s.Collab.Reset(ctx, "doc-1")
	require.NoError(t, err)
	assert.Greater(t, seq, last)

	replay, err := s.Collab.LoadReplay(ctx, "doc-1")
	require.NoError(t, err)
	assert.Nil(t, replay.Snapshot)
	assert.Empty(t, replay.Increments)
	assert.Equal(t, seq, replay.Seq)

	next, err := s.Collab.AppendUpdate(ctx, "doc-1", "bob", collab.KindUpdate, "dXA9Mg==", 0)
	require.NoError(t, err)
	assert.Greater(t, next, seq, "a commit based on the reset would otherwise trim this update")

	require.NoError(t, s.Docs.Create(ctx, newTestDoc("doc-untouched")))
	first, err := s.Collab.Reset(ctx, "doc-untouched")
	require.NoError(t, err)
	assert.Positive(t, first, "a doc never edited live still gets a seq above the zero a client starts from")
}

// A crash after a save from outside the room and before the room's reset must not leave text older than the save, which the
// next opening would write back over it.
func TestDocsRepo_Update_ANewBodyDropsTheRoomsStoredUpdatesWithIt(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := newTestStore(t)
	d := newTestDoc("doc-1")
	require.NoError(t, s.Docs.Create(ctx, d))
	_, err := s.Collab.AppendUpdate(ctx, "doc-1", "alice", collab.KindUpdate, "dHlwZWQ=", 0)
	require.NoError(t, err)

	d.Title, d.KeepBody = "Renamed", true
	require.NoError(t, s.Docs.Update(ctx, d, "", "", nil))
	assert.Len(t, collabUpdatesFor(t, s, "doc-1"), 1, "a rename leaves the room its text")

	d.Body, d.KeepBody = "Written by a tool", false
	require.NoError(t, s.Docs.Update(ctx, d, "", "", nil))
	assert.Empty(t, collabUpdatesFor(t, s, "doc-1"))
}
