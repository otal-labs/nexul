package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/connectors"
	"github.com/otal-labs/nexul/internal/gitprovider"
	"github.com/otal-labs/nexul/internal/platform/eventbus/inprocess"
	"github.com/otal-labs/nexul/internal/platform/eventbus/outbox"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/secretscan"
	"github.com/otal-labs/nexul/internal/workspace"
)

// TestSecretScan_ARecordedPushIsReadThroughTheHost: a signed push delivery to the default branch reaches the scan
// through the outbox, which reads its diff from the git host in one compare call, as the connector, and stores what it
// added without the value; a push to another branch costs no call.
func TestSecretScan_ARecordedPushIsReadThroughTheHost(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := migrated.DB(t)
	_, err := db.ExecContext(ctx, `INSERT INTO project_repos (project_id, owner, name, full_name, added_at) VALUES ('project-general', 'acme', 'app', 'acme/app', 1)`)
	require.NoError(t, err)
	store := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	// Spliced, so no key-shaped literal sits in the source; it is no live key.
	token := "gh" + "p_" + "Q7wE2rT9yU4iO1pA6sD3fG8hJ5kL0zX2cV7b"
	var compares atomic.Int32
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/acme/app/compare/beef0001...c0ffee02" {
			http.NotFound(w, r)
			return
		}
		compares.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{"files": []map[string]any{ //nolint:errcheck // test server: write errors are irrelevant
			{"filename": "deploy/.env", "status": "added", "patch": "@@ -0,0 +1,2 @@\n+APP_NAME=acme\n+GITHUB_TOKEN=" + token},
		}})
	}))
	t.Cleanup(host.Close)
	router := gitProviderRouter{
		workspace:  &fakeGitRepoResolver{repos: map[string]workspace.RepoRef{"acme/app": {Owner: "acme", Name: "app", FullName: "acme/app", ConnectorID: "github", ProjectID: "project-general"}}},
		connectors: &fakeGitTokenResolver{tokens: map[string]string{"github": "token-acme"}},
		appConfigs: &fakeAppConfigStore{cfgs: map[string]connectors.AppConfig{"github": {ConnectorID: "github", BaseURL: host.URL + "/"}}},
	}
	svc := secretscan.New(secretscan.Deps{Repo: store.SecretScans, Repos: attachedToGeneral{}, Diffs: secretDiffs{git: router}})
	_, err = svc.Set(ctx, "project-general", "acme", "app", true)
	require.NoError(t, err)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	bus := inprocess.New(inprocess.Options{Logger: logger, DedupeStore: store.ProcessedEvents, DeadLetterStore: store.DeadLetters})
	t.Cleanup(func() { _ = bus.Close() }) //nolint:errcheck // a close error says nothing about what the test checks
	require.NoError(t, bus.SubscribeWithConsumer(ctx, "secretscan.push", gitprovider.TopicPush, svc.HandlePush))
	runCtx, cancel := context.WithCancel(ctx)
	relay := outbox.NewRelay(store.Outbox, bus, outbox.RelayConfig{Wake: store.Commits().Next, Logger: logger})
	var running sync.WaitGroup
	running.Go(func() { _ = relay.Run(runCtx) }) //nolint:errcheck // it returns only once the test cancels its context
	running.Go(func() { svc.Run(runCtx, logger) })
	t.Cleanup(func() { cancel(); running.Wait() })

	h := gitprovider.NewWebhookHandler("shhh", store.Outbox)
	for _, push := range []struct{ delivery, ref string }{{"d-feature", "refs/heads/feature"}, {"d-main", "refs/heads/main"}} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, signedDelivery(t, "shhh", "push", push.delivery, map[string]any{
			"ref": push.ref, "before": "beef0001", "after": "c0ffee02", "pusher": map[string]any{"name": "alice"},
			"repository": map[string]any{"name": "app", "owner": map[string]any{"login": "acme"}, "default_branch": "main"},
		}))
		require.Equal(t, http.StatusOK, rec.Code)
	}

	var found []secretscan.Finding
	require.Eventually(t, func() bool {
		found, _, err = svc.Findings(ctx, "project-general", "acme", "app", false, paging.Window{})
		return err == nil && len(found) == 1
	}, loopWait, 20*time.Millisecond)
	assert.Equal(t, "deploy/.env", found[0].Path)
	assert.Equal(t, 2, found[0].Line)
	assert.Equal(t, "c0ffee02", found[0].Commit)
	assert.Equal(t, "GITHUB_TOKEN=[masked secret]", found[0].Excerpt)
	assert.False(t, strings.Contains(found[0].Excerpt, token))
	assert.Equal(t, int32(1), compares.Load(), "one host call for the default branch's push, none for the feature branch's")
}

type attachedToGeneral struct{}

func (attachedToGeneral) ProjectOf(context.Context, string, string) (string, error) {
	return "project-general", nil
}
