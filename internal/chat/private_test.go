package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// refuseGate passes everyone except the actions it lists per user, which are forbidden; the server's own calls pass.
type refuseGate map[string][]permissions.Action

func (g refuseGate) Require(ctx context.Context, _ string, action permissions.Action) error {
	if slices.Contains(g[identity.ActorID(ctx)], action) {
		return apperrs.ErrForbidden
	}
	return nil
}

// fakeMembers is a workspace's member ids.
type fakeMembers []string

func (m fakeMembers) IsMember(_ context.Context, userID, _ string) (bool, error) {
	return slices.Contains(m, userID), nil
}

func (m fakeMembers) MemberIDs(context.Context, string) ([]string, error) {
	return slices.Clone(m), nil
}

type fakeStanding struct {
	owners []string
	// denied is the channels a rule denies each person, and failRules fails every rule read.
	denied    map[string][]string
	failRules error
	// mute is the channels each person may not post in.
	mute map[string][]string
}

func (f fakeStanding) ChannelPost(_ context.Context, userID, _, channelID string) error {
	if slices.Contains(f.mute[userID], channelID) {
		return fmt.Errorf("%w: channels:post required (Denied on channel #%s for %s)", apperrs.ErrForbidden, channelID, userID)
	}
	return nil
}

func (f fakeStanding) ChannelsDenied(_ context.Context, userID, _ string, channelIDs []string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, id := range channelIDs {
		if slices.Contains(f.denied[userID], id) {
			out[id] = true
		}
	}
	return out, f.failRules
}

func (f fakeStanding) IsOwner(_ context.Context, userID, _ string) (bool, error) {
	return slices.Contains(f.owners, userID), nil
}

// fakeThreads refuses the tickets and projects it lists as not found, the way a hidden project reads; the server's
// own calls pass.
type fakeThreads struct {
	hiddenTickets, hiddenProjects []string
}

func (f fakeThreads) RequireTicket(ctx context.Context, ticketID string, _ permissions.Action) error {
	if identity.ActorID(ctx) != "" && slices.Contains(f.hiddenTickets, ticketID) {
		return apperrs.ErrNotFound
	}
	return nil
}

func (f fakeThreads) RequireTickets(ctx context.Context, ticketIDs []string, action permissions.Action) (map[string]bool, error) {
	out := map[string]bool{}
	for _, id := range ticketIDs {
		if f.RequireTicket(ctx, id, action) == nil {
			out[id] = true
		}
	}
	return out, nil
}

func (f fakeThreads) TicketProjects(context.Context, permissions.Action) ([]string, bool, error) {
	return nil, true, nil
}

func (f fakeThreads) RequireProject(ctx context.Context, projectID string, _ permissions.Action) error {
	if identity.ActorID(ctx) != "" && slices.Contains(f.hiddenProjects, projectID) {
		return apperrs.ErrNotFound
	}
	return nil
}

// privateFixture is workspace w-1 with members u-1 to u-3 and the Owner; u-2 and u-3 lack channels:write. #eng is
// public, and #secret is private to u-1 and u-2.
type privateFixture struct {
	repo        *fakeRepo
	s           *Service
	eng, secret *Conversation
}

func newPrivateFixture(t *testing.T) privateFixture {
	t.Helper()
	repo := newFakeRepo()
	s := newTestService(repo)
	s.SetGate(refuseGate{"u-2": {permissions.ChannelsWrite}, "u-3": {permissions.ChannelsWrite}})
	s.SetMembership(fakeMembers{"u-1", "u-2", "u-3", "u-owner"})
	s.SetStanding(fakeStanding{owners: []string{"u-owner"}})
	eng, err := s.CreateChannel(as("u-1"), "w-1", "u-1", "eng")
	require.NoError(t, err)
	secret, err := s.CreatePrivateChannel(as("u-1"), "w-1", "u-1", "secret", KindChannel, []string{"u-2"})
	require.NoError(t, err)
	return privateFixture{repo: repo, s: s, eng: eng, secret: secret}
}

// speak puts a message of someone who left into both channels, so everyone who sees one has something unread in it.
func (f privateFixture) speak(t *testing.T) {
	t.Helper()
	for _, c := range []*Conversation{f.eng, f.secret} {
		require.NoError(t, f.repo.CreateMessage(t.Context(), &Message{ID: "m-" + c.ID, ConversationID: c.ID, AuthorID: "u-left", Body: "hi", CreatedAt: fixedNow.Add(time.Minute)}))
	}
}

func (f privateFixture) membersChanged(t *testing.T) []ConversationMembersChangedEvent {
	t.Helper()
	var out []ConversationMembersChangedEvent
	for _, e := range f.repo.eventsFor(TopicConversationMembersChanged) {
		out = append(out, e.Payload.(ConversationMembersChangedEvent))
	}
	return out
}

func listedIDs(t *testing.T, s *Service, userID string) []string {
	t.Helper()
	cs, err := s.ListConversations(as(userID), "w-1", userID)
	require.NoError(t, err)
	var out []string
	for _, c := range cs {
		out = append(out, c.ID)
	}
	return out
}

func TestSetChannelPrivate_Refusals(t *testing.T) {
	f := newPrivateFixture(t)
	require.NoError(t, f.s.EnsureGeneralChannel(context.Background(), "w-1", "u-1"))
	general, err := f.repo.GetChannelByName(context.Background(), "w-1", GeneralChannelName)
	require.NoError(t, err)
	dm, err := f.s.CreateDM(as("u-1"), "w-1", "u-1", []string{"u-3"})
	require.NoError(t, err)
	thread, err := f.s.GetOrCreateTicketThread(as("u-1"), "w-1", "ticket-1", "u-1")
	require.NoError(t, err)
	tests := []struct {
		name    string
		actor   string
		id      string
		private bool
		keep    []string
		wantErr error
	}{
		{"#general cannot go private", "u-1", general.ID, true, nil, apperrs.ErrInvalid},
		{"#general refuses even a switch to public", "u-1", general.ID, false, nil, apperrs.ErrInvalid},
		{"a DM is not a channel", "u-1", dm.ID, true, nil, apperrs.ErrInvalid},
		{"a ticket thread is not a channel", "u-1", thread.ID, true, nil, apperrs.ErrInvalid},
		{"a private channel the caller is not in reads as not found", "u-3", f.secret.ID, false, nil, apperrs.ErrNotFound},
		{"without channels:write", "u-3", f.eng.ID, true, nil, apperrs.ErrForbidden},
		{"keeping someone outside the workspace", "u-1", f.eng.ID, true, []string{"u-9"}, apperrs.ErrNotFound},
		{"a member of a private channel without channels:write never makes it public", "u-2", f.secret.ID, false, nil, apperrs.ErrForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := f.s.SetChannelPrivate(as(tt.actor), tt.id, tt.private, tt.keep)
			require.ErrorIs(t, err, tt.wantErr)
		})
	}
	assert.Len(t, f.membersChanged(t), 0, "a refused switch publishes nothing")

	t.Run("a storage failure is returned", func(t *testing.T) {
		f.repo.membersErr = errors.New("disk full")
		t.Cleanup(func() { f.repo.membersErr = nil })
		_, err := f.s.SetChannelPrivate(as("u-1"), f.eng.ID, true, nil)
		require.ErrorContains(t, err, "disk full")
	})
}

func TestSetChannelPrivate_SwitchesBothWays(t *testing.T) {
	f := newPrivateFixture(t)
	_, err := f.s.PostMessage(as("u-1"), f.eng.ID, "u-1", "before it went private")
	require.NoError(t, err)

	private, err := f.s.SetChannelPrivate(as("u-1"), f.eng.ID, true, []string{"u-2", " u-2 "})
	require.NoError(t, err)
	assert.True(t, private.Private)
	assert.Equal(t, []string{"u-1", "u-2"}, private.ParticipantIDs, "the switcher always stays")
	_, err = f.s.GetConversation(as("u-3"), f.eng.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound, "everyone else loses it at once")
	assert.NotContains(t, listedIDs(t, f.s, "u-3"), f.eng.ID)
	assert.Contains(t, listedIDs(t, f.s, "u-owner"), f.eng.ID, "the Owner sees every private channel")

	again, err := f.s.SetChannelPrivate(as("u-1"), f.eng.ID, true, []string{"u-3"})
	require.NoError(t, err)
	assert.Equal(t, []string{"u-1", "u-2"}, again.ParticipantIDs, "switching to what it already is changes nothing")

	_, err = f.s.SetChannelPrivate(as("u-2"), f.eng.ID, false, nil)
	require.ErrorIs(t, err, apperrs.ErrForbidden, "switching takes channels:write")
	public, err := f.s.SetChannelPrivate(as("u-1"), f.eng.ID, false, nil)
	require.NoError(t, err)
	assert.False(t, public.Private)
	assert.Empty(t, public.ParticipantIDs, "a public channel keeps no member list")
	history, err := f.s.ListMessages(as("u-3"), f.eng.ID, "u-3", 50)
	require.NoError(t, err)
	require.Len(t, history, 1, "going public opens the history to the workspace")

	events := f.membersChanged(t)
	require.Len(t, events, 2, "going private, then public; the no-op published nothing")
	assert.Equal(t, ConversationMembersChangedEvent{
		ConversationID: f.eng.ID, WorkspaceID: "w-1", Private: true,
		AddedUserIDs: []string{"u-1", "u-2"}, RemovedUserIDs: []string{"u-3", "u-owner"}, ActorID: "u-1", MembersOnly: true,
	}, events[0], "a switch to private names everyone who lost it as removed, and only for its members")
	assert.Equal(t, ConversationMembersChangedEvent{
		ConversationID: f.eng.ID, WorkspaceID: "w-1", Private: false, ActorID: "u-1",
	}, events[1])
}

func TestCreatePrivateChannel(t *testing.T) {
	t.Run("refusals", func(t *testing.T) {
		f := newPrivateFixture(t)
		tests := []struct {
			name    string
			actor   string
			kind    Kind
			members []string
			wantErr error
		}{
			{"a DM cannot be private", "u-1", KindDM, nil, apperrs.ErrInvalid},
			{"a starting member outside the workspace", "u-1", KindChannel, []string{"u-9"}, apperrs.ErrNotFound},
			{"without channels:write", "u-3", KindVoiceChannel, nil, apperrs.ErrForbidden},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				_, err := f.s.CreatePrivateChannel(as(tt.actor), "w-1", tt.actor, "new", tt.kind, tt.members)
				require.ErrorIs(t, err, tt.wantErr)
			})
		}
	})
	t.Run("a private channel starts with its creator and the members named", func(t *testing.T) {
		f := newPrivateFixture(t)
		assert.True(t, f.secret.Private)
		assert.Equal(t, []string{"u-1", "u-2"}, f.secret.ParticipantIDs)
		created := f.repo.eventsFor(TopicConversationCreated)
		assert.True(t, created[len(created)-1].Payload.(ConversationCreatedEvent).Conversation.Private)
		_, err := f.s.GetConversation(as("u-3"), f.secret.ID)
		require.ErrorIs(t, err, apperrs.ErrNotFound)
	})
}

func TestAddChannelMembers(t *testing.T) {
	f := newPrivateFixture(t)
	tests := []struct {
		name    string
		actor   string
		id      string
		users   []string
		wantErr error
	}{
		{"someone not in the private channel", "u-3", f.secret.ID, []string{"u-3"}, apperrs.ErrNotFound},
		{"a public channel has no members to add", "u-1", f.eng.ID, []string{"u-3"}, apperrs.ErrInvalid},
		{"someone outside the workspace", "u-2", f.secret.ID, []string{"u-9"}, apperrs.ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := f.s.AddChannelMembers(as(tt.actor), tt.id, tt.users)
			require.ErrorIs(t, err, tt.wantErr)
		})
	}

	same, err := f.s.AddChannelMembers(as("u-2"), f.secret.ID, []string{"u-1", ""})
	require.NoError(t, err)
	assert.Equal(t, []string{"u-1", "u-2"}, same.ParticipantIDs)
	require.Empty(t, f.membersChanged(t), "adding someone already in it publishes nothing")

	added, err := f.s.AddChannelMembers(as("u-2"), f.secret.ID, []string{"u-3"})
	require.NoError(t, err, "anyone in a private channel adds people, channels:write or not")
	assert.Equal(t, []string{"u-1", "u-2", "u-3"}, added.ParticipantIDs)
	assert.Contains(t, listedIDs(t, f.s, "u-3"), f.secret.ID)
	assert.Equal(t, []string{"u-3"}, f.membersChanged(t)[0].AddedUserIDs)
}

func TestRemoveChannelMembers(t *testing.T) {
	f := newPrivateFixture(t)
	tests := []struct {
		name    string
		actor   string
		id      string
		users   []string
		wantErr error
	}{
		{"nobody named", "u-1", f.secret.ID, []string{" "}, apperrs.ErrInvalid},
		{"someone not in the private channel", "u-3", f.secret.ID, []string{"u-3"}, apperrs.ErrNotFound},
		{"a public channel has no members to remove", "u-1", f.eng.ID, []string{"u-1"}, apperrs.ErrInvalid},
		{"removing someone else without channels:write", "u-2", f.secret.ID, []string{"u-1"}, apperrs.ErrForbidden},
		{"everyone at once leaves nobody", "u-1", f.secret.ID, []string{"u-1", "u-2"}, apperrs.ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := f.s.RemoveChannelMembers(as(tt.actor), tt.id, tt.users)
			require.ErrorIs(t, err, tt.wantErr)
		})
	}

	left, err := f.s.RemoveChannelMembers(as("u-2"), f.secret.ID, []string{"u-2"})
	require.NoError(t, err, "leaving takes no channels:write")
	assert.Equal(t, []string{"u-1"}, left.ParticipantIDs)
	_, err = f.s.GetConversation(as("u-2"), f.secret.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	assert.Equal(t, []string{"u-2"}, f.membersChanged(t)[0].RemovedUserIDs)

	_, err = f.s.RemoveChannelMembers(as("u-1"), f.secret.ID, []string{"u-1"})
	require.ErrorIs(t, err, apperrs.ErrInvalid, "the last member cannot leave")

	_, err = f.s.AddChannelMembers(as("u-1"), f.secret.ID, []string{"u-3"})
	require.NoError(t, err)
	removed, err := f.s.RemoveChannelMembers(as("u-owner"), f.secret.ID, []string{"u-3"})
	require.NoError(t, err, "the Owner manages a private channel they are not in")
	assert.Equal(t, []string{"u-1"}, removed.ParticipantIDs)
}

func TestPrivateChannel_ANonMemberReadsNothingAndTheOwnerReadsAll(t *testing.T) {
	f := newPrivateFixture(t)
	_, err := f.s.PostMessage(as("u-2"), f.secret.ID, "u-2", "hello")
	require.NoError(t, err)

	reads := map[string]func(userID string) error{
		"get": func(u string) error { _, err := f.s.GetConversation(as(u), f.secret.ID); return err },
		"messages": func(u string) error {
			_, err := f.s.ListMessages(as(u), f.secret.ID, u, 50)
			return err
		},
		"post": func(u string) error { _, err := f.s.PostMessage(as(u), f.secret.ID, u, "hi"); return err },
		"read": func(u string) error { return f.s.MarkRead(as(u), f.secret.ID, u) },
	}
	for name, read := range reads {
		require.ErrorIs(t, read("u-3"), apperrs.ErrNotFound, name)
		require.NoError(t, read("u-owner"), name)
		require.NoError(t, read("u-2"), name)
	}
	assert.NotContains(t, listedIDs(t, f.s, "u-3"), f.secret.ID)
	assert.Contains(t, listedIDs(t, f.s, "u-owner"), f.secret.ID)
	f.speak(t)
	counts, err := f.s.UnreadCounts(as("u-3"), "w-1", "u-3")
	require.NoError(t, err)
	assert.NotContains(t, counts, f.secret.ID)
	assert.Contains(t, counts, f.eng.ID)
	counts, err = f.s.UnreadCounts(as("u-owner"), "w-1", "u-owner")
	require.NoError(t, err)
	assert.Contains(t, counts, f.secret.ID)
}

func TestChannelRules_ADeniedChannelIsNotFoundAndAFailedReadFails(t *testing.T) {
	f := newPrivateFixture(t)
	f.s.SetStanding(fakeStanding{owners: []string{"u-owner"}, denied: map[string][]string{"u-2": {f.eng.ID, f.secret.ID}, "u-3": {f.secret.ID}}})

	for _, id := range []string{f.eng.ID, f.secret.ID} {
		_, err := f.s.GetConversation(as("u-2"), id)
		require.ErrorIs(t, err, apperrs.ErrNotFound, "denied to a member, public or private")
	}
	assert.NotContains(t, listedIDs(t, f.s, "u-2"), f.eng.ID)
	f.speak(t)
	counts, err := f.s.UnreadCounts(as("u-2"), "w-1", "u-2")
	require.NoError(t, err)
	assert.NotContains(t, counts, f.eng.ID)
	assert.Contains(t, listedIDs(t, f.s, "u-3"), f.eng.ID, "a rule elsewhere changes nothing")
	_, err = f.s.GetConversation(as("u-1"), f.secret.ID)
	require.NoError(t, err)

	f.s.SetStanding(fakeStanding{failRules: errors.New("disk I/O error")})
	_, err = f.s.ListConversations(as("u-1"), "w-1", "u-1")
	require.Error(t, err)
	assert.False(t, permissions.Refused(err), "a failed read is not an answer")
}

func TestReadsDeleted_APrivateChannelReachesItsMembersAndTheOwner(t *testing.T) {
	f := newPrivateFixture(t)
	gone, err := f.s.DeleteChannel(as("u-1"), f.secret.ID)
	require.NoError(t, err)
	deleted := f.repo.eventsFor(TopicConversationDeleted)
	require.Len(t, deleted, 1)
	evt := deleted[0].Payload.(ConversationDeletedEvent)
	assert.Equal(t, gone.ParticipantIDs, evt.MemberIDs)
	for user, want := range map[string]bool{"u-1": true, "u-2": true, "u-owner": true, "u-3": false} {
		assert.Equal(t, want, f.s.ReadsDeleted(as(user), evt), user)
	}
	public := ConversationDeletedEvent{ConversationID: f.eng.ID, WorkspaceID: "w-1", Kind: KindChannel}
	assert.True(t, f.s.ReadsDeleted(as("u-3"), public))
}

// TestMember_ReadsPublicChannelsDMsAndOnlyThreadsOfProjectsTheyAreIn: being in no project hides that project's threads
// and nothing else in chat (ADR 0148).
func TestMember_ReadsPublicChannelsDMsAndOnlyThreadsOfProjectsTheyAreIn(t *testing.T) {
	f := newPrivateFixture(t)
	f.s.threads = fakeThreads{hiddenTickets: []string{"ticket-hidden"}, hiddenProjects: []string{"project-hidden", "project-of-ticket-hidden"}}
	dm, err := f.s.CreateDM(as("u-1"), "w-1", "u-1", []string{"u-2"})
	require.NoError(t, err)
	var threads []*Conversation
	for _, ticket := range []string{"ticket-open", "ticket-hidden"} {
		c, err := f.s.GetOrCreateTicketThread(context.Background(), "w-1", ticket, "u-2")
		require.NoError(t, err)
		threads = append(threads, c)
	}
	for _, project := range []string{"project-open", "project-hidden"} {
		c, err := f.s.GetOrCreateInterviewThread(context.Background(), "w-1", project, "u-2")
		require.NoError(t, err)
		threads = append(threads, c)
	}

	assert.ElementsMatch(t, []string{f.eng.ID, f.secret.ID, dm.ID, threads[0].ID, threads[2].ID}, listedIDs(t, f.s, "u-2"))
	_, err = f.s.GetConversation(as("u-2"), f.eng.ID)
	require.NoError(t, err, "every member reads a public channel")
	_, err = f.s.ListMessages(as("u-2"), threads[1].ID, "u-2", 50)
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a thread of a project they are not in reads as not found")
	marks, err := f.s.HasTicketThreads(as("u-2"), []string{"ticket-open", "ticket-hidden"})
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"ticket-open": true}, marks, "the board marks only threads of projects they are in")
	f.s.threads = fakeThreads{hiddenTickets: []string{"ticket-new"}}
	_, err = f.s.GetOrCreateTicketThread(as("u-2"), "w-1", "ticket-new", "u-2")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a ticket in a project they are not in starts no thread")

	f.speak(t)
	counts, err := f.s.UnreadCounts(as("u-2"), "w-1", "u-2")
	require.NoError(t, err)
	assert.Contains(t, counts, f.eng.ID)
	assert.Contains(t, counts, f.secret.ID)
}

// TestCreateDM_WithOnlyOwnersTakesMembershipAlone: someone holding no role can still reach the workspace's Owners.
func TestCreateDM_WithOnlyOwnersTakesMembershipAlone(t *testing.T) {
	f := newPrivateFixture(t)
	f.s.SetMembership(fakeMembers{"u-1", "u-none", "u-owner", "u-owner-2"})
	f.s.SetStanding(fakeStanding{owners: []string{"u-owner", "u-owner-2"}})
	f.s.SetGate(refuseGate{"u-none": {permissions.ChatWrite}})

	tests := []struct {
		name   string
		others []string
		want   error
	}{
		{"one Owner", []string{"u-owner"}, nil},
		{"every Owner", []string{"u-owner", "u-owner-2"}, nil},
		{"an Owner and someone else", []string{"u-owner", "u-1"}, apperrs.ErrForbidden},
		{"someone else", []string{"u-1"}, apperrs.ErrForbidden},
		{"nobody but themselves", nil, apperrs.ErrForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := f.s.CreateDM(as("u-none"), "w-1", "u-none", tt.others)
			if tt.want == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, tt.want)
		})
	}
}

func TestMessageEvents_MarkDMAndPrivateChannelMessagesMembersOnly(t *testing.T) {
	f := newPrivateFixture(t)
	dm, err := f.s.CreateDM(as("u-1"), "w-1", "u-1", []string{"u-3"})
	require.NoError(t, err)
	thread, err := f.s.GetOrCreateTicketThread(as("u-1"), "w-1", "ticket-1", "u-1")
	require.NoError(t, err)
	tests := []struct {
		name        string
		c           *Conversation
		membersOnly bool
	}{
		{"a public channel", f.eng, false},
		{"a ticket thread", thread, false},
		{"a private channel", f.secret, true},
		{"a DM", dm, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f.repo.events = nil
			m, err := f.s.PostMessage(as("u-1"), tt.c.ID, "u-1", "hi")
			require.NoError(t, err)
			_, err = f.s.EditMessage(as("u-1"), m.ID, "u-1", "edited")
			require.NoError(t, err)
			require.NoError(t, f.s.DeleteMessage(as("u-1"), m.ID, "u-1"))
			for _, topic := range []string{TopicMessageCreated, TopicMessageUpdated, TopicMessageDeleted} {
				evts := f.repo.eventsFor(topic)
				require.Len(t, evts, 1)
				raw, err := json.Marshal(evts[0].Payload)
				require.NoError(t, err)
				var payload map[string]any
				require.NoError(t, json.Unmarshal(raw, &payload))
				assert.Equal(t, tt.membersOnly, payload["members_only"] == true, topic)
			}
		})
	}
}

func TestConversationEvents_MarkDMAndPrivateChannelsMembersOnly(t *testing.T) {
	f := newPrivateFixture(t)
	dm, err := f.s.CreateDM(as("u-1"), "w-1", "u-1", []string{"u-3"})
	require.NoError(t, err)
	for _, c := range []*Conversation{f.eng, f.secret} {
		_, err = f.s.RenameChannel(as("u-1"), c.ID, c.Name+"-renamed")
		require.NoError(t, err)
	}
	_, err = f.s.AddChannelMembers(as("u-1"), f.secret.ID, []string{"u-3"})
	require.NoError(t, err)
	for _, c := range []*Conversation{f.eng, f.secret} {
		_, err = f.s.DeleteChannel(as("u-1"), c.ID)
		require.NoError(t, err)
	}

	want := map[string]bool{f.eng.ID: false, f.secret.ID: true, dm.ID: true}
	seen := map[string]int{}
	for _, e := range f.repo.events {
		raw, err := json.Marshal(e.Payload)
		require.NoError(t, err)
		var p struct {
			ConversationID string `json:"conversation_id"`
			Conversation   struct {
				ID string `json:"id"`
			} `json:"conversation"`
			MembersOnly bool `json:"members_only"`
		}
		require.NoError(t, json.Unmarshal(raw, &p))
		id := p.ConversationID + p.Conversation.ID
		assert.Equal(t, want[id], p.MembersOnly, "%s of %s", e.Topic, id)
		seen[e.Topic]++
	}
	assert.Equal(t, map[string]int{
		TopicConversationCreated: 3, TopicConversationUpdated: 2, TopicConversationMembersChanged: 1, TopicConversationDeleted: 2,
	}, seen)
}

// countingThreads is fakeThreads counting each ticket check, single or batched.
type countingThreads struct {
	fakeThreads
	checks *int
}

func (c countingThreads) RequireTicket(ctx context.Context, ticketID string, action permissions.Action) error {
	*c.checks++
	return c.fakeThreads.RequireTicket(ctx, ticketID, action)
}

func (c countingThreads) RequireTickets(ctx context.Context, ticketIDs []string, action permissions.Action) (map[string]bool, error) {
	*c.checks++
	return c.fakeThreads.RequireTickets(ctx, ticketIDs, action)
}

func TestHasTicketThreads_ChecksTheBoardsTicketsInOneCall(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)
	ids := make([]string, 30)
	for i := range ids {
		ids[i] = fmt.Sprintf("t-%d", i)
		_, err := s.GetOrCreateTicketThread(context.Background(), "w-1", ids[i], "u-1")
		require.NoError(t, err)
	}
	var checks int
	s.threads = countingThreads{fakeThreads{hiddenTickets: []string{"t-3"}}, &checks}

	marks, err := s.HasTicketThreads(as("u-1"), append(ids, "t-no-thread", "", "  "))

	require.NoError(t, err)
	assert.Len(t, marks, 29)
	assert.False(t, marks["t-3"])
	assert.Equal(t, 1, checks)
}

// TestPosting_EveryPathTakesThePostingCheck: a person a channel's rules mute is refused there through each path that
// posts as them, with the source the refusal names, while their DMs, their reads and the server's own notices go on.
func TestPosting_EveryPathTakesThePostingCheck(t *testing.T) {
	f := newPrivateFixture(t)
	f.s.SetStanding(fakeStanding{owners: []string{"u-owner"}, mute: map[string][]string{"u-2": {f.eng.ID}}})
	dm, err := f.s.CreateDM(as("u-1"), "w-1", "u-1", []string{"u-2"})
	require.NoError(t, err)
	now := time.Now()

	paths := []struct {
		name string
		post func(ctx context.Context, conversationID string) error
	}{
		{"a person's message", func(ctx context.Context, id string) error {
			_, err := f.s.PostMessage(ctx, id, "u-2", "hello")
			return err
		}},
		{"the Agent's reply to them", func(ctx context.Context, id string) error {
			_, err := f.s.PostAgentMessage(ctx, id, "u-2", "done", nil)
			return err
		}},
		{"what they typed in their harness", func(ctx context.Context, id string) error {
			return f.s.PostHarnessMessage(ctx, id, "u-2", "relayed", "t3", "key-"+id, now)
		}},
		{"a bot they made", func(ctx context.Context, id string) error {
			_, err := f.s.PostBotMessage(ctx, BotPost{ConversationID: id, BotID: "bot-1", CreatorID: "u-2", Name: "CI", Body: "green"})
			return err
		}},
	}
	for _, p := range paths {
		t.Run(p.name, func(t *testing.T) {
			err := p.post(as("u-2"), f.eng.ID)
			require.ErrorIs(t, err, apperrs.ErrForbidden)
			assert.Contains(t, err.Error(), "Denied on channel")
			require.NoError(t, p.post(as("u-2"), dm.ID), "a DM takes only its read")
			require.NoError(t, p.post(context.Background(), f.secret.ID), "a channel that doesn't mute them")
		})
	}

	_, err = f.s.PostSystemMessage(context.Background(), f.eng.ID, "u-2", "u-2 joined the call")
	require.NoError(t, err, "the server's own notice posts as nobody")
	_, err = f.s.ListMessages(as("u-2"), f.eng.ID, "u-2", 10)
	require.NoError(t, err, "muted is still read")
	_, err = f.s.PostMessage(as("u-3"), f.secret.ID, "u-3", "hi")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a channel they can't read is not found before anything is asked of posting")
}

func TestPosts_IsTheHuddleJoinRule(t *testing.T) {
	f := newPrivateFixture(t)
	f.s.SetStanding(fakeStanding{owners: []string{"u-owner"}, mute: map[string][]string{"u-2": {f.eng.ID}}})
	dm, err := f.s.CreateDM(as("u-1"), "w-1", "u-1", []string{"u-3"})
	require.NoError(t, err)
	tests := []struct {
		name, id, user string
		want           bool
	}{
		{"a private channel's member", f.secret.ID, "u-2", true},
		{"someone outside a private channel", f.secret.ID, "u-3", false},
		{"someone a rule keeps from posting in a public channel", f.eng.ID, "u-2", false},
		{"a DM's participant", dm.ID, "u-3", true},
		{"someone outside a DM", dm.ID, "u-2", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := f.s.Posts(as(tt.user), tt.id, tt.user)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
	_, err = f.s.Posts(as("u-1"), "missing", "u-1")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestPostNamesNotice_MentionsNobody(t *testing.T) {
	f := newPrivateFixture(t)
	require.NoError(t, f.s.PostNamesNotice(t.Context(), f.eng.ID, "u-1", "k-1", "Huddle ended · 1 min · Ada @bob, @Agent"))
	ms, err := f.s.ListMessagesSince(t.Context(), f.eng.ID, time.Time{})
	require.NoError(t, err)
	require.Len(t, ms, 1)
	assert.Empty(t, ms[0].Mentions, "a display name holding @bob pages nobody and starts no turn")
}

type failingTicketProjects struct{ fakeThreads }

func (failingTicketProjects) TicketProjects(context.Context, permissions.Action) ([]string, bool, error) {
	return nil, false, errors.New("project rules unreadable")
}

// TestPageConversations_AnAccessReadThatFailsListsNothing: a page whose doc or ticket thread access cannot be read
// fails rather than listing threads unfiltered.
func TestPageConversations_AnAccessReadThatFailsListsNothing(t *testing.T) {
	for name, wire := range map[string]func(*Service){
		"doc threads":    func(s *Service) { s.SetDocAccess(&fakeDocAccess{err: errors.New("doc rules unreadable")}) },
		"ticket threads": func(s *Service) { s.threads = failingTicketProjects{} },
	} {
		t.Run(name, func(t *testing.T) {
			f := newPrivateFixture(t)
			wire(f.s)
			cs, _, err := f.s.PageConversations(as("u-1"), "w-1", "u-1", paging.Window{Limit: 50})
			require.ErrorContains(t, err, "unreadable")
			assert.Empty(t, cs)
		})
	}
}

// downRepo fails every thread lookup.
type downRepo struct{ *fakeRepo }

var errDown = errors.New("disk failed")

func (downRepo) GetTicketThread(context.Context, string) (*Conversation, error) { return nil, errDown }
func (downRepo) GetDocThread(context.Context, string) (*Conversation, error)    { return nil, errDown }
func (downRepo) GetInterviewThread(context.Context, string) (*Conversation, error) {
	return nil, errDown
}
func (downRepo) GetStackThread(context.Context, string) (*Conversation, error) { return nil, errDown }

func TestGetOrCreateThread_OnlyAMissingThreadIsStarted(t *testing.T) {
	for _, tt := range []struct {
		name string
		get  func(s *Service, ctx context.Context, userID string) (*Conversation, error)
		want string
	}{
		{"ticket", func(s *Service, ctx context.Context, userID string) (*Conversation, error) {
			return s.GetOrCreateTicketThread(ctx, "w-1", "t-1", userID)
		}, "get ticket thread for ticket t-1: disk failed"},
		{"doc", func(s *Service, ctx context.Context, userID string) (*Conversation, error) {
			return s.GetOrCreateDocThread(ctx, "w-1", "doc-1", userID)
		}, "get doc thread for doc doc-1: disk failed"},
		{"interview", func(s *Service, ctx context.Context, userID string) (*Conversation, error) {
			return s.GetOrCreateInterviewThread(ctx, "w-1", "p-1", userID)
		}, "get interview thread for project p-1: disk failed"},
		{"stack", func(s *Service, ctx context.Context, userID string) (*Conversation, error) {
			return s.GetOrCreateStackThread(ctx, "w-1", "p-1", "st-1", userID)
		}, "get stack thread for stack st-1: disk failed"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeRepo()
			s := newTestServiceWithDocAccess(repo, newFakeDocAccess("u-1:doc-1"))
			_, err := tt.get(s, t.Context(), "u-1")
			require.NoError(t, err)

			s.threads = fakeThreads{hiddenTickets: []string{"t-1"}, hiddenProjects: []string{"p-1"}}
			_, err = tt.get(s, as("u-2"), "u-2")
			require.ErrorIs(t, err, apperrs.ErrNotFound, "one that exists is refused to a person who cannot read it")

			s.repo = downRepo{repo}
			_, err = tt.get(s, t.Context(), "u-1")
			require.EqualError(t, err, tt.want)
			assert.Len(t, repo.eventsFor(TopicConversationCreated), 1, "a lookup that failed starts nothing")
		})
	}
}

func TestChannelRefusals_SayWhatOnlyAChannelDoes(t *testing.T) {
	s := newTestService(newFakeRepo())
	dm, err := s.CreateDM(t.Context(), "w-1", "u-1", []string{"u-2"})
	require.NoError(t, err)
	_, err = s.RenameChannel(t.Context(), dm.ID, "renamed")
	require.ErrorContains(t, err, "only a channel or voice channel can be renamed or deleted, not a dm")
	_, err = s.RemoveChannelMembers(t.Context(), dm.ID, []string{"u-2"})
	require.ErrorContains(t, err, "only a channel or voice channel has members to manage, not a dm")
}
