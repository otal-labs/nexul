package stacksync

import "github.com/otal-labs/nexul/internal/platform/eventbus"

const (
	// TopicChanged is anything that happened to a project's sync; Action says what.
	TopicChanged = "stack_sync.changed"
	// TopicPush is the push the sync waits on, published by gitprovider; named here so the domain stays apart from it.
	TopicPush = "git.push"
)

// Topics declares each topic with its payload.
func Topics() []eventbus.Topic {
	return []eventbus.Topic{{Name: TopicChanged, Payload: ChangedEvent{}}}
}

// ChangedEvent never names a stack, a hostname or a line of the file: its readers may not see every stack.
type ChangedEvent struct {
	ProjectID   string `json:"project_id"`
	Action      string `json:"action" enum:"saved,removed,compared,failed,stopped,applied" jsonschema:"What happened: its settings saved or removed, a push compared, a comparison or an apply that failed, the sync switched off because who switched it on may no longer change the stacks, or the file applied."`
	Differences int    `json:"differences" jsonschema:"How many differences are left between the file and Nexul."`
	Applied     int    `json:"applied" jsonschema:"How many changes an apply made."`
	ActorID     string `json:"actor_id,omitempty" jsonschema:"Who saved, removed or applied it; empty for a push."`
}
