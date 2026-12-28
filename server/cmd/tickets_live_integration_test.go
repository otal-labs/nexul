package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/collab"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/opensocket/opensockettest"
)

// TestIntegration_LiveTicket edits one ticket's title and body live through the wired tickets hub.
func TestIntegration_LiveTicket(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	s := f.svc
	ticketID := f.ticket.ID
	mux := http.NewServeMux()
	mux.Handle("GET /ws/collab/tickets/{id}", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.ticketsHub.ServeHTTP(w, r.WithContext(identity.WithActor(r.Context(), identity.Actor{ID: r.URL.Query().Get("as")})))
	}))
	srv := httptest.NewServer(opensockettest.Hold(mux))
	t.Cleanup(srv.Close)
	stored := func() (string, string) {
		got, err := s.ticketsSvc.Get(as(uWriter), ticketID)
		require.NoError(t, err)
		return got.Title, got.Body
	}
	title, _ := stored()

	t.Run("a reader joins to view only and an outsider not at all", func(t *testing.T) {
		assert.Equal(t, http.StatusForbidden, dialTicketStatus(t, srv, ticketID, uReader, "edit"))
		assert.Equal(t, http.StatusForbidden, dialTicketStatus(t, srv, ticketID, uOutsider, "view"))
		viewer := dialTicket(t, srv, ticketID, uReader, "view")
		assert.Equal(t, "init", readCollab(t, viewer).Type)
	})

	editor := dialTicket(t, srv, ticketID, uWriter, "edit")
	init := readCollab(t, editor)
	require.Equal(t, "seed", readCollab(t, editor).Type, "the first editor loads the body into the empty room")
	sendCollab(t, editor, collab.ClientMsg{Type: "hello", ClientID: 7})
	sendCollab(t, editor, collab.ClientMsg{Type: "update", Update: "c2VlZA=="})

	t.Run("a commit without a title writes the body and keeps the title", func(t *testing.T) {
		sendCollab(t, editor, collab.ClientMsg{Type: "commit", Update: "c25hcA==", BaseSeq: init.Seq, Body: paragraphBody("typed live")})
		assert.Eventually(t, func() bool { _, body := stored(); return body == paragraphBody("typed live") }, loopWait, 20*time.Millisecond)
		got, _ := stored()
		assert.Equal(t, title, got)
	})

	t.Run("the renaming client's commit carries the title", func(t *testing.T) {
		sendCollab(t, editor, collab.ClientMsg{Type: "commit", Update: "cmVuYW1l", BaseSeq: init.Seq, Title: "Renamed live", Body: paragraphBody("typed live")})
		assert.Eventually(t, func() bool { got, _ := stored(); return got == "Renamed live" }, loopWait, 20*time.Millisecond)
	})

	t.Run("a body written from outside resets the room and drops the stale commit", func(t *testing.T) {
		viewer := dialTicket(t, srv, ticketID, uReader, "view")
		require.Equal(t, "init", readCollab(t, viewer).Type)
		_, err := s.ticketsSvc.UpdateTicket(as(uWriter), ticketID, "Renamed live", paragraphBody("from an agent"))
		require.NoError(t, err)
		for frame := readCollab(t, editor); frame.Type != "reset"; frame = readCollab(t, editor) {
		}
		for frame := readCollab(t, viewer); frame.Type != "reset"; frame = readCollab(t, viewer) {
		}
		sendCollab(t, editor, collab.ClientMsg{Type: "commit", Update: "c3RhbGU=", BaseSeq: init.Seq, Body: paragraphBody("stale edit")})
		// The editor's frames are handled in order, so its presence relay proves the stale commit was handled first.
		sendCollab(t, editor, collab.ClientMsg{Type: "presence", ClientID: 7, Payload: "cA=="})
		var seen []string
		for frame := readCollab(t, viewer); frame.Type != "presence"; frame = readCollab(t, viewer) {
			seen = append(seen, frame.Type)
		}
		assert.Empty(t, seen, "the viewer never hears a relay of the stale commit")
		_, body := stored()
		assert.Equal(t, paragraphBody("from an agent"), body)
	})
}

func ticketRoomURL(srv *httptest.Server, ticketID, user, mode string) string {
	return srv.URL + "/ws/collab/tickets/" + ticketID + "?mode=" + mode + "&as=" + user
}

func dialTicket(t *testing.T, srv *httptest.Server, ticketID, user, mode string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, ticketRoomURL(srv, ticketID, user, mode), nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close(websocket.StatusNormalClosure, "") }) //nolint:errcheck // a close error says nothing about what the test checks
	return conn
}

func dialTicketStatus(t *testing.T, srv *httptest.Server, ticketID, user, mode string) int {
	t.Helper()
	_, resp, err := websocket.Dial(t.Context(), ticketRoomURL(srv, ticketID, user, mode), nil)
	require.Error(t, err)
	require.NotNil(t, resp)
	_ = resp.Body.Close() //nolint:errcheck // a close error says nothing about what the test checks
	return resp.StatusCode
}
