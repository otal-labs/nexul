package notetaker

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	lkproto "github.com/livekit/protocol/livekit"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/livekit"
)

// call is a seat over the SDK's own Room, whose connection the tests drop, and a LiveKit that says which room it has.
type call struct {
	*Seat
	// sid is what LiveKit lists; "" is a LiveKit that fails.
	sid    atomic.Value
	asked  chan struct{}
	people chan string
	gone   chan bool
}

var me = &lkproto.ParticipantInfo{Sid: "PA_me", Identity: livekit.NoteTakerIdentity}

func alice(connection string) []*lkproto.ParticipantInfo {
	return []*lkproto.ParticipantInfo{{Sid: connection, Identity: "alice", State: lkproto.ParticipantInfo_ACTIVE}}
}

func newCall(t *testing.T) *call {
	c := &call{asked: make(chan struct{}, 10), people: make(chan string, 10), gone: make(chan bool, 1)}
	c.sid.Store("")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if c.sid.Load() == "" {
			w.WriteHeader(http.StatusServiceUnavailable)
			c.asked <- struct{}{}
			return
		}
		_, err := fmt.Fprintf(w, `{"rooms":[{"name":"c-1","sid":"%s"}]}`, c.sid.Load())
		assert.NoError(t, err)
	}))
	t.Cleanup(srv.Close)
	c.Seat = newSeat(livekit.Client{WSURL: srv.URL, APIKey: "key", APISecret: "secret"}, "c-1", Events{
		People: func() { c.people <- fmt.Sprintf("%s %d lost=%v", c.RoomSID(), len(c.People()), c.Lost()) },
		Away:   func() {},
		Gone:   func(over bool) { c.gone <- over },
	}, slog.New(slog.DiscardHandler))
	t.Cleanup(c.Close)
	c.room.OnRoomJoined(&lkproto.Room{Sid: "RM_1"}, me, alice("PA_1"), nil, nil)
	require.Equal(t, "RM_1", c.RoomSID())
	return c
}

// restart is a LiveKit server that comes back with room, which nobody is in yet.
func (c *call) restart(room string) {
	c.room.OnRestarting()
	c.room.OnRestarted(&lkproto.Room{Sid: room}, me, nil)
	c.room.OnRestartConnected()
}

// The SDK's own Room keeps its first id for good, so a server that restarted is only found out by asking it.
func TestSeat_AReconnectSaysNothingOfTheCallUntilItsRoomIsKnown(t *testing.T) {
	c := newCall(t)
	c.restart("RM_2")
	require.Equal(t, "RM_1", c.room.SID(), "the SDK does not tell")
	<-c.asked
	c.room.OnParticipantUpdate(alice("PA_2"))
	select {
	case p := <-c.people:
		t.Fatalf("said %q before the room was known", p)
	case <-time.After(50 * time.Millisecond):
	}
	c.sid.Store("RM_2")
	assert.Equal(t, "RM_2 1 lost=false", <-c.people)
}

// A LiveKit that keeps its rooms in Redis brings one back under its old id, and closes it when it is older than its limit.
func TestSeat_ARoomThatComesBackEmptyIsNotACallThatIsOver(t *testing.T) {
	c := newCall(t)
	c.sid.Store("RM_1")
	c.restart("RM_1")
	assert.Equal(t, "RM_1 0 lost=true", <-c.people)
	c.room.OnDisconnected(lkproto.DisconnectReason_ROOM_CLOSED)
	assert.False(t, <-c.gone)
}

func TestSeat_ARoomThatClosesBeforeItIsKnownIsNotACallThatIsOver(t *testing.T) {
	c := newCall(t)
	c.restart("RM_2")
	<-c.asked
	c.room.OnDisconnected(lkproto.DisconnectReason_ROOM_CLOSED)
	assert.False(t, <-c.gone)
}

func TestSeat_ARoomThatClosesAfterSomebodyCameBackIsACallThatIsOver(t *testing.T) {
	c := newCall(t)
	c.sid.Store("RM_1")
	c.restart("RM_1")
	assert.Equal(t, "RM_1 0 lost=true", <-c.people)
	c.room.OnParticipantUpdate(alice("PA_2"))
	assert.Equal(t, "RM_1 1 lost=false", <-c.people)
	c.room.OnDisconnected(lkproto.DisconnectReason_ROOM_CLOSED)
	assert.True(t, <-c.gone)
}
