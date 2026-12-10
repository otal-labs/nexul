package voice

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// huddle is one call running in a thread's own room (ADR 0289); what runs is read from occupancy, which LiveKit
// reconciles, so this only remembers its start and its people for the closing line.
type huddle struct {
	startedBy string
	startedAt time.Time
	people    map[string]string // identity -> name, everyone who was in it
}

type huddleStore struct {
	mu      sync.Mutex
	running map[string]*huddle // conversationID -> huddle
}

// attend adds occupants to conversationID's huddle, reporting whether one runs there.
func (s *huddleStore) attend(conversationID string, occupants []Occupant) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, ok := s.running[conversationID]
	if !ok {
		return false
	}
	for _, o := range occupants {
		h.people[o.Identity] = o.Name
	}
	return true
}

// start records a huddle with occupants as its first people, unless one already runs.
func (s *huddleStore) start(conversationID string, occupants []Occupant, now time.Time) (huddle, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.running[conversationID]; ok {
		return huddle{}, false
	}
	h := &huddle{startedBy: occupants[0].Identity, startedAt: now, people: map[string]string{}}
	for _, o := range occupants {
		h.people[o.Identity] = o.Name
	}
	s.running[conversationID] = h
	return *h, true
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

// HasHuddle reports whether a huddle runs in conversationID's thread.
func (s *Service) HasHuddle(conversationID string) bool {
	s.huddles.mu.Lock()
	defer s.huddles.mu.Unlock()
	_, ok := s.huddles.running[conversationID]
	return ok
}

// InCall reports whether anyone is in conversationID's room, by occupancy, which survives a poll or a restart.
func (s *Service) InCall(conversationID string) bool {
	return len(s.occupancy.room(conversationID)) > 0
}

// CloseGoneRooms ends the call of every occupied room whose conversation is gone, such as the thread of a deleted
// ticket or doc, which goes by cascade without a conversation event.
func (s *Service) CloseGoneRooms(ctx context.Context) error {
	for room := range s.occupancy.snapshot() {
		_, err := s.conversations.IsVoiceChannel(ctx, room)
		if err == nil {
			continue
		}
		if !errors.Is(err, apperrs.ErrNotFound) {
			return fmt.Errorf("check room %s still has its conversation: %w", room, err)
		}
		if err := s.CloseRoom(ctx, room); err != nil {
			return err
		}
	}
	return nil
}

// huddleChanged follows every occupancy publish: a room that is no voice channel starts a huddle with its first
// occupants, and an empty room ends it.
func (s *Service) huddleChanged(ctx context.Context, room string, occupants []Occupant, membersOnly bool) error {
	if len(occupants) > 0 {
		if s.huddles.attend(room, occupants) {
			return nil
		}
		voiceChannel, err := s.conversations.IsVoiceChannel(ctx, room)
		if errors.Is(err, apperrs.ErrNotFound) || voiceChannel {
			return nil
		}
		if err != nil {
			return fmt.Errorf("check room %s is a voice channel: %w", room, err)
		}
		h, started := s.huddles.start(room, occupants, s.now().UTC())
		if !started {
			return nil
		}
		return s.bus.Publish(ctx, TopicHuddleStarted, HuddleStartedEvent{
			ConversationID: room, StartedBy: h.startedBy, StartedAt: h.startedAt, MembersOnly: membersOnly,
		})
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
