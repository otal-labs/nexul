package storage_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/newservice"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

// TestNewServices_GoWithTheirProjectAndPerson: a workspace can only go once its projects have, so nothing of a run is left
// behind by either.
func TestNewServices_GoWithTheirProjectAndPerson(t *testing.T) {
	db := migrated.DB(t)
	st := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	exec := func(q string) error {
		_, err := db.Exec(q)
		return err
	}
	require.NoError(t, exec(`INSERT INTO workspaces (id, name, slug, created_at, updated_at) VALUES ('ws-acme', 'Acme', 'acme', 1, 1)`))
	for _, p := range []string{"p-one", "p-two"} {
		require.NoError(t, exec(`INSERT INTO projects (id, name, position, workspace_id, created_at, updated_at) VALUES ('`+p+`', '`+p+`', 0, 'ws-acme', 1, 1)`))
	}
	for _, u := range []string{"u-alice", "u-bob"} {
		require.NoError(t, exec(`INSERT INTO users (id, login, created_at, updated_at) VALUES ('`+u+`', '`+u+`', 1, 1)`))
	}
	now := time.Now()
	for _, id := range [][3]string{{"n-1", "p-one", "u-alice"}, {"n-2", "p-two", "u-alice"}, {"n-3", "p-two", "u-bob"}} {
		require.NoError(t, st.NewServices.Create(t.Context(), newservice.Run{ID: id[0], ProjectID: id[1], UserID: id[2], Steps: []newservice.Step{{Kind: "stack"}}, CreatedAt: now, UpdatedAt: now},
			eventbus.OutboxEvent{ID: "ev-" + id[0], Topic: newservice.TopicChanged, Payload: newservice.ChangedEvent{}}))
	}
	left := func() int {
		n := 0
		require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM new_services`).Scan(&n))
		return n
	}
	require.NoError(t, exec(`DELETE FROM users WHERE id = 'u-bob'`))
	assert.Equal(t, 2, left())
	require.Error(t, exec(`DELETE FROM workspaces WHERE id = 'ws-acme'`), "while it has a project")
	require.NoError(t, exec(`DELETE FROM projects WHERE workspace_id = 'ws-acme'`))
	assert.Zero(t, left())
	require.NoError(t, exec(`DELETE FROM workspaces WHERE id = 'ws-acme'`))
}
