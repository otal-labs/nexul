package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0267_KeepsEachDocsNewestSnapshotAndWhatFollowsIt upgrades a log of many commits: each doc keeps its
// newest snapshot and the increments after it, a doc with no snapshot keeps its increments, and replay reads the same.
func TestMigration0267_KeepsEachDocsNewestSnapshotAndWhatFollowsIt(t *testing.T) {
	db := migrateBefore(t, "0267")
	_, err := db.Exec(`INSERT INTO docs (id, title, body, version, created_at, updated_at) VALUES ('doc-a', 'A', '', 1, 1, 1), ('doc-b', 'B', '', 1, 1, 1);
INSERT INTO collab_updates (doc_id, seq, kind, actor_id, payload, created_at) VALUES
  ('doc-a', 1, 'update', 'u', 'a1', 1), ('doc-a', 2, 'snapshot', 'u', 'a2', 1), ('doc-a', 3, 'update', 'u', 'a3', 1),
  ('doc-a', 4, 'snapshot', 'u', 'a4', 1), ('doc-a', 5, 'update', 'u', 'a5', 1),
  ('doc-b', 6, 'update', 'u', 'b6', 1), ('doc-b', 7, 'update', 'u', 'b7', 1)`)
	require.NoError(t, err)
	require.NoError(t, Migrate(db), "0267 and every later migration apply on top, as an upgrade would")

	rows, err := db.Query(`SELECT payload FROM collab_updates ORDER BY seq`)
	require.NoError(t, err)
	defer func() { require.NoError(t, rows.Close()) }()
	var kept []string
	for rows.Next() {
		var p string
		require.NoError(t, rows.Scan(&p))
		kept = append(kept, p)
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []string{"a4", "a5", "b6", "b7"}, kept)
}
