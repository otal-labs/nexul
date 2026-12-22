package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/automations"
)

// TestAutomationHeld_ItsRunPlayOnAGatedCallsEventQueuesAHeldRun: a gated token files a ticket, an automation hears of it
// and calls runPlay, and the run it queues asks before what that token asks before (ADR 0236). The same automation's run
// on a person's own ticket asks before nothing.
func TestAutomationHeld_ItsRunPlayOnAGatedCallsEventQueuesAHeldRun(t *testing.T) {
	t.Parallel()
	c := newSharingCast(t)
	session, project, _ := gatedAlice(t, c, "ticket_delete")
	created, token, err := c.svc.automationsSvc.Create(as("u-alice"), "u-alice", "workspace-default", "Starts a fix", []string{"tickets:read", "plays:run"})
	require.NoError(t, err)
	_, err = c.svc.automationsSvc.SetEnabled(as("u-alice"), "u-alice", created.ID, true)
	require.NoError(t, err)

	srv := httptest.NewServer(c.h)
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/ws/automations?token="+token, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.CloseNow() }) //nolint:errcheck // a close error says nothing about what the test checks
	require.NoError(t, wsjson.Write(ctx, conn, automations.Frame{Type: automations.FrameAnnounce, Name: "Starts a fix", Subscriptions: []string{"ticket.created"}}))
	next := func() automations.Frame {
		for {
			var f automations.Frame
			require.NoError(t, wsjson.Read(ctx, conn, &f))
			if f.Type != automations.FramePing {
				return f
			}
		}
	}
	require.Equal(t, automations.FrameHello, next().Type)

	// react answers the ticket's event with runPlay and returns what the queued run is held to.
	react := func(ticketID string) string {
		ev := next()
		require.Equal(t, automations.FrameEvent, ev.Type)
		require.Contains(t, string(ev.Payload), ticketID)
		body, err := json.Marshal(map[string]string{"play": "Fix with AI", "ticket_id": ticketID})
		require.NoError(t, err)
		rec := callAPI(t, c.h, http.MethodPost, "/api/plays/queue", token, string(body))
		require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
		require.NoError(t, wsjson.Write(ctx, conn, automations.Frame{Type: automations.FrameRunFinished, RunID: ev.RunID, Outcome: automations.OutcomeSuccess}))
		var held string
		require.NoError(t, c.db.QueryRowContext(ctx, `SELECT held_to FROM play_queue WHERE target_id = ? AND automation_id = ?`, ticketID, created.ID).Scan(&held))
		return held
	}
	byAgent := toolJSON(t, c.h, c.alice, "ticket_create", `{"project_id":"`+project+`","title":"Filed by a gated agent"}`)["id"].(string)
	assert.Equal(t, "ticket_delete", react(byAgent))

	rec := callAPI(t, c.h, http.MethodPost, "/api/tickets", session, `{"project_id":"`+project+`","title":"Filed by alice"}`)
	require.Less(t, rec.Code, 300, rec.Body.String())
	assert.Empty(t, react(decodeBody[struct {
		ID string `json:"id"`
	}](t, rec).ID))
}
