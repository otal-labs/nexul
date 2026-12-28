package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/tickets"
)

// TestMigration0222_ReleasesKeepOneReleasePerTicketAndGoWithTheirProject upgrades a database at the previous schema
// holding tickets, then puts a ticket in two releases in turn, deletes a ticket and the release's project, and sees
// each membership row go with them while the other project's ticket stays.
func TestMigration0222_ReleasesKeepOneReleasePerTicketAndGoWithTheirProject(t *testing.T) {
	db := migrateBefore(t, "0222")
	_, err := db.Exec(`
INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES ('p-shop', 'Shop', 'SHOP', 1, 'workspace-default', 1, 1), ('p-web', 'Web', 'WEB', 2, 'workspace-default', 1, 1);
INSERT INTO tickets (id, title, body, status, project_id, created_at, updated_at) VALUES ('t-1', 'Cart', '', 'open', 'p-web', 1, 1), ('t-2', 'Receipts', '', 'open', 'p-shop', 1, 1);`)
	require.NoError(t, err)
	require.NoError(t, Migrate(db), "0222 applies on top, as an upgrade would")
	s := New(db, []byte("0123456789abcdef0123456789abcdef"))
	ctx := t.Context()

	at := time.Unix(1_700_000_000, 0).UTC()
	first := &tickets.Release{ID: "r-1", ProjectID: "p-shop", Name: "2.4", Date: "2026-12-31", State: tickets.ReleasePlanned, CreatedAt: at, UpdatedAt: at}
	require.NoError(t, s.Tickets.CreateRelease(ctx, first))
	require.NoError(t, s.Tickets.CreateRelease(ctx, &tickets.Release{ID: "r-2", ProjectID: "p-shop", Name: "2.5", State: tickets.ReleasePlanned, CreatedAt: at.Add(time.Hour), UpdatedAt: at}))
	got, err := s.Tickets.GetRelease(ctx, "r-1")
	require.NoError(t, err)
	assert.Equal(t, first, got)
	page, total, err := s.Tickets.PageReleases(ctx, "p-shop", false, paging.Window{Limit: 10})
	require.NoError(t, err)
	assert.Equal(t, 2, total)
	assert.Equal(t, "r-2", page[0].ID, "newest first")
	found, err := s.Tickets.SearchReleases(ctx, tickets.TicketScope{All: true}, "workspace-default", "2.4", 10)
	require.NoError(t, err)
	require.Len(t, found, 1, "the search box finds a release by its name")
	assert.Equal(t, "r-1", found[0].ID)

	require.NoError(t, s.Tickets.SetTicketRelease(ctx, "t-1", "r-1", at))
	require.NoError(t, s.Tickets.SetTicketRelease(ctx, "t-1", "r-2", at))
	in, err := s.Tickets.TicketRelease(ctx, "t-1")
	require.NoError(t, err)
	assert.Equal(t, "r-2", in, "a ticket is in one release at a time")
	require.NoError(t, s.Tickets.SetTicketRelease(ctx, "t-2", "r-2", at))
	same, err := s.Tickets.SameWorkspace(ctx, "p-shop", "p-web")
	require.NoError(t, err)
	assert.True(t, same)

	_, err = db.Exec(`DELETE FROM tickets WHERE id = 't-2'`)
	require.NoError(t, err)
	var rows int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM release_tickets WHERE ticket_id = 't-2'`).Scan(&rows))
	assert.Zero(t, rows, "a deleted ticket leaves its release")
	_, err = db.Exec(`DELETE FROM projects WHERE id = 'p-shop'`)
	require.NoError(t, err)
	_, err = s.Tickets.GetRelease(ctx, "r-1")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a release goes with its project")
	in, err = s.Tickets.TicketRelease(ctx, "t-1")
	require.NoError(t, err)
	assert.Empty(t, in, "and its tickets, in another project, stay and are in no release")
}
