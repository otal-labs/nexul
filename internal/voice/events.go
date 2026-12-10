package voice

import (
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// TopicOccupancyChanged is published whenever a voice channel's occupants change, from either feed.
const TopicOccupancyChanged = "voice.occupancy.changed"

// Topics returns every topic the voice domain publishes.
func Topics() []eventbus.Topic {
	return []eventbus.Topic{
		{Name: TopicOccupancyChanged, Payload: OccupancyChangedEvent{}},
		{Name: TopicHuddleStarted, Payload: HuddleStartedEvent{}},
		{Name: TopicHuddleEnded, Payload: HuddleEndedEvent{}},
	}
}

// OccupancyChangedEvent is TopicOccupancyChanged's payload: the full occupant list, replacing the consumer's view.
type OccupancyChangedEvent struct {
	ConversationID string     `json:"conversation_id"`
	Occupants      []Occupant `json:"occupants"`
	MembersOnly    bool       `json:"members_only,omitempty" jsonschema:"Set on a private voice channel's call, which is never delivered to integrations or automations."`
}

// TopicHuddleStarted and TopicHuddleEnded bracket a call in a thread's own room (ADR 0289).
const (
	TopicHuddleStarted = "voice.huddle.started"
	TopicHuddleEnded   = "voice.huddle.ended"
)

// HuddleStartedEvent is TopicHuddleStarted's payload: the first join of a call in a thread.
type HuddleStartedEvent struct {
	ConversationID string    `json:"conversation_id"`
	StartedBy      string    `json:"started_by"`
	StartedAt      time.Time `json:"started_at"`
	MembersOnly    bool      `json:"members_only,omitempty" jsonschema:"Set on a private conversation's huddle, which is never delivered to integrations or automations."`
}

// HuddleEndedEvent is TopicHuddleEnded's payload: the last person left, with everyone who was in the call.
type HuddleEndedEvent struct {
	ConversationID string     `json:"conversation_id"`
	StartedBy      string     `json:"started_by"`
	StartedAt      time.Time  `json:"started_at"`
	EndedAt        time.Time  `json:"ended_at"`
	People         []Occupant `json:"people"`
	MembersOnly    bool       `json:"members_only,omitempty" jsonschema:"Set on a private conversation's huddle, which is never delivered to integrations or automations."`
}
