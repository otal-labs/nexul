package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

// The cap counts on the trail a run's token names, so a token whose trail never reached the ticket's write would file
// without limit and nothing would say so.
func TestRunToken_ANarrowedRunsTicketIsCountedOnItsTrail(t *testing.T) {
	t.Parallel()
	db := migrated.DB(t)
	h, store, svc := routerOver(t, db)
	owner, plain := signedInOwner(t, store, svc)
	project := toolJSON(t, h, plain, "project_create", `{"workspace_id":"workspace-default","name":"Alpha","prefix":"ALP"}`)["id"].(string)
	_, err := db.Exec(`INSERT INTO play_trails (id, workspace_id, play_id, play_label, target_type, target_id, project_id, starter_id, via, state, started_at)
VALUES ('trail-1', 'workspace-default', 'p', 'Split with AI', 'ticket', 't', ?, ?, 'mcp', 'running', 1)`, project, owner)
	require.NoError(t, err)
	run, _, err := svc.authSvc.MintRunPAT(identity.WithTrail(t.Context(), "trail-1"), owner, "run", "", time.Now().Add(time.Hour), mcptool.ToolsetTicketsDocs)
	require.NoError(t, err)

	toolJSON(t, h, run, "ticket_create", `{"project_id":"`+project+`","title":"Piece"}`)

	var filed int
	require.NoError(t, db.QueryRow(`SELECT tickets_filed FROM play_trails WHERE id = 'trail-1'`).Scan(&filed))
	assert.Equal(t, 1, filed)
}
