package exports

import (
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
)

// TopicCompleted is an export's zip written and ready to download; TopicFailed is an export that stopped. The live
// socket pushes both to the export's creator alone.
const (
	TopicCompleted = "export.completed"
	TopicFailed    = "export.failed"
)

// Event carries the export as the Export page lists it.
type Event struct {
	// UserID is the person who started the export, the only one the frame reaches.
	UserID      string `json:"user_id"`
	WorkspaceID string `json:"workspace_id"`
	Export      Export `json:"export"`
}

// Topics lists the topics this domain publishes, with their payload types.
func Topics() []eventbus.Topic {
	return []eventbus.Topic{{Name: TopicCompleted, Payload: Event{}}, {Name: TopicFailed, Payload: Event{}}}
}

func event(topic string, e *Export) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: topic, Payload: Event{UserID: e.CreatedBy, WorkspaceID: e.WorkspaceID, Export: *e}}
}
