package automations

import (
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
)

// TopicChanged is any change to an automation, its versions or its workspace's secrets.
const TopicChanged = "automation.changed"

// Topics declares each topic with its payload.
func Topics() []eventbus.Topic {
	return []eventbus.Topic{{Name: TopicChanged, Payload: ChangedEvent{}}}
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
