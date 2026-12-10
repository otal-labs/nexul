package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0205_ExistingMeetingsStartWithNoCallNotes upgrades a database holding a meeting: it keeps its row with
// empty call notes, an empty link list that decodes, and nobody named as their writer.
func TestMigration0205_ExistingMeetingsStartWithNoCallNotes(t *testing.T) {
	db := migrateBefore(t, "0205")
	_, err := db.Exec(`INSERT INTO meetings (id, workspace_id, organiser_id, title, starts_at, ends_at, created_at, updated_at)
		VALUES ('m-acme', 'workspace-default', 'u-alice', 'Standup', 1, 2, 1, 1)`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db))

	var notes, links, by string
	var at *int64
	require.NoError(t, db.QueryRow(`SELECT call_notes, call_note_links, call_notes_by, call_notes_at FROM meetings WHERE id = 'm-acme'`).Scan(&notes, &links, &by, &at))
	assert.Empty(t, notes)
	assert.Equal(t, "[]", links)
	assert.Empty(t, by)
	assert.Nil(t, at)
}
