package main

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestHidden_AThreadAMessageAndAFileAnswerAsOnesThatDoNotExist: alice is in the workspace and not in the project. Every
// request that names its doc's thread, a message in a thread or a file on the doc answers her exactly as the same
// request on an id that does not exist, so a refusal never tells her the thing is there.
func TestHidden_AThreadAMessageAndAFileAnswerAsOnesThatDoNotExist(t *testing.T) {
	t.Parallel()
	c, _ := newPrivacyCast(t)
	const ghost = "01a26000-0000-7000-8000-00000000dead"
	project := toolJSON(t, c.h, c.owner, "project_create", `{"workspace_id":"workspace-default","name":"Storefront","prefix":"STO"}`)["id"].(string)
	doc := toolJSON(t, c.h, c.owner, "doc_create", `{"project_id":"`+project+`","title":"Pricing","body":"draft"}`)["id"].(string)
	ticket := toolJSON(t, c.h, c.owner, "ticket_create", `{"project_id":"`+project+`","title":"Ship pricing"}`)["id"].(string)
	docMessage := toolJSON(t, c.h, c.owner, "message_post", `{"doc_id":"`+doc+`","workspace_id":"workspace-default","body":"a comment"}`)
	ticketMessage := toolJSON(t, c.h, c.owner, "message_post", `{"ticket_id":"`+ticket+`","workspace_id":"workspace-default","body":"a note"}`)
	file := toolJSON(t, c.h, c.owner, "attachment_create", `{"doc_id":"`+doc+`","name":"a.txt","content":"eA=="}`)["id"].(string)
	thread := docMessage["conversation_id"].(string)

	for _, r := range []struct{ method, path, hidden, body string }{
		{http.MethodGet, "/api/chat/conversations/{id}/messages", thread, ""},
		{http.MethodPost, "/api/chat/conversations/{id}/messages", thread, `{"body":"hello"}`},
		{http.MethodPatch, "/api/chat/conversations/{id}", thread, `{"name":"mine"}`},
		{http.MethodDelete, "/api/chat/conversations/{id}", thread, ""},
		{http.MethodPost, "/api/chat/conversations/{id}/scheduled-messages", thread, `{"body":"later","send_at":"2030-01-01T10:00:00Z"}`},
		{http.MethodGet, "/api/chat/docs/{id}/comments", doc, ""},
		{http.MethodPost, "/api/chat/docs/{id}/thread", doc, `{"workspace_id":"workspace-default"}`},
		{http.MethodPatch, "/api/chat/messages/{id}", docMessage["id"].(string), `{"body":"edited"}`},
		{http.MethodDelete, "/api/chat/messages/{id}", docMessage["id"].(string), ""},
		{http.MethodPatch, "/api/chat/messages/{id}", ticketMessage["id"].(string), `{"body":"edited"}`},
		{http.MethodDelete, "/api/chat/messages/{id}", ticketMessage["id"].(string), ""},
		{http.MethodPut, "/api/chat/messages/{id}/reactions", docMessage["id"].(string), `{"emoji":"👍","reacted":true}`},
		{http.MethodGet, "/api/attachments/{id}", file, ""},
		{http.MethodDelete, "/api/attachments/{id}", file, ""},
	} {
		on := func(id string) int {
			return callAPI(t, c.h, r.method, strings.Replace(r.path, "{id}", id, 1), c.alice, r.body).Code
		}
		assert.Equal(t, on(ghost), on(r.hidden), "%s %s: the hidden one against one that does not exist", r.method, r.path)
	}
}
