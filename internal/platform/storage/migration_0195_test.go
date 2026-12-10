package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/tickets"
)

// TestMigration0195_ViewsKeepTheirFilterAndGoWithTheirProject upgrades a database at the previous schema, saves a view
// with a filter, reads it back whole, and deletes its project, then another view's owner, to see each go.
func TestMigration0195_ViewsKeepTheirFilterAndGoWithTheirProject(t *testing.T) {
	db := migrateBefore(t, "0195")
	_, err := db.Exec(`
INSERT INTO users (id, login, created_at, updated_at) VALUES ('u-alice', 'alice', 1, 1), ('u-bob', 'bob', 1, 1);
INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES ('p-shop', 'Shop', 'SHOP', 1, 'workspace-default', 1, 1), ('p-web', 'Web', 'WEB', 2, 'workspace-default', 1, 1);`)
	require.NoError(t, err)
	require.NoError(t, Migrate(db), "0195 applies on top, as an upgrade would")
	s := New(db, []byte("0123456789abcdef0123456789abcdef"))
	ctx := t.Context()

	uncategorized := ""
	at := time.Unix(1_700_000_000, 0).UTC()
	saved := &tickets.View{ID: "v-1", ProjectID: "p-shop", OwnerID: "u-alice", Name: "Payments", CreatedAt: at, UpdatedAt: at,
		Filter: tickets.ViewFilter{CategoryID: &uncategorized, StatusIDs: []string{"open"}, Labels: []string{"payments"}, Unblocked: true, Search: "cart"}}
	require.NoError(t, s.Tickets.CreateView(ctx, saved))
	require.NoError(t, s.Tickets.CreateView(ctx, &tickets.View{ID: "v-2", ProjectID: "p-web", OwnerID: "u-bob", Name: "Bob's", Shared: true, CreatedAt: at, UpdatedAt: at}))
	require.NoError(t, s.Tickets.CreateView(ctx, &tickets.View{ID: "v-3", ProjectID: "p-web", OwnerID: "u-alice", Name: "Zed", CreatedAt: at, UpdatedAt: at}))

	got, err := s.Tickets.GetView(ctx, "v-1")
	require.NoError(t, err)
	saved.OwnerLogin, saved.Filter = "alice", saved.Filter.WithLists()
	assert.Equal(t, saved, got)

	list, err := s.Tickets.ListViews(ctx, "p-web", "u-alice")
	require.NoError(t, err)
	require.Len(t, list, 2)
	assert.Equal(t, []string{"Zed", "Bob's"}, []string{list[0].Name, list[1].Name}, "the owner's first, then the shared ones")

	_, err = db.Exec(`DELETE FROM projects WHERE id = 'p-shop'`)
	require.NoError(t, err)
	_, err = s.Tickets.GetView(ctx, "v-1")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a view goes with its project")
	_, err = db.Exec(`DELETE FROM users WHERE id = 'u-bob'`)
	require.NoError(t, err)
	_, err = s.Tickets.GetView(ctx, "v-2")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "and with its owner")
}
