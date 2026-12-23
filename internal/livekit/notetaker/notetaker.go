// Package notetaker is a hidden seat in a LiveKit room that hears only the microphones it is told to (ADR 0556).
package notetaker

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	lkproto "github.com/livekit/protocol/livekit"
	"github.com/livekit/protocol/logger"
	lksdk "github.com/livekit/server-sdk-go/v2"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media/oggwriter"

	"github.com/otal-labs/nexul/internal/livekit"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/netguard"
)

const (
	// joinTimeout bounds connecting to the room, and asking which room it is after a reconnect.
	joinTimeout = 10 * time.Second
	// askAgain is how soon LiveKit is asked again which room this is.
	askAgain = 2 * time.Second
)

// The SDK signals over gorilla's default dialer and takes no other; LiveKit's URL is admin-set, so netguard dials (ADR 0329).
func init() {
	websocket.DefaultDialer = &websocket.Dialer{
		Proxy: http.ProxyFromEnvironment, HandshakeTimeout: joinTimeout,
		NetDialContext: netguard.OutboundDialer(joinTimeout, netguard.SetByAdmin).DialContext,
	}
}

// Packet is 20 ms or so of one microphone, still in Opus as it was sent.
type Packet struct {
	Seq  uint16
	Opus []byte
}

// Person is someone in the room; Connection is this one join of theirs, another after a reload or on another device.
type Person struct {
	UserID     string
	Connection string
}

// Events are what a seat reports, each from a goroutine of the SDK's.
type Events struct {
	// People says who is in the room changed.
	People func()
	// Sound is one packet of a microphone the seat was told to hear.
	Sound func(connection string, p Packet)
	// Away says the seat lost its connection and is trying again: nobody is heard until People comes next.
	Away func()
	// Gone says the seat is out for good; over is whether the room itself closed, rather than the seat's connection.
	Gone func(over bool)
}

// Seat is one hidden participant in one room.
type Seat struct {
	client livekit.Client
	name   string
	room   *lksdk.Room
	ev     Events
	log    *slog.Logger

	mu      sync.Mutex
	hearing map[string]bool
	away    bool
	// lost says nobody has been seen in the room since the seat's connection dropped.
	lost bool
	// sid is the room's id as LiveKit gave it after a reconnect: the SDK keeps the first one for good.
	sid string
	// stopAsking ends asking LiveKit for it.
	stopAsking context.CancelFunc
}

// Join takes a hidden seat in room that subscribes to nothing until Hear.
func Join(ctx context.Context, c livekit.Client, room string, ev Events, log *slog.Logger) (*Seat, error) {
	token, err := c.MintNoteTakerToken(room)
	if err != nil {
		return nil, err
	}
	s := newSeat(c, room, ev, log)
	// The SDK keeps the context for its reconnects, so the request's end must not end the seat.
	err = s.room.JoinWithContextAndToken(context.WithoutCancel(ctx), c.WSURL, token, lksdk.WithAutoSubscribe(false),
		lksdk.WithConnectTimeout(joinTimeout), lksdk.WithDisableRegionDiscovery(), lksdk.WithLogger(logger.GetDiscardLogger()))
	if err != nil {
		s.Close()
		return nil, fmt.Errorf("join livekit room: %w", err)
	}
	return s, nil
}

func newSeat(c livekit.Client, room string, ev Events, log *slog.Logger) *Seat {
	s := &Seat{client: c, name: room, ev: ev, log: log, hearing: map[string]bool{}, stopAsking: func() {}}
	s.room = lksdk.NewRoom(&lksdk.RoomCallback{
		OnParticipantConnected:    func(*lksdk.RemoteParticipant) { s.people() },
		OnParticipantDisconnected: func(*lksdk.RemoteParticipant) { s.people() },
		// On goroutines of their own: the SDK calls these while it holds what Hear waits for.
		OnReconnecting: func() {
			s.drop()
			logging.Go(log, "notetaker.away", ev.Away)
		},
		OnReconnected: func() {
			asking := s.drop()
			logging.Go(log, "notetaker.back", func() { s.back(asking) })
		},
		OnDisconnected: func() {
			s.leave()
			over := roomOver(s.room.DisconnectReason()) && !s.Lost()
			logging.Go(log, "notetaker.gone", func() { ev.Gone(over) })
		},
		ParticipantCallback: lksdk.ParticipantCallback{
			OnTrackPublished:  func(pub *lksdk.RemoteTrackPublication, rp *lksdk.RemoteParticipant) { s.published(pub, rp) },
			OnTrackSubscribed: s.subscribed,
		},
	})
	return s
}

// people passes on who came or went. The SDK takes everyone out of its list while it connects again, and a server that
// restarted has a new room that fills up again, so neither says anything of the call until the room's id is known.
func (s *Seat) people() {
	somebody := len(s.People()) > 0
	s.mu.Lock()
	away := s.away
	s.lost = s.lost && (away || !somebody)
	s.mu.Unlock()
	if !away {
		s.ev.People()
	}
}

// Lost says the seat's connection dropped and it has seen nobody in the room since. A LiveKit server that restarted can
// bring the room back empty, under its old id too when that was in Redis, and close it before anyone is back, so neither
// an empty room nor a closed one means the call is over then.
func (s *Seat) Lost() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lost
}

// drop is leave for a connection that dropped.
func (s *Seat) drop() context.Context {
	s.mu.Lock()
	s.lost = true
	s.mu.Unlock()
	return s.leave()
}

// leave marks the seat as away and calls back an earlier question about the room; its context is for the next one.
func (s *Seat) leave() context.Context {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopAsking()
	ctx, stop := context.WithCancel(context.Background())
	s.away, s.stopAsking = true, stop
	return ctx
}

// back asks LiveKit which room the seat came back to, as often as it takes, and only then says who is in it.
func (s *Seat) back(asking context.Context) {
	for {
		ctx, cancel := context.WithTimeout(asking, joinTimeout)
		sid, err := s.client.RoomSID(ctx, s.name)
		cancel()
		if err == nil {
			s.mu.Lock()
			current := asking.Err() == nil
			if current {
				s.away, s.sid = false, sid
			}
			s.mu.Unlock()
			if current {
				s.hearAgain()
				s.people()
			}
			return
		}
		select {
		case <-asking.Done():
			return
		case <-time.After(askAgain):
			s.log.Warn("call notes: ask LiveKit which room the call is in", "error", err)
		}
	}
}

// roomOver tells a room that closed from a seat that lost it.
func roomOver(r lkproto.DisconnectReason) bool {
	return r == lkproto.DisconnectReason_ROOM_CLOSED || r == lkproto.DisconnectReason_ROOM_DELETED || r == lkproto.DisconnectReason_CLIENT_INITIATED
}

// RoomSID names this life of the room, another once everyone has left and the call starts again.
func (s *Seat) RoomSID() string {
	s.mu.Lock()
	sid := s.sid
	s.mu.Unlock()
	if sid != "" {
		return sid
	}
	return s.room.SID()
}

// People is who is in the room now, without hidden listeners.
func (s *Seat) People() []Person {
	var out []Person
	for _, p := range s.room.GetRemoteParticipants() {
		if !livekit.IsListener(p.Identity()) {
			out = append(out, Person{UserID: p.Identity(), Connection: p.SID()})
		}
	}
	return out
}

// Hear subscribes to a connection's microphone, or stops: until then LiveKit sends none of it here.
func (s *Seat) Hear(connection string, on bool) {
	s.mu.Lock()
	if on {
		s.hearing[connection] = true
	}
	if !on {
		delete(s.hearing, connection)
	}
	s.mu.Unlock()
	rp := s.room.GetParticipantBySID(connection)
	if rp == nil {
		return
	}
	for _, t := range rp.TrackPublications() {
		if pub, ok := t.(*lksdk.RemoteTrackPublication); ok {
			s.subscribe(pub, on)
		}
	}
}

// Close leaves the room.
func (s *Seat) Close() {
	s.leave()
	s.room.Disconnect()
	// A reconnect that completed meanwhile asks again.
	s.leave()
}

func (s *Seat) hears(connection string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hearing[connection]
}

func (s *Seat) hearAgain() {
	s.mu.Lock()
	connections := make([]string, 0, len(s.hearing))
	for c := range s.hearing {
		connections = append(connections, c)
	}
	s.mu.Unlock()
	for _, c := range connections {
		if s.hears(c) {
			s.Hear(c, true)
		}
	}
}

func (s *Seat) published(pub *lksdk.RemoteTrackPublication, rp *lksdk.RemoteParticipant) {
	if s.hears(rp.SID()) {
		s.subscribe(pub, true)
	}
}

func (s *Seat) subscribe(pub *lksdk.RemoteTrackPublication, on bool) {
	if pub.Source() != lkproto.TrackSource_MICROPHONE {
		return
	}
	if err := pub.SetSubscribed(on); err != nil {
		s.log.Warn("call notes: change what the note taker hears", "on", on, "error", err)
	}
}

func (s *Seat) subscribed(track *webrtc.TrackRemote, pub *lksdk.RemoteTrackPublication, rp *lksdk.RemoteParticipant) {
	if pub.Source() != lkproto.TrackSource_MICROPHONE || track.Codec().MimeType != webrtc.MimeTypeOpus {
		return
	}
	logging.Go(s.log, "notetaker.read", func() {
		for {
			pkt, _, err := track.ReadRTP()
			if err != nil {
				return
			}
			// Unsubscribing takes a moment to reach LiveKit, so what still arrives is dropped here.
			if connection := rp.SID(); len(pkt.Payload) > 0 && s.hears(connection) {
				s.ev.Sound(connection, Packet{Seq: pkt.SequenceNumber, Opus: bytes.Clone(pkt.Payload)})
			}
		}
	})
}

// Ogg wraps packets as one Ogg Opus file, which transcription services take, without decoding them.
func Ogg(packets []Packet) ([]byte, error) {
	var buf bytes.Buffer
	w, err := oggwriter.NewWith(&buf, 48000, 2)
	if err != nil {
		return nil, fmt.Errorf("write ogg header: %w", err)
	}
	for i, p := range packets {
		// The timestamps close the gaps silence left, which hold nothing to write down.
		if err := w.WriteRTP(&rtp.Packet{Header: rtp.Header{SequenceNumber: uint16(i), Timestamp: uint32(i) * 960}, Payload: p.Opus}); err != nil { //nolint:gosec // both wrap by design
			return nil, fmt.Errorf("write ogg packet: %w", err)
		}
	}
	if err := w.Close(); err != nil {
		return nil, fmt.Errorf("close ogg: %w", err)
	}
	return buf.Bytes(), nil
}
