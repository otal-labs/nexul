package automations

import (
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
)

// TopicChanged is any change to an automation, its versions or its workspace's secrets.
const TopicChanged = "automation.changed"

// TopicEventSkipped is an automation that went on past an event it could not read, once until it handles one again.
const TopicEventSkipped = "automation.event_skipped"

// TopicHostChanged is an automations host enrolled or removed, which puts its automations back on the instance's own.
const TopicHostChanged = "automation.host_changed"

// Topics declares each topic with its payload.
func Topics() []eventbus.Topic {
	return []eventbus.Topic{{Name: TopicChanged, Payload: ChangedEvent{}}, {Name: TopicEventSkipped, Payload: EventSkippedEvent{}},
		{Name: TopicHostChanged, Payload: HostChangedEvent{}, Description: "An automations host was enrolled, or removed, which puts its automations back on the instance's own host."}}
}

// EventSkippedEvent names the automation and the first event it went on without; its reason is on the failed event.
type EventSkippedEvent struct {
	WorkspaceID  string `json:"workspace_id"`
	AutomationID string `json:"automation_id"`
	Name         string `json:"name" jsonschema:"The automation's name."`
	EventID      string `json:"event_id"`
	EventTopic   string `json:"event_topic"`
}

// ChangedEvent names what changed and never holds code, a config value, a secret or its name.
type ChangedEvent struct {
	WorkspaceID  string `json:"workspace_id"`
	AutomationID string `json:"automation_id,omitempty" jsonschema:"The automation made, changed or deleted; empty when the workspace's secrets changed."`
	ActorID      string `json:"actor_id,omitempty" jsonschema:"Who changed it; empty when its own code did as it connected."`
}

func changed(workspaceID, automationID, actorID string) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicChanged, Payload: ChangedEvent{WorkspaceID: workspaceID, AutomationID: automationID, ActorID: actorID}}
}

// HostChangedEvent names a host and the machine it is filed under, which decides who sees it.
type HostChangedEvent struct {
	HostID  string `json:"host_id"`
	Machine string `json:"machine" jsonschema:"The machine the host is filed under, by name; it may be one Nexul has no runner on."`
}

func hostChanged(h *Host) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicHostChanged, Payload: HostChangedEvent{HostID: h.ID, Machine: h.Machine}}
}
