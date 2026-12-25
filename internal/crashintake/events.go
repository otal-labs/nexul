package crashintake

import (
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
)

// Topics published for error groups (ADR 0226).
const (
	TopicGroupCreated = "error.group_created"
	TopicGroupUpdated = "error.group_updated"
	// TopicGroupRegressed is a resolved group seen again under a deploy that went live after it was resolved (ADR 0237).
	TopicGroupRegressed = "error.regressed"
	// TopicTrackingChanged is a stack's error tracking turned on or off.
	TopicTrackingChanged = "error.tracking_changed"
)

// Topics returns every topic the crash intake publishes.
func Topics() []eventbus.Topic {
	return []eventbus.Topic{
		{Name: TopicGroupCreated, Payload: GroupEvent{}},
		{Name: TopicGroupUpdated, Payload: GroupEvent{}},
		{Name: TopicGroupRegressed, Payload: GroupEvent{}},
		{Name: TopicTrackingChanged, Payload: TrackingChangedEvent{}, Description: "A stack's error tracking was turned on or off; the event holds no address to send errors to."},
	}
}

// TrackingChangedEvent is the error.tracking_changed payload.
type TrackingChangedEvent struct {
	StackID   string `json:"stack_id"`
	ProjectID string `json:"project_id,omitempty" jsonschema:"The stack's project; empty for an instance stack."`
	Enabled   bool   `json:"enabled"`
}

// GroupEvent is every payload about an error group; it carries the group's title, never the event's frames or tags (ADR 0044:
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
	DeployID  string `json:"deploy_id,omitempty" jsonschema:"On error.regressed, the deploy the group came back under."`
	Commit    string `json:"commit,omitempty" jsonschema:"On error.regressed, the commit that deploy built, the suspect."`
}

func groupEvent(topic string, g *Group, projectID, actorID string) eventbus.OutboxEvent {
	p := GroupEvent{GroupID: g.ID, StackID: g.StackID, ProjectID: projectID, Title: g.Title, Status: g.Status, Count: g.Count,
		TicketID: g.TicketID, ActorID: actorID}
	if topic == TopicGroupRegressed {
		p.DeployID, p.Commit = g.RegressedIn.ID, g.RegressedIn.Commit
	}
	return eventbus.OutboxEvent{ID: ids.New(), Topic: topic, Payload: p}
}
