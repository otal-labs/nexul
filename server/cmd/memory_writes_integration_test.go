package main

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

// A narrowed run's token carries whether its play may write memories, from its mint through the MCP server to the write.
func TestRunToken_NarrowedWithoutTheOptIn_OnlyProposesMemories(t *testing.T) {
	t.Parallel()
	h, store, svc := routerOver(t, migrated.DB(t))
	owner, plain := signedInOwner(t, store, svc)
	project := toolJSON(t, h, plain, "project_create", `{"workspace_id":"workspace-default","name":"Alpha","prefix":"ALP"}`)["id"].(string)
	ticket := toolJSON(t, h, plain, "ticket_create", `{"project_id":"`+project+`","title":"The api crashed"}`)["id"].(string)
	token := func(writes bool) string {
		raw, _, err := svc.authSvc.MintRunPAT(identity.WithMemoryWrites(t.Context(), writes), owner, "run", "", time.Now().Add(time.Hour), mcptool.ToolsetTicketsDocs)
		require.NoError(t, err)
		return raw
	}
	write := `{"project_id":"` + project + `","title":"Deploys","body":"Run make migrate.","always_included":true}`
	held, opted := token(false), token(true)

	refused := sendToolCall(h, held, "memory_create", write)
	require.Equal(t, http.StatusOK, refused.Code)
	assert.Contains(t, refused.Body.String(), `"isError":true`)
	assert.Contains(t, refused.Body.String(), "proposed_from_ticket")

	proposal := toolJSON(t, h, held, "memory_create", `{"project_id":"`+project+`","title":"Deploys","body":"Run make migrate.","proposed_from_ticket":"`+ticket+`"}`)
	assert.Equal(t, "open", proposal["state"])
	assert.NotEmpty(t, toolJSON(t, h, opted, "memory_create", write)["id"])
}
