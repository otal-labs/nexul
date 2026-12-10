package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/connectors"
	"github.com/otal-labs/nexul/internal/livekit"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// TestIntegration_LosingATicketsProjectEndsTheirPartInItsThreadsHuddle: a huddle on a ticket's thread is open to whoever
// reads the ticket, so a role taken out of the ticket's project, or a member taken out of the workspace, leaves the
// call at once, though neither names the thread's conversation; whoever still reads it stays.
func TestIntegration_LosingATicketsProjectEndsTheirPartInItsThreadsHuddle(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	s := f.svc
	var disconnected []string
	lk := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Room, Identity string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		if strings.HasSuffix(r.URL.Path, "/RemoveParticipant") {
			disconnected = append(disconnected, body.Identity)
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(lk.Close)
	require.NoError(t, f.store.Connectors.SaveCredentials(t.Context(), connectors.Credentials{ConnectorID: "livekit",
		ManualFields: map[string]string{"ws_url": lk.URL, "api_key": "key1", "api_secret": "secret1"}}))
	sweep := voiceAccessSweepHandler(s.voiceSvc)
	deliver := func() []string {
		disconnected = nil
		entries, err := f.store.Outbox.Unpublished(t.Context(), 500)
		require.NoError(t, err)
		for _, e := range entries {
			if slices.Contains(voiceAccessTopics, e.Topic) {
				require.NoError(t, sweep(t.Context(), eventbus.Event{ID: e.ID, Topic: e.Topic, Payload: e.Payload}))
			}
			require.NoError(t, f.store.Outbox.MarkPublished(t.Context(), e.ID))
		}
		slices.Sort(disconnected)
		return disconnected
	}
	thread, err := s.chatSvc.GetOrCreateTicketThread(as(uOwner), "workspace-default", f.ticket.ID, uOwner)
	require.NoError(t, err)
	for _, user := range []string{uOwner, uWriter, uReader} {
		_, err := s.voiceSvc.Join(onDevice(user), thread.ID, user)
		require.NoError(t, err, user)
	}
	deliver()

	grid, err := s.accessSvc.Grid(as(uOwner), uOwner, "workspace-default")
	require.NoError(t, err)
	i := slices.IndexFunc(grid.Projects, func(p access.GridProject) bool { return p.ID == "project-general" })
	require.GreaterOrEqual(t, i, 0)
	roles := slices.DeleteFunc(slices.Clone(grid.Projects[i].RoleIDs), func(id string) bool { return id == "role-reader" })
	require.NoError(t, s.accessSvc.SaveGrid(as(uOwner), uOwner, "workspace-default", access.GridSave{
		Projects: []access.GridProjectSave{{ProjectID: "project-general", RoleIDs: roles, UserIDs: grid.Projects[i].UserIDs}},
	}))
	assert.Equal(t, []string{livekit.ListenerIdentity(uReader), uReader}, deliver(), "their role left the ticket's project")

	require.NoError(t, s.tenancySvc.RemoveMember(as(uOwner), uOwner, "workspace-default", uWriter))
	assert.Equal(t, []string{livekit.ListenerIdentity(uWriter), uWriter}, deliver(), "taken out of the workspace")
	assert.True(t, s.voiceSvc.InCall(thread.ID), "the Owner still reads it and stays")
}
