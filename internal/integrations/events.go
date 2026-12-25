package integrations

import (
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
)

// TopicPermissionsChanged is an install given other scopes, which changes what its token may do and what it hears.
const TopicPermissionsChanged = "integration.permissions_changed"

// TopicDeliveriesRetried is an install's failed deliveries put in line to be sent again.
const TopicDeliveriesRetried = "integration.deliveries_retried"

// TopicChanged is an install added or removed, or the events it is sent picked anew.
const TopicChanged = "integration.changed"

// TopicPrivateTargetsChanged is the Owner's switch for outbound posts to a private network turned on or off.
const TopicPrivateTargetsChanged = "instance.private_targets_changed"

// Topics declares each topic with its payload.
func Topics() []eventbus.Topic {
	return []eventbus.Topic{
		{Name: TopicPermissionsChanged, Payload: PermissionsChangedEvent{}},
		{Name: TopicChanged, Payload: ChangedEvent{}, Description: "An integration was added or removed, or an event was added to or taken from the ones it is sent."},
		{Name: TopicPrivateTargetsChanged, Payload: PrivateTargetsChangedEvent{}, Description: "The Owner let webhooks and notification destinations reach a private network, or stopped them."},
		{Name: TopicDeliveriesRetried, Payload: DeliveriesRetriedEvent{}, Description: "Someone had an integration's failed deliveries sent again. How each then goes publishes nothing."},
	}
}

// PermissionsChangedEvent names the install, what it holds now and who decided it.
type PermissionsChangedEvent struct {
	InstallID string  `json:"install_id"`
	Scopes    []Scope `json:"scopes" jsonschema:"Every permission it holds now, the reads its writes imply included."`
	ActorID   string  `json:"actor_id"`
}

// ChangedEvent names the install and who changed it, and holds neither its address nor its secret.
type ChangedEvent struct {
	InstallID string `json:"install_id"`
	ActorID   string `json:"actor_id"`
}

func changed(installID, actorID string) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicChanged, Payload: ChangedEvent{InstallID: installID, ActorID: actorID}}
}

// PrivateTargetsChangedEvent is the switch as it is now.
type PrivateTargetsChangedEvent struct {
	Enabled bool `json:"enabled"`
}

func privateTargetsChanged(on bool) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicPrivateTargetsChanged, Payload: PrivateTargetsChangedEvent{Enabled: on}}
}

// DeliveriesRetriedEvent names the install and who asked.
type DeliveriesRetriedEvent struct {
	InstallID string `json:"install_id"`
	ActorID   string `json:"actor_id"`
}

func permissionsChanged(installID, actorID string, scopes []Scope) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicPermissionsChanged, Payload: PermissionsChangedEvent{InstallID: installID, Scopes: scopes, ActorID: actorID}}
}
