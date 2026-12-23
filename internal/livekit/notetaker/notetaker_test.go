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

// The SDK's own Room keeps its first id for good, so a server that restarted is only found out by asking it.
func TestSeat_AReconnectSaysNothingOfTheCallUntilItsRoomIsKnown(t *testing.T) {
	var sid atomic.Value
	sid.Store("")
	asked := make(chan struct{}, 10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if sid.Load() == "" {
			w.WriteHeader(http.StatusServiceUnavailable)
			asked <- struct{}{}
			return
		}
		_, err := fmt.Fprintf(w, `{"rooms":[{"name":"c-1","sid":"%s"}]}`, sid.Load())
		assert.NoError(t, err)
	}))
	defer srv.Close()

	people := make(chan string, 10)
	var s *Seat
	s = newSeat(livekit.Client{WSURL: srv.URL, APIKey: "key", APISecret: "secret"}, "c-1", Events{
		People: func() { people <- fmt.Sprintf("%s %d", s.RoomSID(), len(s.People())) }, Away: func() {},
	}, slog.New(slog.DiscardHandler))
	defer s.Close()
	alice := func(connection string) []*lkproto.ParticipantInfo {
		return []*lkproto.ParticipantInfo{{Sid: connection, Identity: "alice", State: lkproto.ParticipantInfo_ACTIVE}}
	}
	me := &lkproto.ParticipantInfo{Sid: "PA_me", Identity: livekit.NoteTakerIdentity}
	s.room.OnRoomJoined(&lkproto.Room{Sid: "RM_1"}, me, alice("PA_1"), nil, nil)
	require.Equal(t, "RM_1", s.RoomSID())

	s.room.OnRestarting()
	s.room.OnRestarted(&lkproto.Room{Sid: "RM_2"}, me, nil)
	s.room.OnRestartConnected()
	require.Equal(t, "RM_1", s.room.SID(), "the SDK does not tell")
	<-asked
	s.room.OnParticipantUpdate(alice("PA_2"))
	select {
	case p := <-people:
		t.Fatalf("said %q before the room was known", p)
	case <-time.After(50 * time.Millisecond):
	}
	sid.Store("RM_2")
	assert.Equal(t, "RM_2 1", <-people)
}
