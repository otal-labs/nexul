package voice

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/livekit"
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

func TestHuddle_RunsFromFirstJoinToLastLeave(t *testing.T) {
	clock := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	bus := &fakePublisher{}
	conv := &fakeConversations{voiceChannels: map[string]bool{"vc": true}, posters: map[string]bool{"u-1": true, "u-2": true}}
	users := &fakeUserNames{names: map[string]string{"u-1": "Ada", "u-2": "Bob"}}
	s := newTestService(t, conv, nil, users, bus)
	s.now = func() time.Time { return clock }

	tok, err := s.Join(t.Context(), "thread-1", "u-1")
	require.NoError(t, err)
	claims, err := parseTestJWT(tok.Token, "secret1")
	require.NoError(t, err)
	video, _ := claims["video"].(map[string]any)
	assert.Equal(t, "thread-1", video["room"], "the thread's own id is the room")
	_, err = s.Join(t.Context(), "thread-1", "u-2")
	require.NoError(t, err)
	_, err = s.Join(t.Context(), "vc", "u-1")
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

func TestRemoveFromCall_TakesARemovedMemberOutOfTheThreadsHuddle(t *testing.T) {
	cred, calls := fakeLiveKit(t, 200)
	conv := &fakeConversations{posters: map[string]bool{"u-1": true}, readers: map[string]bool{}}
	s := newTestService(t, conv, cred, nil, nil)
	_, err := s.Join(t.Context(), "thread-1", "u-1")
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
