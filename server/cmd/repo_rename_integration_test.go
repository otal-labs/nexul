package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/gitprovider"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/workspace"
)

// TestGitWebhook_RenamedRepositoryKeepsItsStacks: a repository attached before ids were stored learns its id from the
// next delivery, and once GitHub renames it, the rename delivery moves the attachment and its stack to the new name, so
// a push under that name finds the stack that builds it.
func TestGitWebhook_RenamedRepositoryKeepsItsStacks(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	store := storage.New(migrated.DB(t), []byte("0123456789abcdef0123456789abcdef"))
	now := time.Now()
	require.NoError(t, store.Projects.AddRepo(ctx, "project-general", workspace.RepoRef{Owner: "acme", Name: "app", FullName: "acme/app", ConnectorID: "github", Role: workspace.RepoRoleApp}))
	require.NoError(t, store.Stacks.Create(ctx, &deploy.Stack{
		ID: "stack-1", ProjectID: "project-general", Name: "api", Slug: "api", Machine: "10.0.0.1:22", Strategy: deploy.StrategyCompose,
		BuildSource: &deploy.BuildSource{RepoOwner: "acme", RepoName: "app", Branch: "main"}, Managed: true, CreatedAt: now, UpdatedAt: now,
	}))
	h := gitprovider.NewWebhookHandler("shhh", store.Outbox).WithRepoMatcher(workspace.NewService(store.Projects, nil, nil, nil, nil, nil))
	deliver := func(event, delivery string, payload map[string]any) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, signedDelivery(t, "shhh", event, delivery, payload))
		require.Equal(t, http.StatusOK, rec.Code)
	}

	deliver("push", "d-1", map[string]any{
		"ref": "refs/heads/main", "after": "abc123",
		"repository": map[string]any{"id": 42, "name": "app", "full_name": "acme/app", "owner": map[string]any{"login": "acme"}},
	})
	deliver("repository", "d-2", map[string]any{
		"action":     "renamed",
		"changes":    map[string]any{"repository": map[string]any{"name": map[string]any{"from": "app"}}},
		"repository": map[string]any{"id": 42, "name": "web", "full_name": "acme/web", "owner": map[string]any{"login": "acme"}},
	})

	stacks, err := store.Stacks.ListByBuildRepo(ctx, "acme", "web")
	require.NoError(t, err)
	require.Len(t, stacks, 1, "a push to acme/web must find the stack that builds it")
	assert.Equal(t, "stack-1", stacks[0].ID)
	ref, err := store.Projects.GetRepoByFullName(ctx, "acme", "web")
	require.NoError(t, err)
	assert.Equal(t, "project-general", ref.ProjectID)
}
