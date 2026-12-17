package main

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTicketStatus_AnotherProjectsColumnIsRefusedOnBothAdapters: a ticket moved to a column of another project, by the
// browser route or by ticket_update, is refused as invalid and stays where it was, on its project's board.
func TestTicketStatus_AnotherProjectsColumnIsRefusedOnBothAdapters(t *testing.T) {
	t.Parallel()
	c := newSharingCast(t)
	promoteAlice(t, c)
	alpha := toolJSON(t, c.h, c.alice, "project_create", `{"workspace_id":"workspace-default","name":"Alpha","prefix":"ALP"}`)["id"].(string)
	bravo := toolJSON(t, c.h, c.alice, "project_create", `{"workspace_id":"workspace-default","name":"Bravo","prefix":"BRV"}`)["id"].(string)
	created := toolJSON(t, c.h, c.alice, "ticket_create", `{"project_id":"`+alpha+`","title":"Ship alpha"}`)
	ticket, landed := created["id"].(string), created["status_id"].(string)
	var foreign string
	require.NoError(t, c.db.QueryRowContext(t.Context(), `SELECT id FROM statuses WHERE project_id = ? ORDER BY position DESC LIMIT 1`, bravo).Scan(&foreign))

	text, failed := toolText(t, c.h, c.alice, "ticket_update", `{"id":"`+ticket+`","status_id":"`+foreign+`"}`)
	assert.True(t, failed, text)
	assert.Contains(t, text, "not a column of this project")

	rec := callAPI(t, c.h, http.MethodPatch, "/api/tickets/"+ticket+"/status", c.alice, `{"status":"`+foreign+`"}`)
	assert.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())

	var status string
	require.NoError(t, c.db.QueryRowContext(t.Context(), `SELECT status FROM tickets WHERE id = ?`, ticket).Scan(&status))
	assert.Equal(t, landed, status)
}
