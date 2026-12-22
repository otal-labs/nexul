package newservice

import "github.com/otal-labs/nexul/internal/platform/eventbus"

// TopicChanged is a service being started from a template repository that moved a step, or was dismissed.
const TopicChanged = "new_service.changed"

// Topics declares each topic with its payload.
func Topics() []eventbus.Topic {
	return []eventbus.Topic{{Name: TopicChanged, Payload: ChangedEvent{}}}
}

// ChangedEvent carries no answer and no reason: they name repositories and hostnames its readers may not see.
type ChangedEvent struct {
	ID        string `json:"id"`
	ProjectID string `json:"project_id"`
	UserID    string `json:"user_id" jsonschema:"Whose it is, the only person who sees it."`
	Action    string `json:"action" enum:"started,moved,failed,finished,dismissed" jsonschema:"What happened: it was started, a step began or ended, a step failed, every step is done, or its person dismissed it."`
	Done      int    `json:"done" jsonschema:"How many of its steps are done."`
	Steps     int    `json:"steps" jsonschema:"How many steps it has."`
}
