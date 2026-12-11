package main

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/permissions"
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
	threadList, failed := toolText(t, c.h, c.everyBits, "message_list", `{"doc_id":"`+doc+`"}`)
	assert.False(t, failed, "a doc she cannot read lists as one with no thread: %s", threadList)
	assert.Contains(t, threadList, `"total":0`)
	assert.NotContains(t, threadList, mark)
	for tool, args := range map[string]string{
		"message_post":      `{"doc_id":"` + doc + `","body":"hello"}`,
		"attachment_create": `{"doc_id":"` + doc + `","name":"a.txt","content":"eA=="}`,
		"doc_update":        `{"id":"` + doc + `","title":"taken over"}`,
	} {
		text, failed := toolText(t, c.h, c.everyBits, tool, args)
		assert.True(t, failed, "%s: %s", tool, text)
		assert.NotContains(t, text, mark, tool)
	}
	// The collaborative editor's join asks this check, docs:write to edit and docs:read to view.
	for _, action := range []permissions.Action{permissions.DocsWrite, permissions.DocsRead} {
		can, err := c.svc.accessSvc.Can(as("u-carol"), "u-carol", doc, action)
		require.NoError(t, err)
		assert.False(t, can, "%s on the doc", action)
	}

	// The folder's routes ask the folder's rules too, or deleting it would lift the Deny from the doc inside.
	session, err := c.svc.authSvc.CreateSession(t.Context(), "u-carol")
	require.NoError(t, err)
	own := toolJSON(t, c.h, c.everyBits, "doc_create", `{"project_id":"`+project+`","title":"carol's own"}`)["id"].(string)
	for _, r := range []struct{ method, path, body string }{
		{http.MethodPut, "/api/docs/folders/" + folder, `{"name":"Mine now"}`},
		{http.MethodDelete, "/api/docs/folders/" + folder, ""},
		{http.MethodPost, "/api/docs/folders/" + folder + "/move", `{"parent_id":""}`},
		{http.MethodPut, "/api/docs/folders/" + folder + "/review", `{"required":true}`},
		{http.MethodPut, "/api/docs/folders/" + folder + "/publication", `{"indexable":false}`},
		{http.MethodPost, "/api/docs/folders", `{"project_id":"` + project + `","parent_id":"` + folder + `","name":"Inside"}`},
		{http.MethodPost, "/api/docs/" + own + "/move", `{"folder_id":"` + folder + `"}`},
	} {
		rec := callAPI(t, c.h, r.method, r.path, session, r.body)
		assert.Equal(t, http.StatusNotFound, rec.Code, "%s %s: %s", r.method, r.path, rec.Body.String())
	}
	folders := callAPI(t, c.h, http.MethodGet, "/api/docs/folders?project_id="+project, c.everyBits, "")
	require.Equal(t, http.StatusOK, folders.Code)
	assert.NotContains(t, folders.Body.String(), "Sales", "the folder list names a folder she can open nothing in")
	assert.Contains(t, folders.Body.String(), "Main")

	planted := callAPI(t, c.h, http.MethodPost, "/api/docs", c.everyBits, `{"project_id":"`+project+`","folder_id":"`+folder+`","title":"planted"}`)
	assert.Equal(t, http.StatusNotFound, planted.Code, "a doc created in the folder: %s", planted.Body.String())
	listed := callAPI(t, c.h, http.MethodGet, "/api/chat/conversations?workspace_id=workspace-default", c.everyBits, "")
	require.Equal(t, http.StatusOK, listed.Code)
	assert.NotContains(t, listed.Body.String(), mark, "the conversation list names the doc's thread")

	// A Deny on the project itself does the same for everything in it.
	denied := toolJSON(t, c.h, c.owner, "project_create", `{"workspace_id":"workspace-default","name":"Backoffice","prefix":"BKO"}`)["id"].(string)
	callTool(t, c.h, c.owner, "permission_overwrite_update", `{"resource_type":"project","resource_ids":["`+denied+`"],"role_ids":["role-everything"],"actions":["projects:open"],"state":"allow"}`)
	callTool(t, c.h, c.owner, "permission_overwrite_update", `{"resource_type":"project","resource_ids":["`+denied+`"],"user_ids":["u-carol"],"actions":["docs:read"],"state":"deny"}`)
	for path, body := range map[string]string{
		"/api/docs":         `{"project_id":"` + denied + `","title":"planted"}`,
		"/api/docs/folders": `{"project_id":"` + denied + `","name":"Planted"}`,
	} {
		rec := callAPI(t, c.h, http.MethodPost, path, c.everyBits, body)
		assert.Equal(t, http.StatusForbidden, rec.Code, "POST %s under a project Deny: %s", path, rec.Body.String())
	}
	// A list filtered by another doc action, such as the play runs on docs whose thread she sees, leaves out a doc in the
	// project even when a rule on the doc itself allows her that action.
	inDenied := toolJSON(t, c.h, c.owner, "doc_create", `{"project_id":"`+denied+`","title":"`+mark+` ledger"}`)["id"].(string)
	callTool(t, c.h, c.owner, "permission_overwrite_update", `{"resource_type":"doc","resource_ids":["`+inDenied+`"],"user_ids":["u-carol"],"actions":["docs:thread"],"state":"allow"}`)
	reach, err := c.svc.accessSvc.DocsWith(as("u-carol"), "u-carol", "", permissions.DocsThread)
	require.NoError(t, err)
	assert.NotContains(t, reach.Allowed, inDenied, "a doc's own Allow never lifts the project's docs:read Deny")
	assert.True(t, !slices.Contains(reach.ProjectIDs, denied) || slices.Contains(reach.Denied, inDenied), "nor does the project's answer")

	after := toolJSON(t, c.h, c.owner, "doc_get", `{"id":"`+doc+`"}`)
	assert.Equal(t, mark+" pricing", after["title"])
	assert.True(t, strings.Contains(after["body"].(string), mark+" body"), "the body is as its owner left it")
	assert.Equal(t, false, after["archived"])
	assert.Equal(t, folder, after["folder_id"], "still in its folder, under its rule")
}
