package integrations

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/eventcatalog"
)

func TestPublishCatalog_OnAFreshDatabase_SeedsEveryTopicAsVersionOne(t *testing.T) {
	schemas := eventcatalog.Schemas()
	svc := newTestServiceWithOwner(newFakeData(), true)
	require.NoError(t, svc.PublishCatalog(t.Context(), schemas))

	entries, err := svc.Catalog(t.Context())
	require.NoError(t, err)
	require.Len(t, entries, len(schemas))
	for _, entry := range entries {
		assert.Equal(t, schemas[entry.Topic], entry.Schema)
		assert.Equal(t, 1, entry.Version)
		var doc map[string]any
		require.NoError(t, json.Unmarshal([]byte(entry.Schema), &doc), "invalid schema JSON for %s", entry.Topic)
		assert.Equal(t, "https://json-schema.org/draft/2020-12/schema", doc["$schema"])
		assert.Equal(t, "object", doc["type"])
	}
}
