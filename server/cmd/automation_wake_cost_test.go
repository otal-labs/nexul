package main

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/automations"
	"github.com/otal-labs/nexul/internal/tickets"
)

// Every workspace has automations connected all the time, and an event none of them follows once had each read its place and
// the log. An event wakes the ones that follow it, at once and not with the fallback read minutes later, and no others.
func TestAutomations_AnEventReachesTheOneThatFollowsItAndLeavesTheOthersAsleep(t *testing.T) {
	t.Parallel()
	db, st := countedDB(t)
	h, store, svc := routerOver(t, db)
	owner, token := signedInOwner(t, store, svc)
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithTimeout(t.Context(), loopWait)
	defer cancel()
	connect := func(name, topic string) *websocket.Conn {
		made, dialToken, err := svc.automationsSvc.Create(as(owner), owner, wsDefault, name, []string{"tickets:read"})
		require.NoError(t, err)
		_, err = svc.automationsSvc.SetEnabled(as(owner), owner, made.ID, true)
		require.NoError(t, err)
		conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/ws/automations?token="+dialToken, nil)
		require.NoError(t, err)
		t.Cleanup(func() { _ = conn.CloseNow() }) //nolint:errcheck // a close error says nothing about what the test checks
		require.NoError(t, wsjson.Write(ctx, conn, automations.Frame{Type: automations.FrameAnnounce, Name: name, Subscriptions: []string{topic}}))
		var hello automations.Frame
		require.NoError(t, wsjson.Read(ctx, conn, &hello))
		return conn
	}
	const others, created = 5, 10
	for i := range others {
		connect(fmt.Sprintf("Quiet %d", i), tickets.TopicDeleted)
	}
	follower := connect("Follower", tickets.TopicCreated)
	createAndHear := func() {
		id := toolJSON(t, h, token, "ticket_create", `{"project_id":"project-general","title":"Export hangs"}`)["id"].(string)
		var ev automations.Frame
		require.NoError(t, wsjson.Read(ctx, follower, &ev), "an event it follows")
		require.Equal(t, tickets.TopicCreated, ev.Topic)
		require.Contains(t, string(ev.Payload), id)
		require.NoError(t, wsjson.Write(ctx, follower, automations.Frame{Type: automations.FrameRunStarted, RunID: ev.RunID}))
		require.NoError(t, wsjson.Write(ctx, follower, automations.Frame{Type: automations.FrameRunFinished, RunID: ev.RunID, Outcome: automations.OutcomeSuccess}))
	}
	createAndHear() // by then everyone has read the log once

	st.Reset()
	for range created {
		createAndHear()
	}

	passes := 0
	for _, text := range st.Texts() {
		if strings.Contains(text, "-- name: GetAutomationCursor ") {
			passes++
		}
	}
	assert.GreaterOrEqual(t, passes, created-1, "the follower's own")
	assert.LessOrEqual(t, passes, 2*created+others, "the others read nothing for %d events they don't follow", created)
	t.Logf("%d passes for %d events", passes, created)
}
