package main

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestReadDeny_TakesEveryOtherActionOfItsDomain: carol holds every permission and is in the project; a rule denies her
// the read of tickets, memories, a channel or a play, and every other action of that domain is then refused her, over
// HTTP and MCP. Alice reads tickets through a project rule and holds no write: her write stays refused, as before.
func TestReadDeny_TakesEveryOtherActionOfItsDomain(t *testing.T) {
	t.Parallel()
	c, _ := newPrivacyCast(t)
	project := toolJSON(t, c.h, c.owner, "project_create", `{"workspace_id":"workspace-default","name":"Storefront","prefix":"STO"}`)["id"].(string)
	callTool(t, c.h, c.owner, "permission_overwrite_update", `{"resource_type":"project","resource_ids":["`+project+`"],"role_ids":["role-everything"],"actions":["projects:open"],"state":"allow"}`)
	ticket := toolJSON(t, c.h, c.owner, "ticket_create", `{"project_id":"`+project+`","title":"Pricing page"}`)["id"].(string)
	memory := toolJSON(t, c.h, c.owner, "memory_create", `{"project_id":"`+project+`","title":"Style","when_to_use":"always","body":"short"}`)["id"].(string)
	channel := decodeBody[struct {
		ID string `json:"id"`
	}](t, callAPI(t, c.h, http.MethodPost, "/api/chat/channels", c.owner, `{"workspace_id":"workspace-default","name":"pricing"}`)).ID
	play := toolJSON(t, c.h, c.owner, "play_create", `{"workspace_id":"workspace-default","label":"Plan it","type":"ticket","show_when_stage":"backlog","instructions":"plan"}`)["id"].(string)
	deny := func(resourceType, id, action string) {
		callTool(t, c.h, c.owner, "permission_overwrite_update", `{"resource_type":"`+resourceType+`","resource_ids":["`+id+`"],"user_ids":["u-carol"],"actions":["`+action+`"],"state":"deny"}`)
	}
	deny("project", project, "tickets:read")
	deny("project", project, "memories:read")
	deny("channel", channel, "channels:read")
	deny("play", play, "plays:read")

	refused := func(code int) bool { return code == http.StatusForbidden || code == http.StatusNotFound }
	for _, r := range []struct{ method, path, body string }{
		{http.MethodPatch, "/api/tickets/" + ticket, `{"title":"taken over"}`},
		{http.MethodDelete, "/api/tickets/" + ticket, ""},
		{http.MethodPost, "/api/tickets", `{"project_id":"` + project + `","title":"planted"}`},
		{http.MethodPut, "/api/memories/" + memory, `{"title":"taken over","when_to_use":"always","body":"x"}`},
		{http.MethodDelete, "/api/memories/" + memory, ""},
		{http.MethodPost, "/api/chat/conversations/" + channel + "/messages", `{"body":"hello"}`},
		{http.MethodPatch, "/api/chat/conversations/" + channel, `{"name":"mine"}`},
		{http.MethodPatch, "/api/workspaces/workspace-default/plays/" + play, `{"label":"Mine"}`},
		{http.MethodDelete, "/api/workspaces/workspace-default/plays/" + play, ""},
	} {
		rec := callAPI(t, c.h, r.method, r.path, c.everyBits, r.body)
		assert.True(t, refused(rec.Code), "%s %s: %d %s", r.method, r.path, rec.Code, rec.Body.String())
	}
	for tool, args := range map[string]string{
		"ticket_update": `{"id":"` + ticket + `","title":"taken over"}`,
		"ticket_delete": `{"id":"` + ticket + `"}`,
		"ticket_create": `{"project_id":"` + project + `","title":"planted"}`,
		"memory_update": `{"id":"` + memory + `","title":"taken over"}`,
		"memory_delete": `{"id":"` + memory + `"}`,
		"message_post":  `{"conversation_id":"` + channel + `","body":"hello"}`,
		"play_update":   `{"id":"` + play + `","label":"Mine"}`,
		"play_delete":   `{"id":"` + play + `"}`,
		"play_run":      `{"id":"` + play + `","ticket_id":"` + ticket + `"}`,
	} {
		text, failed := toolText(t, c.h, c.everyBits, tool, args)
		assert.True(t, failed, "%s: %s", tool, text)
	}

	// Reading without writing stays reading only.
	callTool(t, c.h, c.owner, "permission_overwrite_update", `{"resource_type":"project","resource_ids":["`+project+`"],"user_ids":["u-alice"],"actions":["projects:open","tickets:read"],"state":"allow"}`)
	rec := callAPI(t, c.h, http.MethodGet, "/api/tickets/"+ticket, c.alice, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.True(t, refused(callAPI(t, c.h, http.MethodPatch, "/api/tickets/"+ticket, c.alice, `{"title":"x"}`).Code), "a reader without write")

	after := toolJSON(t, c.h, c.owner, "ticket_get", `{"id":"`+ticket+`"}`)
	assert.Equal(t, "Pricing page", after["title"], "the ticket is as its owner left it")
}
