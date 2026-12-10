package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// TestMigration0233_ATicketFromBeforeIsNotMerged upgrades a database holding a ticket: it has no merge record, and its
// links read as before.
func TestMigration0233_ATicketFromBeforeIsNotMerged(t *testing.T) {
	db := migrateBefore(t, "0233")
	_, err := db.Exec(`INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES ('p-web', 'Web', 'WEB', 0, 'workspace-default', 1, 1);
INSERT INTO tickets (id, project_id, title, status, number, created_at, updated_at) VALUES ('t-1', 'p-web', 'Login times out', 'open', 1, 1, 1)`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db))

	s := New(db, []byte("0123456789abcdef0123456789abcdef"))
	_, err = s.Tickets.GetMerge(t.Context(), "t-1")
	assert.ErrorIs(t, err, apperrs.ErrNotFound)
	from, to, err := s.Tickets.ListLinkEnds(t.Context(), "t-1")
	require.NoError(t, err)
	assert.Empty(t, from)
	assert.Empty(t, to)
}
