package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/connectors"
	"github.com/otal-labs/nexul/internal/livekit"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/workspace"
)

// TestIntegration_LosingAThreadsReadEndsTheirPartInItsHuddle: a huddle on a ticket's or a doc's thread is open to whoever
// reads the ticket or doc, so each change that takes the read away without naming the thread's conversation leaves the
// reader out of the call at once, while the Owner, who still reads it, stays.
func TestIntegration_LosingAThreadsReadEndsTheirPartInItsHuddle(t *testing.T) {
	parallel(t)
	for name, tt := range map[string]struct {
		doc  bool
		lose func(t *testing.T, f *permFixture)
	}{
		"their role leaves the ticket's project": {lose: func(t *testing.T, f *permFixture) {
			grid, err := f.svc.accessSvc.Grid(as(uOwner), uOwner, "workspace-default")
			require.NoError(t, err)
			i := slices.IndexFunc(grid.Projects, func(p access.GridProject) bool { return p.ID == "project-general" })
			require.GreaterOrEqual(t, i, 0)
			roles := slices.DeleteFunc(slices.Clone(grid.Projects[i].RoleIDs), func(id string) bool { return id == "role-reader" })
			require.NoError(t, f.svc.accessSvc.SaveGrid(as(uOwner), uOwner, "workspace-default", access.GridSave{
				Projects: []access.GridProjectSave{{ProjectID: "project-general", RoleIDs: roles, UserIDs: grid.Projects[i].UserIDs}},
			}))
		}},
		"they leave the workspace": {lose: func(t *testing.T, f *permFixture) {
			require.NoError(t, f.svc.tenancySvc.RemoveMember(as(uOwner), uOwner, "workspace-default", uReader))
		}},
		"their account is disabled": {lose: func(t *testing.T, f *permFixture) {
			require.NoError(t, f.svc.authSvc.DisableAccount(as(uOwner), uOwner, uReader))
		}},
		"their role stops reading tickets": {lose: func(t *testing.T, f *permFixture) {
			_, err := f.svc.rolesSvc.Update(as(uOwner), "workspace-default", "role-reader", uOwner, "Reader", nil, grant("docs:read"), nil, nil)
			require.NoError(t, err)
		}},
		"they are given another role in its place": {lose: func(t *testing.T, f *permFixture) {
			require.NoError(t, f.svc.tenancySvc.SetMemberRoles(as(uOwner), uOwner, "workspace-default", uReader, "role-plain"))
		}},
		"the ticket moves to a project they are not in": {lose: func(t *testing.T, f *permFixture) {
			now := time.Now()
			require.NoError(t, f.store.Projects.Create(t.Context(), &workspace.Project{ID: "project-new", Name: "Vault", Prefix: "VLT", WorkspaceID: "workspace-default", CreatedAt: now, UpdatedAt: now}))
			require.NoError(t, f.svc.workspaceSvc.MoveTicket(as(uOwner), f.ticket.ID, "project-new"))
		}},
		"the doc moves into a folder denied to them": {doc: true, lose: func(t *testing.T, f *permFixture) {
			folder, err := f.svc.docsSvc.CreateFolder(as(uOwner), "project-general", "", "Board only")
			require.NoError(t, err)
			require.NoError(t, f.store.Access.Set(t.Context(), "folder", folder.ID, uReader, nil, grant("docs:read", "docs:thread")))
			_, err = f.svc.docsSvc.MoveToFolder(as(uOwner), f.doc, folder.ID)
			require.NoError(t, err)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			parallel(t)
			f := newPermFixture(t)
			removed := huddleRemovals(t, &f)
			thread, err := f.svc.chatSvc.GetOrCreateTicketThread(as(uOwner), "workspace-default", f.ticket.ID, uOwner)
			if tt.doc {
				// The reader's role reads docs but holds no thread on them; a rule on the project gives them one.
				require.NoError(t, f.store.Access.Set(t.Context(), "project", "project-general", uReader, grant("docs:read", "docs:thread"), nil))
				thread, err = f.svc.chatSvc.GetOrCreateDocThread(as(uOwner), "workspace-default", f.doc, uOwner)
			}
			require.NoError(t, err)
			for _, user := range []string{uOwner, uReader} {
				_, err := f.svc.voiceSvc.Join(onDevice(user), thread.ID, user)
				require.NoError(t, err, user)
			}
			assert.Empty(t, removed())

			tt.lose(t, &f)
			assert.Equal(t, []string{livekit.ListenerIdentity(uReader), uReader}, removed())
			assert.True(t, f.svc.voiceSvc.InCall(thread.ID), "the Owner still reads it and stays")
		})
	}
}

// TestIntegration_ACallNobodyCanOpenAnyMoreEnds: an archived workspace and a trashed doc open to nobody, the Owner included,
// so whoever stayed in the call could neither stop its notes nor leave themselves out of them.
func TestIntegration_ACallNobodyCanOpenAnyMoreEnds(t *testing.T) {
	parallel(t)
	for name, tt := range map[string]struct {
		call func(f archiveFixture) (*chat.Conversation, error)
		end  func(f archiveFixture) error
	}{
		"its workspace is archived": {
			func(f archiveFixture) (*chat.Conversation, error) {
				return f.svc.chatSvc.CreateVoiceChannel(as(uOwner), f.acme.ID, uOwner, "Standup")
			},
			func(f archiveFixture) error {
				_, err := f.svc.tenancySvc.Archive(as(uOwner), uOwner, f.acme.ID)
				return err
			},
		},
		"its doc goes to the trash": {
			func(f archiveFixture) (*chat.Conversation, error) {
				return f.svc.chatSvc.GetOrCreateDocThread(as(uOwner), wsDefault, f.doc, uOwner)
			},
			func(f archiveFixture) error { return f.svc.docsSvc.Delete(as(uOwner), f.doc) },
		},
	} {
		t.Run(name, func(t *testing.T) {
			parallel(t)
			f := newArchiveFixture(t)
			removed := huddleRemovals(t, &f.permFixture)
			require.NoError(t, f.store.Access.Set(t.Context(), "project", "project-general", uReader, grant("docs:read", "docs:thread"), nil))
			call, err := tt.call(f)
			require.NoError(t, err)
			for _, user := range []string{uOwner, uReader} {
				_, err := f.svc.voiceSvc.Join(onDevice(user), call.ID, user)
				require.NoError(t, err, user)
			}
			assert.Empty(t, removed())

			require.NoError(t, tt.end(f))
			assert.ElementsMatch(t, []string{livekit.ListenerIdentity(uOwner), livekit.ListenerIdentity(uReader), uOwner, uReader}, removed())
			assert.False(t, f.svc.voiceSvc.InCall(call.ID))
		})
	}
}

// huddleRemovals points voice at a LiveKit stand-in and returns a delivery of the outbox through the access sweep, as the
// relay and RunSweeps would, answering who was disconnected.
func huddleRemovals(t *testing.T, f *permFixture) func() []string {
	t.Helper()
	var disconnected []string
	lk := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Room, Identity string }
		_ = json.NewDecoder(r.Body).Decode(&body) //nolint:errcheck // a bad request fails the test's checks on what the fake received
		if strings.HasSuffix(r.URL.Path, "/RemoveParticipant") {
			disconnected = append(disconnected, body.Identity)
		}
		_, _ = w.Write([]byte(`{}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	}))
	t.Cleanup(lk.Close)
	require.NoError(t, f.store.Connectors.SaveCredentials(t.Context(), connectors.Credentials{ConnectorID: "livekit",
		ManualFields: map[string]string{"ws_url": lk.URL, "api_key": "key1", "api_secret": "secret1"}}))
	sweep := voiceAccessSweepHandler(f.svc.voiceSvc, f.svc.voiceSweeps)
	return func() []string {
		disconnected = nil
		entries, err := f.store.Outbox.Unpublished(t.Context(), 500)
		require.NoError(t, err)
		for _, e := range entries {
			if slices.Contains(voiceAccessTopics, e.Topic) {
				require.NoError(t, sweep(context.Background(), eventbus.Event{ID: e.ID, Topic: e.Topic, Payload: e.Payload}))
			}
			require.NoError(t, f.store.Outbox.MarkPublished(t.Context(), e.ID))
		}
		require.NoError(t, f.svc.voiceSvc.FlushSweeps(t.Context()))
		slices.Sort(disconnected)
		return disconnected
	}
}
