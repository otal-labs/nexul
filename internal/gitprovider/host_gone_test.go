package gitprovider

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// busyRecorder is a database that is busy for longer than the host waits.
type busyRecorder struct {
	*fakeBus
	giveUp func()
}

func (b busyRecorder) Record(ctx context.Context, receipt string, ev eventbus.OutboxEvent) error {
	b.giveUp()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return b.fakeBus.Record(ctx, receipt, ev)
}

// A host sends no delivery again by itself, so a push lost here is never deployed.
func TestWebhookHandler_TheHostStopsWaiting_TheDeliveryIsKept(t *testing.T) {
	t.Parallel()
	payload, err := json.Marshal(map[string]any{
		"ref": "refs/heads/main", "after": "sha1",
		"repository": map[string]any{"name": "app", "owner": map[string]any{"login": "acme"}},
	})
	require.NoError(t, err)
	ctx, giveUp := context.WithCancel(t.Context())
	bus := newFakeBus()
	rec := serveWebhook(t, NewWebhookHandler("shhh", busyRecorder{bus, giveUp}), signedWebhookRequest(t, "shhh", "push", payload).WithContext(ctx))
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, TopicPush, bus.lastPublished().Topic)
}
