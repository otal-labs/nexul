package eventcatalog

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/otal-labs/nexul/internal/platform/permissions"
)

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
