package searchindex

import "github.com/otal-labs/nexul/internal/platform/eventbus"

// TopicChanged says the setting was saved or removed, or the index moved on.
const TopicChanged = "instance.search_index_changed"

// Topics lists every topic this package publishes.
func Topics() []eventbus.Topic {
	return []eventbus.Topic{{Name: TopicChanged, Payload: ChangedEvent{}, Description: "Search by meaning was set up, changed or removed, or its index moved on."}}
}

// ChangedEvent is the instance.search_index_changed payload; the address, its key and the counts are the Owner's to read.
type ChangedEvent struct {
	State     string `json:"state" enum:"off,filling,ready,full,failing" jsonschema:"off without an address, filling while texts wait to be sent, ready when none does, full at the index's limit, failing while the address does not answer."`
	ChangedBy string `json:"changed_by" jsonschema:"The account that saved or removed the setting; empty when the index moved on by itself."`
}
