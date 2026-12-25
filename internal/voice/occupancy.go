package voice

import (
	"sort"
	"sync"
	"time"

	"github.com/otal-labs/nexul/internal/livekit"
	"github.com/otal-labs/nexul/internal/platform/wake"
)

// connectGrace is how long a join LiveKit has not seen yet stays an occupant through a reconciliation poll.
const connectGrace = 45 * time.Second

// occupancyStore is voice's in-memory conversationID -> occupant-set map (ephemeral, no DB writes).
type occupancyStore struct {
	mu         sync.Mutex
	rooms      map[string]map[string]Occupant // conversationID -> identity -> Occupant
	connecting map[string]map[string]joining  // conversationID -> identity -> their last join
	// joined wakes the reconciliation poll, which sleeps while nobody is in a call.
	joined wake.Broadcast
}

// joining is a join a poll may not list yet: a token minted at at or, once seen, LiveKit's word at at that they are in.
type joining struct {
	at   time.Time
	seen bool
}

func newOccupancyStore() *occupancyStore {
	return &occupancyStore{rooms: map[string]map[string]Occupant{}, connecting: map[string]map[string]joining{}}
}

// join adds/updates one occupant, returning the room's new full list and whether membership actually changed;
// a lobby listener is not an occupant (ADR 0175), so every feed that reaches the store skips it here.
func (s *occupancyStore) join(room string, o Occupant, j joining) ([]Occupant, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if livekit.IsListener(o.Identity) {
		return snapshotRoom(s.rooms[room]), false
	}
	if s.connecting[room] == nil {
		s.connecting[room] = map[string]joining{}
	}
	s.connecting[room][o.Identity] = j
	occupants, ok := s.rooms[room]
	if !ok {
		occupants = map[string]Occupant{}
		s.rooms[room] = occupants
	}
	if existing, ok := occupants[o.Identity]; ok && existing == o {
		return snapshotRoom(occupants), false
	}
	occupants[o.Identity] = o
	s.joined.Notify()
	return snapshotRoom(occupants), true
}

// hungUp is leave for a connection LiveKit saw end. Someone joining from another device is sent out of the call on the
// first one before they are in it on the second, so a join still connecting keeps them.
func (s *occupancyStore) hungUp(room, identity string, now time.Time) ([]Occupant, bool) {
	s.mu.Lock()
	j, connecting := s.connecting[room][identity]
	s.mu.Unlock()
	if connecting && !j.seen && now.Sub(j.at) <= connectGrace {
		return nil, false
	}
	return s.leave(room, identity)
}

// leave removes one occupant, dropping the room entirely once it's empty.
func (s *occupancyStore) leave(room, identity string) ([]Occupant, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	occupants, ok := s.rooms[room]
	if !ok {
		return nil, false
	}
	if _, ok := occupants[identity]; !ok {
		return snapshotRoom(occupants), false
	}
	delete(occupants, identity)
	delete(s.connecting[room], identity)
	remaining := snapshotRoom(occupants)
	if len(occupants) == 0 {
		delete(s.rooms, room)
	}
	return remaining, true
}

// clear empties one room outright (room_finished), reporting whether it had any tracked occupants to clear.
func (s *occupancyStore) clear(room string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.rooms[room]; !ok {
		return false
	}
	delete(s.rooms, room)
	delete(s.connecting, room)
	return true
}

// room returns one room's current occupant list.
func (s *occupancyStore) room(conversationID string) []Occupant {
	s.mu.Lock()
	defer s.mu.Unlock()
	return snapshotRoom(s.rooms[conversationID])
}

// snapshot feeds the initial-render endpoint (GET /api/voice/occupancy).
func (s *occupancyStore) snapshot() map[string][]Occupant {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string][]Occupant, len(s.rooms))
	for room, occupants := range s.rooms {
		out[room] = snapshotRoom(occupants)
	}
	return out
}

// isEmpty reports whether any room currently has tracked occupants.
func (s *occupancyStore) isEmpty() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.rooms) == 0
}

// reconcile replaces state from a LiveKit listing whose reading began at asked, returning the conversation IDs that
// actually changed; a join the listing may be too old for is kept, so a poll during a connect empties no room.
func (s *occupancyStore) reconcile(rooms map[string][]Occupant, asked, now time.Time) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := make(map[string]map[string]Occupant, len(rooms))
	for room, occupants := range rooms {
		next[room] = map[string]Occupant{}
		for _, o := range occupants {
			if !livekit.IsListener(o.Identity) {
				next[room][o.Identity] = o
			}
		}
	}
	s.keepConnecting(next, asked, now)
	var changed []string
	for room, occupants := range next {
		if !equalRooms(s.rooms[room], occupants) {
			changed = append(changed, room)
		}
	}
	for room := range s.rooms {
		if _, ok := next[room]; !ok {
			changed = append(changed, room)
		}
	}
	s.rooms = make(map[string]map[string]Occupant, len(next))
	for room, occupants := range next {
		if len(occupants) > 0 {
			s.rooms[room] = occupants
		}
	}
	return changed
}

// keepConnecting adds to next each join it does not list yet: one still connecting until connectGrace runs out, and one
// LiveKit told of since the listing was asked for.
func (s *occupancyStore) keepConnecting(next map[string]map[string]Occupant, asked, now time.Time) {
	for room, ids := range s.connecting {
		for id, j := range ids {
			o, tracked := s.rooms[room][id]
			over := now.Sub(j.at) > connectGrace
			if j.seen {
				over = j.at.Before(asked)
			}
			if !tracked || over {
				delete(ids, id)
				continue
			}
			// One listed while they connect may be there from the device they are leaving, so their join stays noted.
			if _, listed := next[room][id]; listed {
				continue
			}
			if next[room] == nil {
				next[room] = map[string]Occupant{}
			}
			next[room][id] = o
		}
		if len(ids) == 0 {
			delete(s.connecting, room)
		}
	}
}

func snapshotRoom(occupants map[string]Occupant) []Occupant {
	out := make([]Occupant, 0, len(occupants))
	for _, o := range occupants {
		out = append(out, o)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Identity < out[j].Identity })
	return out
}

func equalRooms(a, b map[string]Occupant) bool {
	if len(a) != len(b) {
		return false
	}
	for id, o := range a {
		if b[id] != o {
			return false
		}
	}
	return true
}
