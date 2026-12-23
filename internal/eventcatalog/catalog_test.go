package eventcatalog

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/permissions"
)

func TestAllTopics_NoDuplicates_SortedAndPopulated(t *testing.T) {
	topics := AllTopics()
	require.NotEmpty(t, topics)

	seen := map[string]bool{}
	for i, topic := range topics {
		assert.False(t, seen[topic], "duplicate topic %q", topic)
		seen[topic] = true
		if i > 0 {
			assert.Less(t, topics[i-1], topic, "topics must be sorted")
		}
	}
}

// A new event is heard by no integration until someone names the permission that covers it.
func TestPermissions_NameOneForEveryTopic(t *testing.T) {
	grantable := permissions.AllActions()
	var rows []string
	for action, topics := range permissionTopics {
		assert.Contains(t, grantable, action, "an integration can never be given it, so it would never hear %v", topics)
		rows = append(rows, topics...)
	}
	slices.Sort(rows)
	assert.Equal(t, AllTopics(), rows, "every topic is in permissionTopics (permissions.go) once, under the permission that reads the same thing over the API")
}
