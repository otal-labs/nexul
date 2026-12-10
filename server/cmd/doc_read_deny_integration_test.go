package main

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDocReadDeny_TakesEveryOtherDocActionWithIt: carol holds every permission and is in the project, and a rule on a
// folder denies her docs:read. The doc in it is then not found to her through every door that names it, the ones that
// check another doc action included, and nothing she sends changes it.
func TestDocReadDeny_TakesEveryOtherDocActionWithIt(t *testing.T) {
	t.Parallel()
	c, _ := newPrivacyCast(t)
	const mark = "SALES-ONLY"
	project := toolJSON(t, c.h, c.owner, "project_create", `{"workspace_id":"workspace-default","name":"Storefront","prefix":"STO"}`)["id"].(string)
	callTool(t, c.h, c.owner, "permission_overwrite_update", `{"resource_type":"project","resource_ids":["`+project+`"],"role_ids":["role-everything"],"actions":["projects:open"],"state":"allow"}`)
	updated := toolJSON(t, c.h, c.owner, "project_update", `{"id":"`+project+`","doc_folders":{"create":[{"name":"Sales"}]}}`)["project"].(map[string]any)
	var folder string
	for _, f := range updated["doc_folders"].([]any) {
		if f.(map[string]any)["name"] == "Sales" {
			folder = f.(map[string]any)["id"].(string)
		}
	}
	require.NotEmpty(t, folder)
	doc := toolJSON(t, c.h, c.owner, "doc_create", `{"project_id":"`+project+`","folder_id":"`+folder+`","title":"`+mark+` pricing","body":"`+mark+` body"}`)["id"].(string)
	toolJSON(t, c.h, c.owner, "message_post", `{"doc_id":"`+doc+`","workspace_id":"workspace-default","body":"`+mark+` comment"}`)
	callTool(t, c.h, c.owner, "permission_overwrite_update", `{"resource_type":"folder","resource_ids":["`+folder+`"],"user_ids":["u-carol"],"actions":["docs:read"],"state":"deny"}`)

	for _, r := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/docs/" + doc, ""},
		{http.MethodPut, "/api/docs/" + doc, `{"title":"taken over"}`},
		{http.MethodPost, "/api/docs/" + doc + "/archive", `{}`},
		{http.MethodPost, "/api/docs/" + doc + "/lock", `{}`},
		{http.MethodDelete, "/api/docs/" + doc, ""},
		{http.MethodGet, "/api/chat/docs/" + doc + "/comments", ""},
		{http.MethodPost, "/api/chat/docs/" + doc + "/thread", `{"workspace_id":"workspace-default"}`},
	} {
		rec := callAPI(t, c.h, r.method, r.path, c.everyBits, r.body)
		assert.Contains(t, []int{http.StatusNotFound, http.StatusForbidden}, rec.Code, "%s %s: %s", r.method, r.path, rec.Body.String())
		assert.NotContains(t, rec.Body.String(), mark, "%s %s", r.method, r.path)
	}
	for tool, args := range map[string]string{
		"message_list":      `{"doc_id":"` + doc + `"}`,
		"message_post":      `{"doc_id":"` + doc + `","body":"hello"}`,
		"attachment_create": `{"doc_id":"` + doc + `","name":"a.txt","content":"eA=="}`,
		"doc_update":        `{"id":"` + doc + `","title":"taken over"}`,
	} {
		text, failed := toolText(t, c.h, c.everyBits, tool, args)
		assert.True(t, failed, "%s: %s", tool, text)
		assert.NotContains(t, text, mark, tool)
	}
	planted := callAPI(t, c.h, http.MethodPost, "/api/docs", c.everyBits, `{"project_id":"`+project+`","folder_id":"`+folder+`","title":"planted"}`)
	assert.Equal(t, http.StatusForbidden, planted.Code, "a doc created in the folder: %s", planted.Body.String())
	listed := callAPI(t, c.h, http.MethodGet, "/api/chat/conversations?workspace_id=workspace-default", c.everyBits, "")
	require.Equal(t, http.StatusOK, listed.Code)
	assert.NotContains(t, listed.Body.String(), mark, "the conversation list names the doc's thread")

	after := toolJSON(t, c.h, c.owner, "doc_get", `{"id":"`+doc+`"}`)
	assert.Equal(t, mark+" pricing", after["title"])
	assert.True(t, strings.Contains(after["body"].(string), mark+" body"), "the body is as its owner left it")
	assert.Equal(t, false, after["archived"])
}
