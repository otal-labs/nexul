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
	rooms      map[string]map[string]Occupant  // conversationID -> identity -> Occupant
	connecting map[string]map[string]time.Time // conversationID -> identity -> when its token was minted
	// joined wakes the reconciliation poll, which sleeps while nobody is in a call.
	joined wake.Broadcast
}

func newOccupancyStore() *occupancyStore {
	return &occupancyStore{rooms: map[string]map[string]Occupant{}, connecting: map[string]map[string]time.Time{}}
}

// joinConnecting is join for a token just minted, kept through polls until LiveKit lists it or connectGrace passes.
func (s *occupancyStore) joinConnecting(room string, o Occupant, at time.Time) ([]Occupant, bool) {
	occupants, changed := s.join(room, o)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.rooms[room][o.Identity]; ok {
		if s.connecting[room] == nil {
			s.connecting[room] = map[string]time.Time{}
		}
		s.connecting[room][o.Identity] = at
	}
	return occupants, changed
}

// join adds/updates one occupant, returning the room's new full list and whether membership actually changed;
// a lobby listener is not an occupant (ADR 0175), so every feed that reaches the store skips it here.
func (s *occupancyStore) join(room string, o Occupant) ([]Occupant, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if livekit.IsListener(o.Identity) {
		return snapshotRoom(s.rooms[room]), false
	}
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

// reconcile replaces state from a fresh LiveKit snapshot taken at now, returning the conversation IDs that actually
// changed; a join still connecting is kept for connectGrace, so a poll during a connect empties no room.
func (s *occupancyStore) reconcile(rooms map[string][]Occupant, now time.Time) []string {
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
	s.keepConnecting(next, now)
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

// keepConnecting adds to next each optimistic join LiveKit does not list yet, until connectGrace runs out.
func (s *occupancyStore) keepConnecting(next map[string]map[string]Occupant, now time.Time) {
	for room, ids := range s.connecting {
		for id, at := range ids {
			_, listed := next[room][id]
			o, tracked := s.rooms[room][id]
			if listed || !tracked || now.Sub(at) > connectGrace {
				delete(ids, id)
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
