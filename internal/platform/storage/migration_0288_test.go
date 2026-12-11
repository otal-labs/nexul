package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Only the crowded cell is renumbered, in the order it showed; a tidy cell keeps its gap.
func TestMigration0288_RepairsCrowdedCellsAndZeroTimes(t *testing.T) {
	db := migrateBefore(t, "0288")
	_, err := db.Exec(`
INSERT INTO tickets (id, title, body, status, position, number, project_id, created_at, updated_at) VALUES
    ('a', 'A', '', 'open', 0, 1, NULL, 30, 30),
    ('b', 'B', '', 'open', 1, 2, NULL, 10, 10),
    ('c', 'C', '', 'open', 1, 3, NULL, 20, 20),
    ('d', 'D', '', 'done', 0, 4, NULL, 40, 40),
    ('e', 'E', '', 'done', 5, 5, NULL, 50, 50);
INSERT INTO automation_cursors (automation_id, last_created_at, last_event_id, updated_at) VALUES
    ('auto-zero', -62135596800, '', 1), ('auto-real', 1700000000, 'evt-1', 1);`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db))

	got := map[string]int{}
	rows, err := db.Query(`SELECT id, position FROM tickets WHERE id IN ('a', 'b', 'c', 'd', 'e')`)
	require.NoError(t, err)
	defer func() { require.NoError(t, rows.Close()) }()
	for rows.Next() {
		var id string
		var pos int
		require.NoError(t, rows.Scan(&id, &pos))
		got[id] = pos
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, map[string]int{"a": 0, "b": 1, "c": 2, "d": 0, "e": 5}, got, "the older of the two on slot 1 stays first; the tidy cell keeps its gap")
	assert.Equal(t, 0, count(t, db, `SELECT last_created_at FROM automation_cursors WHERE automation_id = 'auto-zero'`))
	assert.Equal(t, 1700000000, count(t, db, `SELECT last_created_at FROM automation_cursors WHERE automation_id = 'auto-real'`))
}
