package secretscan

import "github.com/otal-labs/nexul/internal/platform/eventbus"

const (
	// TopicFound is a push that added secrets no earlier scan of the repository recorded; it tells the project's managers.
	TopicFound = "secret_scan.found"
	// TopicChanged is a repository's scan turned on or off, or a finding dismissed or restored.
	TopicChanged = "secret_scan.changed"
	// TopicPush is the push the scan consumes, published by gitprovider; named here so the domain stays apart from it.
	TopicPush = "git.push"
)

// Topics declares each topic with its payload.
func Topics() []eventbus.Topic {
	return []eventbus.Topic{
		{Name: TopicFound, Payload: FoundEvent{}},
		{Name: TopicChanged, Payload: ChangedEvent{}},
	}
}

// FoundEvent counts what one push added, never a file, a line or a value.
type FoundEvent struct {
	ProjectID string `json:"project_id" jsonschema:"The project the repository is attached to."`
	Owner     string `json:"owner"`
	Repo      string `json:"repo"`
	Commit    string `json:"commit" jsonschema:"The head of the push that added them."`
	Found     int    `json:"found" jsonschema:"How many new findings the push added."`
	Held      int    `json:"held" jsonschema:"How many of them are values this instance holds, which are certain."`
}

// ChangedEvent names the repository whose scan or findings changed, for a reader to refetch.
type ChangedEvent struct {
	ProjectID string `json:"project_id"`
	Owner     string `json:"owner"`
	Repo      string `json:"repo"`
}
