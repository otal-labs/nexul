package storage

import (
	"database/sql"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

// TestMigration0552_TheNextTicketNumberReadsNoOtherTicket upgrades a project with many tickets: its highest number is
// the same, and is found by a few pages of an index inside the write that files a ticket, however many there are.
func TestMigration0552_TheNextTicketNumberReadsNoOtherTicket(t *testing.T) {
	t.Parallel()
	db := migrateBefore(t, "0552")
	_, err := db.Exec(`
INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES ('p-web', 'Web', 'WEB', 0, 'workspace-default', 0, 0);
WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 2000)
INSERT INTO tickets (id, project_id, title, body, status, number, created_at, updated_at)
SELECT 't-' || i, iif(i % 2, 'p-web', NULL), 'Ticket', printf('%0500d', i), 'open', i, 2000 - i, 0 FROM n`)
	require.NoError(t, err)
	require.NoError(t, Migrate(db))

	for project, want := range map[string]int64{"p-web": 1999, "": 2000, "p-none": 0} {
		pages := pagesRead(t, db, func(conn *sql.Conn) error {
			highest, err := sqlcgen.New(conn).MaxTicketNumberInProject(t.Context(), sql.NullString{String: project, Valid: project != ""})
			n, _, nerr := optionalInt(highest)
			require.NoError(t, nerr)
			assert.Equal(t, want, n, "project %q", project)
			return err
		})
		assert.LessOrEqual(t, pages, 3, "project %q", project)
	}
}
