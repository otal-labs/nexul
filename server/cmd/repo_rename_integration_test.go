package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/workspace"
)

const webhookAuthSecret = "webhook-test-auth-secret-0123456789"

// renameFixture is an attachment of acme/app with no id, as every one attached before ids were stored, and a stack
// building from it, behind the receiver /hooks/github serves.
func renameFixture(t *testing.T) (*storage.Store, func(event, delivery string, payload map[string]any)) {
	t.Helper()
	ctx := t.Context()
	store := storage.New(migrated.DB(t), []byte("0123456789abcdef0123456789abcdef"))
	now := time.Now()
	require.NoError(t, store.Projects.AddRepo(ctx, "project-general", workspace.RepoRef{Owner: "acme", Name: "app", FullName: "acme/app", ConnectorID: "github", Role: workspace.RepoRoleApp}))
	require.NoError(t, store.Stacks.Create(ctx, &deploy.Stack{
		ID: "stack-1", ProjectID: "project-general", Name: "api", Slug: "api", Machine: "10.0.0.1:22", Strategy: deploy.StrategyCompose,
		BuildSource: &deploy.BuildSource{RepoOwner: "acme", RepoName: "app", Branch: "main"}, Managed: true, CreatedAt: now, UpdatedAt: now,
	}))
	h := githubWebhooks(webhookAuthSecret, store, nil, workspace.NewService(store.Projects, nil, nil, nil, nil, nil))
	return store, func(event, delivery string, payload map[string]any) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, signedDelivery(t, githubWebhookSecret(webhookAuthSecret), event, delivery, payload))
		require.Equal(t, http.StatusOK, rec.Code)
	}
}

// assertBuiltFrom checks the attachment and the stack both answer to owner/name now.
func assertBuiltFrom(t *testing.T, store *storage.Store, owner, name string) {
	t.Helper()
	stacks, err := store.Stacks.ListByBuildRepo(t.Context(), owner, name)
	require.NoError(t, err)
	require.Len(t, stacks, 1, "a push to %s/%s must find the stack that builds it", owner, name)
	assert.Equal(t, "stack-1", stacks[0].ID)
	ref, err := store.Projects.GetRepoByFullName(t.Context(), owner, name)
	require.NoError(t, err)
	assert.Equal(t, "project-general", ref.ProjectID)
}

// TestGitWebhook_RenamedRepositoryKeepsItsStacks: the attachment learns its id from a push, and GitHub's rename delivery
// then moves it and its stack to the new name.
func TestGitWebhook_RenamedRepositoryKeepsItsStacks(t *testing.T) {
	t.Parallel()
	store, deliver := renameFixture(t)

	deliver("push", "d-1", map[string]any{
		"ref": "refs/heads/main", "after": "abc123",
		"repository": map[string]any{"id": 42, "name": "app", "full_name": "acme/app", "owner": map[string]any{"login": "acme"}},
	})
	deliver("repository", "d-2", map[string]any{
		"action":     "renamed",
		"changes":    map[string]any{"repository": map[string]any{"name": map[string]any{"from": "app"}}},
		"repository": map[string]any{"id": 42, "name": "web", "full_name": "acme/web", "owner": map[string]any{"login": "acme"}},
	})

	assertBuiltFrom(t, store, "acme", "web")
}

// TestGitWebhook_RenameAsTheFirstDeliveryStillFindsTheAttachment: with no id stored yet, the rename's own delivery
// names the former owner/name, which is how the attachment is found.
func TestGitWebhook_RenameAsTheFirstDeliveryStillFindsTheAttachment(t *testing.T) {
	t.Parallel()
	store, deliver := renameFixture(t)

	deliver("repository", "d-1", map[string]any{
		"action":     "transferred",
		"changes":    map[string]any{"owner": map[string]any{"from": map[string]any{"organization": map[string]any{"login": "acme"}}}},
		"repository": map[string]any{"id": 42, "name": "app", "full_name": "globex/app", "owner": map[string]any{"login": "globex"}},
	})
	deliver("repository", "d-2", map[string]any{
		"action":     "renamed",
		"changes":    map[string]any{"repository": map[string]any{"name": map[string]any{"from": "app"}}},
		"repository": map[string]any{"id": 42, "name": "web", "full_name": "globex/web", "owner": map[string]any{"login": "globex"}},
	})

	assertBuiltFrom(t, store, "globex", "web")
}
