package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/attachments"
	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/connectors"
	"github.com/otal-labs/nexul/internal/livekit"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

// TestIntegration_PrivateChannel walks every read of a private channel through the wired services: its members and
// the Owner read it, and to anyone else it is not found, in lists, messages, files, the voice call, and live frames.
func TestIntegration_PrivateChannel(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	s := f.svc
	room, err := s.chatSvc.CreatePrivateChannel(as(uWriter), "workspace-default", uWriter, "leads", chat.KindChannel, []string{uReader})
	require.NoError(t, err)
	call, err := s.chatSvc.CreatePrivateChannel(as(uWriter), "workspace-default", uWriter, "leads-call", chat.KindVoiceChannel, []string{uReader})
	require.NoError(t, err)
	file, err := s.attachmentsSvc.Upload(as(uWriter), attachments.Owner{ConversationID: room.ID}, "plan.png", []byte("\x89PNG\r\n\x1a\n"))
	require.NoError(t, err)
	frame, err := json.Marshal(chat.MessageCreatedEvent{Message: chat.Message{ConversationID: room.ID, Body: "hi"}})
	require.NoError(t, err)
	audience := liveAudience{access: s.accessSvc, tickets: s.ticketsSvc, chat: s.chatSvc, deploy: s.deploySvc}

	reads := map[string]string{uWriter: ok, uReader: ok, uOwner: ok, uPlain: notFound, uOutsider: notFound}
	lists := map[string]string{uWriter: ok, uReader: ok, uOwner: ok, uPlain: hidden, uOutsider: notFound}
	// A reader's join passes the read and stops at the LiveKit connector this instance has not configured.
	joins := map[string]string{uWriter: invalid, uReader: invalid, uOwner: invalid, uPlain: notFound, uOutsider: notFound}
	cases := []struct {
		name string
		call func(ctx context.Context, user string) error
		want map[string]string
	}{
		{"list", func(ctx context.Context, user string) error {
			cs, err := s.chatSvc.ListConversations(ctx, "workspace-default", user)
			return contains(cs, err, func(c *chat.Conversation) bool { return c.ID == room.ID })
		}, lists},
		{"messages", func(ctx context.Context, user string) error {
			_, err := s.chatSvc.ListMessages(ctx, room.ID, user, 50)
			return err
		}, reads},
		{"message page", func(ctx context.Context, user string) error {
			_, _, err := s.chatSvc.PageMessages(ctx, room.ID, user, paging.Window{})
			return err
		}, reads},
		{"post", func(ctx context.Context, user string) error {
			_, err := s.chatSvc.PostMessage(ctx, room.ID, user, "hello")
			return err
		}, reads},
		{"attachment", func(ctx context.Context, _ string) error {
			_, err := s.attachmentsSvc.Get(ctx, file.ID)
			return err
		}, reads},
		{"voice join", func(ctx context.Context, user string) error {
			_, err := s.voiceSvc.Join(ctx, call.ID, user)
			return err
		}, joins},
		{"voice listen", func(ctx context.Context, user string) error {
			_, err := s.voiceSvc.Listen(ctx, call.ID, user)
			return err
		}, joins},
		{"live frame", func(ctx context.Context, _ string) error {
			if !audience.allows(ctx, chat.TopicMessageCreated, json.RawMessage(frame)) {
				return errHidden
			}
			return nil
		}, map[string]string{uWriter: ok, uReader: ok, uOwner: ok, uPlain: hidden, uOutsider: hidden}},
	}
	for _, tc := range cases {
		for user, want := range tc.want {
			assert.Equal(t, want, outcome(tc.call(as(user), user)), "%s as %s", tc.name, user)
		}
	}

	deleted, err := s.chatSvc.DeleteChannel(as(uOwner), room.ID)
	require.NoError(t, err)
	raw, err := json.Marshal(chat.ConversationDeletedEvent{ConversationID: deleted.ID, WorkspaceID: deleted.WorkspaceID, Kind: deleted.Kind, Name: deleted.Name, Private: true, MemberIDs: deleted.ParticipantIDs})
	require.NoError(t, err)
	for user, want := range map[string]bool{uWriter: true, uReader: true, uOwner: true, uPlain: false, uOutsider: false} {
		assert.Equal(t, want, audience.allows(as(user), chat.TopicConversationDeleted, json.RawMessage(raw)), "deleted as %s", user)
	}
}

// TestIntegration_SwitchingPrivateReachesEveryOpenSidebar: the switch's frame reaches the people it removed, whose
// sidebars drop the channel, and switching back reaches everyone, with the history readable again.
func TestIntegration_SwitchingPrivateReachesEveryOpenSidebar(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	s := f.svc
	audience := liveAudience{access: s.accessSvc, tickets: s.ticketsSvc, chat: s.chatSvc, deploy: s.deploySvc}
	_, err := s.chatSvc.PostMessage(as(uPlain), f.channel.ID, uPlain, "said in public")
	require.NoError(t, err)
	reaches := func(c *chat.Conversation, removed []string, user string) bool {
		raw, err := json.Marshal(chat.ConversationMembersChangedEvent{ConversationID: c.ID, WorkspaceID: c.WorkspaceID, Private: c.Private, RemovedUserIDs: removed})
		require.NoError(t, err)
		return audience.allows(as(user), chat.TopicConversationMembersChanged, json.RawMessage(raw))
	}

	private, err := s.chatSvc.SetChannelPrivate(as(uWriter), f.channel.ID, true, []string{uReader})
	require.NoError(t, err)
	removed := []string{uOwner, uPlain}
	for user, want := range map[string]bool{uWriter: true, uReader: true, uOwner: true, uPlain: true, uOutsider: false} {
		assert.Equal(t, want, reaches(private, removed, user), "private as %s", user)
	}
	_, err = s.chatSvc.ListMessages(as(uPlain), f.channel.ID, uPlain, 50)
	require.ErrorIs(t, err, apperrs.ErrNotFound)

	public, err := s.chatSvc.SetChannelPrivate(as(uWriter), f.channel.ID, false, nil)
	require.NoError(t, err)
	for user, want := range map[string]bool{uPlain: true, uOverwrite: true, uOutsider: false} {
		assert.Equal(t, want, reaches(public, nil, user), "public as %s", user)
	}
	history, err := s.chatSvc.ListMessages(as(uPlain), f.channel.ID, uPlain, 50)
	require.NoError(t, err)
	require.Len(t, history, 1)
}

// TestIntegration_RemovalFromPrivateVoiceChannelEndsTheirCall delivers the real membership events as the relay would:
// whoever loses the call is disconnected and cannot rejoin, and the Owner, who reads every private channel, stays.
func TestIntegration_RemovalFromPrivateVoiceChannelEndsTheirCall(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	s := f.svc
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
	handle := voiceCallRemoveHandler(s.voiceSvc)
	deliver := func() []string {
		disconnected = nil
		entries, err := f.store.Outbox.Unpublished(t.Context(), 500)
		require.NoError(t, err)
		for _, e := range entries {
			if e.Topic == chat.TopicConversationMembersChanged {
				require.NoError(t, handle(t.Context(), eventbus.Event{ID: e.ID, Topic: e.Topic, Payload: e.Payload}))
			}
			require.NoError(t, f.store.Outbox.MarkPublished(t.Context(), e.ID))
		}
		slices.Sort(disconnected)
		return disconnected
	}

	call, err := s.chatSvc.CreatePrivateChannel(as(uWriter), "workspace-default", uWriter, "leads-call", chat.KindVoiceChannel, []string{uReader, uPlain, uOwner})
	require.NoError(t, err)
	deliver()
	_, err = s.chatSvc.RemoveChannelMembers(as(uWriter), call.ID, []string{uPlain})
	require.NoError(t, err)
	assert.Equal(t, []string{livekit.ListenerIdentity(uPlain), uPlain}, deliver(), "removed by someone else, with their lobby listener")
	_, err = s.chatSvc.RemoveChannelMembers(as(uReader), call.ID, []string{uReader})
	require.NoError(t, err)
	assert.Equal(t, []string{livekit.ListenerIdentity(uReader), uReader}, deliver(), "left")
	_, err = s.chatSvc.RemoveChannelMembers(as(uOwner), call.ID, []string{uOwner})
	require.NoError(t, err)
	assert.Empty(t, deliver(), "the Owner left but still reads it")
	for _, user := range []string{uPlain, uReader} {
		_, err = s.voiceSvc.Join(as(user), call.ID, user)
		require.ErrorIs(t, err, apperrs.ErrNotFound, "%s rejoins", user)
	}

	standup, err := s.chatSvc.CreateVoiceChannel(as(uWriter), "workspace-default", uWriter, "standup")
	require.NoError(t, err)
	deliver()
	_, err = s.chatSvc.SetChannelPrivate(as(uWriter), standup.ID, true, []string{uReader})
	require.NoError(t, err)
	got := deliver()
	assert.NotContains(t, got, uOwner, "switched private without the Owner")
	assert.Contains(t, got, uPlain, "switched private without them")
	assert.NotContains(t, got, uReader, "kept")
}

// TestIntegration_ChannelRules: a role's Deny hides a channel from its holders everywhere, but not from the Owner.
func TestIntegration_ChannelRules(t *testing.T) {
	parallel(t)
	db := migrated.DB(t)
	svc, store := wiredOver(t, db)
	f := seedPermFixture(t, db, svc, store)
	s := f.svc
	call, err := s.chatSvc.CreateVoiceChannel(as(uWriter), wsDefault, uWriter, "standup")
	require.NoError(t, err)
	room, err := s.chatSvc.CreatePrivateChannel(as(uWriter), wsDefault, uWriter, "leads", chat.KindChannel, []string{uPlain, uOverwrite, uReader})
	require.NoError(t, err)
	for _, id := range []string{f.channel.ID, room.ID} {
		_, err = s.chatSvc.PostMessage(as(uWriter), id, uWriter, "hello")
		require.NoError(t, err)
	}
	_, err = db.Exec(`INSERT INTO permission_overwrites (resource_type, resource_id, target, role_id, user_id, allow, deny, created_at, updated_at)
SELECT 'channel', c.id, 'role', r.id, NULL, '[]', '["channels:read"]', 1, 1 FROM conversations c, roles r
WHERE c.id IN (?, ?, ?) AND r.id IN ('role-plain', 'role-owner')
UNION ALL SELECT 'channel', c.id, 'person', NULL, ?, '["channels:read"]', '[]', 1, 1 FROM conversations c WHERE c.id IN (?, ?, ?)`,
		f.channel.ID, call.ID, room.ID, uOverwrite, f.channel.ID, call.ID, room.ID)
	require.NoError(t, err)
	frame := func(id string) json.RawMessage {
		raw, err := json.Marshal(chat.MessageCreatedEvent{Message: chat.Message{ConversationID: id, Body: "hi"}})
		require.NoError(t, err)
		return raw
	}
	audience := liveAudience{access: s.accessSvc, tickets: s.ticketsSvc, chat: s.chatSvc, deploy: s.deploySvc}
	conversationList := tool(t, chat.MCPTools(s.chatSvc), "conversation_list")

	lists := map[string]string{uOwner: ok, uReader: ok, uOverwrite: ok, uPlain: hidden}
	reads := map[string]string{uOwner: ok, uReader: ok, uOverwrite: ok, uPlain: notFound}
	cases := []struct {
		name string
		call func(ctx context.Context, user, id string) error
		want map[string]string
	}{
		{"list", func(ctx context.Context, user, id string) error {
			cs, err := s.chatSvc.ListConversations(ctx, wsDefault, user)
			return contains(cs, err, func(c *chat.Conversation) bool { return c.ID == id })
		}, lists},
		{"unread counts", func(ctx context.Context, user, id string) error {
			counts, err := s.chatSvc.UnreadCounts(ctx, wsDefault, user)
			return present(counts, err, id)
		}, lists},
		{"conversation_list", func(ctx context.Context, _, id string) error {
			out, err := conversationList.Call(ctx, json.RawMessage(`{"workspace_id":"`+wsDefault+`"}`))
			if err != nil {
				return err
			}
			raw, err := json.Marshal(out)
			require.NoError(t, err)
			if !strings.Contains(string(raw), id) {
				return errHidden
			}
			return nil
		}, lists},
		{"messages", func(ctx context.Context, user, id string) error {
			_, err := s.chatSvc.ListMessages(ctx, id, user, 50)
			return err
		}, reads},
		{"live frame", func(ctx context.Context, _, id string) error {
			if !audience.allows(ctx, chat.TopicMessageCreated, frame(id)) {
				return errHidden
			}
			return nil
		}, lists},
	}
	for _, id := range []string{f.channel.ID, room.ID} {
		for _, tc := range cases {
			for user, want := range tc.want {
				assert.Equal(t, want, outcome(tc.call(as(user), user, id)), "%s of %s as %s", tc.name, id, user)
			}
		}
	}
	// A reader's join passes the read and stops at the LiveKit connector this instance has not configured.
	for user, want := range map[string]string{uOwner: invalid, uReader: invalid, uOverwrite: invalid, uPlain: notFound} {
		_, err := s.voiceSvc.Join(as(user), call.ID, user)
		assert.Equal(t, want, outcome(err), "voice join as %s", user)
	}
}
