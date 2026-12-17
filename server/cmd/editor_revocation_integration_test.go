package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/require"
)

// TestDocEditorSocket_EndsWhenItsSessionIsSignedOut: a doc's collaborative editor is a socket like the live feed, and
// the next request of a signed-out session answers 401, so its open editor ends too instead of taking and sending edits.
func TestDocEditorSocket_EndsWhenItsSessionIsSignedOut(t *testing.T) {
	t.Parallel()
	c, _ := newPrivacyCast(t)
	srv := httptest.NewServer(c.h)
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	session, err := c.svc.authSvc.CreateSession(ctx, "u-bob")
	require.NoError(t, err)
	project := toolJSON(t, c.h, c.owner, "project_create", `{"workspace_id":"workspace-default","name":"Storefront","prefix":"STO"}`)["id"].(string)
	doc := toolJSON(t, c.h, c.owner, "doc_create", `{"project_id":"`+project+`","title":"Pricing","body":"draft"}`)["id"].(string)
	conn, _, err := websocket.Dial(ctx, "ws"+srv.URL[len("http"):]+"/ws/collab/"+doc+"?mode=edit&token="+session, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.CloseNow() }) //nolint:errcheck // a close error says nothing about what the test checks

	require.Equal(t, http.StatusNoContent, callAPI(t, c.h, http.MethodDelete, "/api/auth/sessions/current", session, "").Code)
	for {
		if _, _, err = conn.Read(ctx); err != nil {
			break
		}
	}
	require.NoError(t, ctx.Err(), "the signed-out session's editor was still open when the wait ran out")
}
