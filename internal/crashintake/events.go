package crashintake

import (
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
)

// Topics published for error groups (ADR 0226).
const (
	TopicGroupCreated = "error.group_created"
	TopicGroupUpdated = "error.group_updated"
)

// Topics returns every topic the crash intake publishes.
func Topics() []eventbus.Topic {
	return []eventbus.Topic{
		{Name: TopicGroupCreated, Payload: GroupEvent{}},
		{Name: TopicGroupUpdated, Payload: GroupEvent{}},
	}
}

// GroupEvent is every error.* payload; it carries the group's title, never the event's frames or tags (ADR 0044:
// fields are additive-only).
type GroupEvent struct {
	GroupID   string `json:"group_id"`
	StackID   string `json:"stack_id"`
	ProjectID string `json:"project_id,omitempty" jsonschema:"The stack's project; empty for an instance stack."`
	Title     string `json:"title"`
	Status    string `json:"status" enum:"open,resolved,archived"`
	Count     int64  `json:"count" jsonschema:"Events the group has taken so far."`
	TicketID  string `json:"ticket_id,omitempty" jsonschema:"The ticket the group opened, when its stack has a project."`
	ActorID   string `json:"actor_id,omitempty" jsonschema:"Who changed the status; empty when an event raised the count."`
}

func groupEvent(topic string, g *Group, projectID, actorID string) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: topic, Payload: GroupEvent{GroupID: g.ID, StackID: g.StackID, ProjectID: projectID, Title: g.Title,
		Status: g.Status, Count: g.Count, TicketID: g.TicketID, ActorID: actorID}}
}
