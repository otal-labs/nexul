package integrations_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/eventcatalog"
	"github.com/otal-labs/nexul/internal/integrations"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

func TestPublishCatalog_OnAFreshDatabase_SeedsEveryTopicAsVersionOne(t *testing.T) {
	schemas := eventcatalog.Schemas()
	svc := integrations.NewService(integrations.Config{Schemas: migrated.Store(t).EventSchemas})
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

// countedSchemas counts the writes, each a transaction the start waits for.
type countedSchemas struct {
	integrations.SchemaStore
	writes int
}

func (c *countedSchemas) Publish(ctx context.Context, entries ...integrations.SchemaEntry) error {
	c.writes++
	return c.SchemaStore.Publish(ctx, entries...)
}

func TestPublishCatalog_WritesOnce_AndNotAtAllWhenNothingChanged(t *testing.T) {
	store := &countedSchemas{SchemaStore: migrated.Store(t).EventSchemas}
	svc := integrations.NewService(integrations.Config{Schemas: store})
	require.NoError(t, svc.PublishCatalog(t.Context(), eventcatalog.Schemas()))
	require.NoError(t, svc.PublishCatalog(t.Context(), eventcatalog.Schemas()))
	assert.Equal(t, 1, store.writes)
}
