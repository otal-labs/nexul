package voice

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/livekit"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
)

func huddleEvents(bus *fakePublisher) (started []HuddleStartedEvent, ended []HuddleEndedEvent) {
	bus.mu.Lock()
	defer bus.mu.Unlock()
	for _, p := range bus.huddles {
		switch e := p.(type) {
		case HuddleStartedEvent:
			started = append(started, e)
		case HuddleEndedEvent:
			ended = append(ended, e)
		}
	}
	return started, ended
}

// onDevice is a person signed in to the web or phone app as themselves.
func onDevice(ctx context.Context, userID string) context.Context {
	return identity.WithActor(ctx, identity.Actor{ID: userID, Session: true})
}

func TestHuddle_RunsFromFirstJoinToLastLeave(t *testing.T) {
	clock := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	bus := &fakePublisher{}
	conv := &fakeConversations{voiceChannels: map[string]bool{"vc": true}, posters: map[string]bool{"u-1": true, "u-2": true}}
	users := &fakeUserNames{names: map[string]string{"u-1": "Ada", "u-2": "Bob"}}
	s := newTestService(t, conv, nil, users, bus)
	s.now = func() time.Time { return clock }

	tok, err := s.Join(onDevice(t.Context(), "u-1"), "thread-1", "u-1")
	require.NoError(t, err)
	claims, err := parseTestJWT(tok.Token, "secret1")
	require.NoError(t, err)
	video, _ := claims["video"].(map[string]any)
	assert.Equal(t, "thread-1", video["room"], "the thread's own id is the room")
	_, err = s.Join(onDevice(t.Context(), "u-2"), "thread-1", "u-2")
	require.NoError(t, err)
	_, err = s.Join(onDevice(t.Context(), "u-1"), "vc", "u-1")
	require.NoError(t, err)

	started, ended := huddleEvents(bus)
	require.Len(t, started, 1, "only the first join starts it, and a voice channel is no huddle")
	assert.Equal(t, HuddleStartedEvent{ConversationID: "thread-1", StartedBy: "u-1", StartedAt: clock, MembersOnly: true}, started[0])
	assert.Empty(t, ended)

	clock = clock.Add(12 * time.Minute)
	require.NoError(t, s.Leave(t.Context(), "thread-1", "u-1"))
	require.NoError(t, s.HandleWebhook(t.Context(), livekit.Event{Type: "participant_left", Room: "thread-1", ParticipantIdentity: "u-2"}))
	require.NoError(t, s.Leave(t.Context(), "vc", "u-1"))

	_, ended = huddleEvents(bus)
	require.Len(t, ended, 1, "the last leave ends it once, and leaving the voice channel ends nothing")
	assert.Equal(t, "Huddle ended · 12 min · Ada, Bob", ended[0].Line())
	assert.False(t, s.HasHuddle("thread-1"))
}

func TestHuddle_APollDuringAConnectNeitherEndsNorForgetsIt(t *testing.T) {
	cred, calls := fakeLiveKit(t, 200)
	bus := &fakePublisher{}
	conv := &fakeConversations{posters: map[string]bool{"u-1": true, "u-2": true}, readers: map[string]bool{}}
	s := newTestService(t, conv, cred, &fakeUserNames{names: map[string]string{"u-1": "Ada", "u-2": "Bob"}}, bus)

	_, err := s.Join(onDevice(t.Context(), "u-1"), "thread-1", "u-1")
	require.NoError(t, err)
	s.reconcileOnce(t.Context(), nil) // LiveKit has not seen u-1 connect yet
	require.NoError(t, s.HandleWebhook(t.Context(), livekit.Event{Type: "participant_joined", Room: "thread-1", ParticipantIdentity: "u-1", ParticipantName: "Ada"}))
	require.NoError(t, s.HandleWebhook(t.Context(), livekit.Event{Type: "participant_joined", Room: "thread-1", ParticipantIdentity: "u-2", ParticipantName: "Bob"}))
	assert.True(t, s.HasHuddle("thread-1"))
	started, ended := huddleEvents(bus)
	assert.Len(t, started, 1)
	assert.Empty(t, ended, "no closing line while someone is connecting")

	*calls = nil
	require.NoError(t, s.RemoveFromCall(t.Context(), "thread-1", []string{"u-2"}))
	assert.Contains(t, *calls, "RemoveParticipant thread-1 u-2", "u-2 lost read and must leave the call")
}

func TestHuddle_MovingToAnotherDeviceEndsNothing(t *testing.T) {
	bus := &fakePublisher{}
	conv := &fakeConversations{posters: map[string]bool{"u-1": true}, readers: map[string]bool{"u-1": true}}
	s := newTestService(t, conv, nil, &fakeUserNames{names: map[string]string{"u-1": "Ada"}}, bus)
	report := func(kind string) {
		t.Helper()
		require.NoError(t, s.HandleWebhook(t.Context(), livekit.Event{Type: kind, Room: "thread-1", ParticipantIdentity: "u-1", ParticipantName: "Ada"}))
	}
	join := func() {
		t.Helper()
		_, err := s.Join(onDevice(t.Context(), "u-1"), "thread-1", "u-1")
		require.NoError(t, err)
	}

	join()
	report("participant_joined")
	// The laptop asks for its token, and LiveKit drops the phone before it lets the laptop in.
	join()
	report("participant_left")
	assert.True(t, s.InCall("thread-1"))
	report("participant_joined")
	started, ended := huddleEvents(bus)
	assert.Len(t, started, 1)
	assert.Empty(t, ended, "no closing line while they are still in the call")

	report("participant_left")
	assert.False(t, s.InCall("thread-1"), "hanging up on the last device leaves")
}

func TestHuddle_APollCrossingAMoveToAnotherDeviceEndsNothing(t *testing.T) {
	bus := &fakePublisher{}
	conv := &fakeConversations{posters: map[string]bool{"u-1": true}, readers: map[string]bool{"u-1": true}}
	var s *Service
	report := func(kind string) {
		assert.NoError(t, s.HandleWebhook(t.Context(), livekit.Event{Type: kind, Room: "thread-1", ParticipantIdentity: "u-1", ParticipantName: "Ada"}))
	}
	participants, during := []map[string]any{{"identity": "u-1", "name": "Ada"}}, func() {}
	srv := twirpStub(t, map[string]func() any{
		"ListRooms": func() any {
			during()
			return map[string]any{"rooms": []map[string]any{{"name": "thread-1", "numParticipants": len(participants)}}}
		},
		"ListParticipants": func() any { return map[string]any{"participants": participants} },
	})
	defer srv.Close()
	cred := &fakeCredentials{client: livekit.Client{WSURL: srv.URL, APIKey: "key1", APISecret: "secret1"}}
	s = newTestService(t, conv, cred, &fakeUserNames{names: map[string]string{"u-1": "Ada"}}, bus)
	clock := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return clock }
	report("participant_joined")

	_, err := s.Join(onDevice(t.Context(), "u-1"), "thread-1", "u-1")
	require.NoError(t, err)
	s.reconcileOnce(t.Context(), nil) // it still lists them on the phone they are leaving
	report("participant_left")
	assert.True(t, s.InCall("thread-1"), "a listing of the first device is no word of the second")

	participants = nil // read between the two devices, and told only after the second one is in
	during = func() { clock = clock.Add(time.Second); report("participant_joined") }
	s.reconcileOnce(t.Context(), nil)
	assert.True(t, s.InCall("thread-1"), "a listing older than the join does not end it")
	_, ended := huddleEvents(bus)
	assert.Empty(t, ended)

	during = func() {}
	clock = clock.Add(pollInterval)
	s.reconcileOnce(t.Context(), nil)
	assert.False(t, s.InCall("thread-1"), "a listing read since the join is believed")
}

func TestHuddle_ARoomLiveKitReportsAfterARestartIsAHuddle(t *testing.T) {
	cred, calls := fakeLiveKit(t, 200)
	bus := &fakePublisher{}
	conv := &fakeConversations{voiceChannels: map[string]bool{"vc": true}, readers: map[string]bool{"u-2": true}}
	s := newTestService(t, conv, cred, nil, bus)

	require.NoError(t, s.HandleWebhook(t.Context(), livekit.Event{Type: "participant_joined", Room: "thread-1", ParticipantIdentity: "u-2", ParticipantName: "Bob"}))
	require.NoError(t, s.HandleWebhook(t.Context(), livekit.Event{Type: "participant_joined", Room: "vc", ParticipantIdentity: "u-2", ParticipantName: "Bob"}))
	started, _ := huddleEvents(bus)
	require.Len(t, started, 1)
	assert.Equal(t, "thread-1", started[0].ConversationID)
	conv.readers["u-2"] = false
	require.NoError(t, s.RemoveFromCall(t.Context(), "thread-1", []string{"u-2"}))
	assert.Contains(t, *calls, "RemoveParticipant thread-1 u-2")
}

func TestCloseGoneRooms_EndsTheCallOfAThreadDeletedWithItsTicket(t *testing.T) {
	cred, calls := fakeLiveKit(t, 200)
	conv := &fakeConversations{gone: map[string]bool{"thread-gone": true}}
	s := newTestService(t, conv, cred, nil, nil)
	s.occupancy.join("thread-gone", Occupant{Identity: "u-1", Name: "Ada"}, joining{})
	s.occupancy.join("thread-live", Occupant{Identity: "u-2", Name: "Bob"}, joining{})

	require.NoError(t, s.CloseGoneRooms(t.Context()))
	assert.Equal(t, []string{"DeleteRoom thread-gone "}, *calls)
	assert.Empty(t, s.occupancy.room("thread-gone"))
	assert.Len(t, s.occupancy.room("thread-live"), 1)
}

func TestHuddle_HasNoHiddenListener(t *testing.T) {
	conv := &fakeConversations{posters: map[string]bool{"u-9": true}}
	s := newTestService(t, conv, nil, nil, nil)
	_, err := s.Listen(onDevice(t.Context(), "u-9"), "dm-1", "u-9")
	require.ErrorIs(t, err, apperrs.ErrInvalid)
}

func TestHuddle_JoiningTakesTheirOwnDevice(t *testing.T) {
	conv := &fakeConversations{voiceChannels: map[string]bool{"vc": true}, posters: map[string]bool{"u-1": true}}
	s := newTestService(t, conv, nil, &fakeUserNames{names: map[string]string{"u-1": "Ada"}}, nil)
	for name, a := range map[string]identity.Actor{
		"a personal token": {ID: "u-1"},
		"an automation":    {ID: "u-1", Session: true, Automation: &identity.AutomationRef{}},
	} {
		_, err := s.Join(identity.WithActor(t.Context(), a), "thread-1", "u-1")
		require.ErrorIs(t, err, apperrs.ErrForbidden, name)
	}
	_, err := s.Join(identity.WithActor(t.Context(), identity.Actor{ID: "u-1"}), "vc", "u-1")
	require.NoError(t, err, "a voice channel's token is as it was")
}

func TestRemoveFromCall_TakesARemovedMemberOutOfTheThreadsHuddle(t *testing.T) {
	cred, calls := fakeLiveKit(t, 200)
	conv := &fakeConversations{posters: map[string]bool{"u-1": true}, readers: map[string]bool{}}
	s := newTestService(t, conv, cred, nil, nil)
	_, err := s.Join(onDevice(t.Context(), "u-1"), "thread-1", "u-1")
	require.NoError(t, err)

	require.NoError(t, s.RemoveFromCall(t.Context(), "thread-1", []string{"u-1"}))
	assert.Equal(t, []string{"RemoveParticipant thread-1 u-1", "RemoveParticipant thread-1 listen:u-1"}, *calls)
	assert.False(t, s.HasHuddle("thread-1"), "the room emptied, so the huddle ended")
}

func TestHuddleLength(t *testing.T) {
	for d, want := range map[time.Duration]string{20 * time.Second: "under a minute", 59 * time.Minute: "59 min", 125 * time.Minute: "2 h 5 min"} {
		assert.Equal(t, want, huddleLength(d))
	}
}
