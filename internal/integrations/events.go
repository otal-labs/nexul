package integrations

import (
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
)

// TopicPermissionsChanged is an install given other scopes, which changes what its token may do and what it hears.
const TopicPermissionsChanged = "integration.permissions_changed"

// Topics declares each topic with its payload.
func Topics() []eventbus.Topic {
	return []eventbus.Topic{{Name: TopicPermissionsChanged, Payload: PermissionsChangedEvent{}}}
}

// PermissionsChangedEvent names the install, what it holds now and who decided it.
type PermissionsChangedEvent struct {
	InstallID string  `json:"install_id"`
	Scopes    []Scope `json:"scopes" jsonschema:"Every permission it holds now, the reads its writes imply included."`
	ActorID   string  `json:"actor_id"`
}

func permissionsChanged(installID, actorID string, scopes []Scope) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicPermissionsChanged, Payload: PermissionsChangedEvent{InstallID: installID, Scopes: scopes, ActorID: actorID}}
}
