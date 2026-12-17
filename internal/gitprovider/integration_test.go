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

// Integration: signed webhook delivery -> bus event -> ticket linking handler.
func TestIntegration_WebhookToTicketLinking(t *testing.T) {
	t.Run("opened PR links tickets", func(t *testing.T) {
		bus := newFakeBus()
		linker := &fakeLinker{}
		require.NoError(t, bus.Subscribe(context.Background(), TopicPROpened, func(ctx context.Context, ev eventbus.Event) error {
			return HandlePROpened(ctx, linker, ev)
		}))

		h := NewWebhookHandler("shhh", bus).WithTicketResolver(&fakeTicketResolver{ids: map[string]string{"REF-42": "t-42"}})
		rec := serveWebhook(t, h, signedWebhookRequest(t, "shhh", "pull_request", prEventPayload("opened", false)))

		assert.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, TopicPROpened, bus.lastPublished().Topic)
		assert.Equal(t, []string{"t-42"}, linker.linked)
		assert.Equal(t, []string{"t-42 acme/app@feature/REF-42-fix-login"}, linker.branches, "the branch it merges from, where its preview runs")
	})

	t.Run("a collaborator's fork pull request links no branch", func(t *testing.T) {
		bus := newFakeBus()
		linker := &fakeLinker{}
		require.NoError(t, bus.Subscribe(context.Background(), TopicPROpened, func(ctx context.Context, ev eventbus.Event) error {
			return HandlePROpened(ctx, linker, ev)
		}))
		var payload map[string]any
		require.NoError(t, json.Unmarshal(prEventPayload("opened", false), &payload))
		payload["pull_request"].(map[string]any)["head"].(map[string]any)["repo"] = map[string]any{"id": 2, "fork": true}
		payload["pull_request"].(map[string]any)["author_association"] = "COLLABORATOR"
		forked, err := json.Marshal(payload)
		require.NoError(t, err)

		h := NewWebhookHandler("shhh", bus).WithTicketResolver(&fakeTicketResolver{ids: map[string]string{"REF-42": "t-42"}})
		rec := serveWebhook(t, h, signedWebhookRequest(t, "shhh", "pull_request", forked))

		assert.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, []string{"t-42"}, linker.linked)
		assert.Empty(t, linker.branches, "a fork's branch is not one this repository's rules deploy")
	})

}
