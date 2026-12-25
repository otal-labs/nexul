package connectors

import (
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
)

// TopicChanged is a connector connected or disconnected, or its app registration or private key saved or removed; only
// open pages follow it.
const TopicChanged = "connector.changed"

// Topics returns every topic the connectors domain publishes.
func Topics() []eventbus.Topic {
	return []eventbus.Topic{
		{Name: TopicChanged, Payload: ChangedEvent{}, Description: "A connector was connected or disconnected, or its app registration or private key was saved or removed. It never holds a credential."},
	}
}

// ChangedEvent names the connector and never what was stored.
type ChangedEvent struct {
	ConnectorID string `json:"connector_id" jsonschema:"The connector, such as github or cloudflare."`
}

func changed(connectorID string) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicChanged, Payload: ChangedEvent{ConnectorID: connectorID}}
}
