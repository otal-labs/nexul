package toolservers

import (
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
)

// TopicChanged names an outside MCP server added, changed or removed, or a play whose servers changed.
const TopicChanged = "play.mcp_servers_changed"

// Topics is what the domain publishes.
func Topics() []eventbus.Topic {
	return []eventbus.Topic{{Name: TopicChanged, Payload: ChangedEvent{}, Description: "A workspace's outside MCP servers, or the ones a play lists, changed."}}
}

// ChangedEvent is the play.mcp_servers_changed payload; it never names an address or a key.
type ChangedEvent struct {
	WorkspaceID string `json:"workspace_id"`
	ServerID    string `json:"server_id,omitempty" jsonschema:"The server; empty when a play's list changed."`
	PlayID      string `json:"play_id,omitempty" jsonschema:"The play whose list changed; empty for a server."`
}

func changed(e ChangedEvent) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicChanged, Payload: e}
}
