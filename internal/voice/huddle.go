package voice

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// huddle is one call running in a thread's own room (ADR 0289); kept in memory like occupancy, so a restart mid-call
// loses its closing line.
type huddle struct {
	startedBy string
	startedAt time.Time
	people    map[string]string // identity -> name, everyone who was in it
}

type huddleStore struct {
	mu      sync.Mutex
	running map[string]*huddle // conversationID -> huddle
}

// start records userID in conversationID's huddle, reporting whether this join started it.
func (s *huddleStore) start(conversationID, userID, name string, now time.Time) (huddle, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, ok := s.running[conversationID]
	if !ok {
		h = &huddle{startedBy: userID, startedAt: now, people: map[string]string{}}
		s.running[conversationID] = h
	}
	h.people[userID] = name
	return *h, !ok
}

// attend adds whoever is in a running huddle's room to its people; a room that is no huddle is left alone.
func (s *huddleStore) attend(conversationID string, occupants []Occupant) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, ok := s.running[conversationID]
	if !ok {
		return
	}
	for _, o := range occupants {
		h.people[o.Identity] = o.Name
	}
}

// HasHuddle reports whether a call runs in conversationID's thread, so deleting it or leaving it ends that part too.
func (s *Service) HasHuddle(conversationID string) bool {
	s.huddles.mu.Lock()
	defer s.huddles.mu.Unlock()
	_, ok := s.huddles.running[conversationID]
	return ok
}

// end removes conversationID's huddle, if one runs.
func (s *huddleStore) end(conversationID string) (huddle, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, ok := s.running[conversationID]
	if !ok {
		return huddle{}, false
	}
	delete(s.running, conversationID)
	return *h, true
}

// huddleChanged follows every occupancy publish: people in the room join its huddle, and an empty room ends it.
func (s *Service) huddleChanged(ctx context.Context, room string, occupants []Occupant, membersOnly bool) error {
	if len(occupants) > 0 {
		s.huddles.attend(room, occupants)
		return nil
	}
	h, ok := s.huddles.end(room)
	if !ok {
		return nil
	}
	people := make([]Occupant, 0, len(h.people))
	for id, name := range h.people {
		people = append(people, Occupant{Identity: id, Name: name})
	}
	sort.Slice(people, func(i, j int) bool { return people[i].Identity < people[j].Identity })
	return s.bus.Publish(ctx, TopicHuddleEnded, HuddleEndedEvent{
		ConversationID: room, StartedBy: h.startedBy, StartedAt: h.startedAt, EndedAt: s.now().UTC(), People: people, MembersOnly: membersOnly,
	})
}

// Line is the closing line a huddle leaves in its thread: how long it ran and who was in it.
func (e HuddleEndedEvent) Line() string {
	names := make([]string, 0, len(e.People))
	for _, p := range e.People {
		names = append(names, p.Name)
	}
	return fmt.Sprintf("Huddle ended · %s · %s", huddleLength(e.EndedAt.Sub(e.StartedAt)), strings.Join(names, ", "))
}

func huddleLength(d time.Duration) string {
	minutes := int(d.Round(time.Minute).Minutes())
	switch {
	case minutes < 1:
		return "under a minute"
	case minutes < 60:
		return fmt.Sprintf("%d min", minutes)
	}
	return fmt.Sprintf("%d h %d min", minutes/60, minutes%60)
}
