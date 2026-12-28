package deploy_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/eventbus/inprocess"
	"github.com/otal-labs/nexul/internal/platform/eventbus/testutil"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/workspace"
)

// openStore returns a migrated real-SQLite store on a temp file.
func openStore(t *testing.T) *storage.Store { return migrated.Store(t) }

func newService(t *testing.T, store *storage.Store) *deploy.Service {
	t.Helper()
	return deploy.NewService(store.Deploys, store.Stacks, store.Services, &testProjects{store: store})
}

// outboxTopics returns the topics of every unpublished outbox row, so tests
// can assert an event reached the transactional outbox without
// waiting on the relay.
func outboxTopics(t *testing.T, store *storage.Store) map[string]bool {
	t.Helper()
	pending, err := store.Outbox.Unpublished(context.Background(), 100)
	require.NoError(t, err)
	topics := make(map[string]bool, len(pending))
	for _, e := range pending {
		topics[e.Topic] = true
	}
	return topics
}

// testProjects adapts the storage projects repo to the deploy ProjectStore
// seam for the integration test.
type testProjects struct {
	store *storage.Store
}

func (p *testProjects) ProjectExists(ctx context.Context, projectID string) (bool, error) {
	_, err := p.store.Projects.Get(ctx, projectID)
	return err == nil, nil
}

func (p *testProjects) WorkspaceOf(ctx context.Context, projectID string) (string, error) {
	project, err := p.store.Projects.Get(ctx, projectID)
	if err != nil {
		return "", err
	}
	return project.WorkspaceID, nil
}

func (p *testProjects) LinkRepo(_ context.Context, _ string, _ string, _ string) error { return nil }

func (p *testProjects) AttachedRepo(_ context.Context, _, owner, name string) (string, string, error) {
	return owner, name, nil
}

func (p *testProjects) RepoElsewhere(context.Context, string, string, string) (bool, error) {
	return false, nil
}

func (p *testProjects) IsTestsRepo(_ context.Context, _ string, _ string) (bool, error) {
	return false, nil
}

func seedStack(t *testing.T, store *storage.Store) *deploy.Stack {
	t.Helper()
	stack := &deploy.Stack{
		ID:          "svc-1",
		ProjectID:   "project-general",
		Name:        "api",
		Slug:        "api",
		Machine:     "10.0.0.1:22",
		Strategy:    deploy.StrategyCompose,
		ComposePath: "/srv/api/docker-compose.yml",
		Managed:     true,
		CreatedAt:   time.Now().UTC(),
		UpdatedAt:   time.Now().UTC(),
	}
	require.NoError(t, store.Stacks.Create(context.Background(), stack))
	return stack
}

// TestIntegration_RunnerOnlyFlow covers the runner-only wiring: Deploy validates,
// persists a pending record, and enqueues deploy.requested; the terminal state
// lands exclusively via deploy.status_changed, all over real SQLite.
func TestIntegration_RunnerOnlyFlow(t *testing.T) {
	store := openStore(t)
	svc := newService(t, store)
	seedStack(t, store)

	got, err := svc.Deploy(context.Background(), deploy.DeployRequest{StackID: "svc-1", Image: "ghcr.io/oscar/api:v1"})
	require.NoError(t, err)
	assert.Equal(t, deploy.StatusPending, got.Status)
	assert.Equal(t, "svc-1", got.StackID)
	assert.True(t, outboxTopics(t, store)[deploy.TopicDeployRequested], "deploy.requested written via the outbox")

	stored, err := store.Deploys.GetByID(context.Background(), got.ID)
	require.NoError(t, err)
	assert.Equal(t, deploy.StatusPending, stored.Status)

	require.NoError(t, svc.HandleStatusChanged(context.Background(), eventbus.Event{
		Payload: json.RawMessage(`{"id":"` + got.ID + `","status":"healthy"}`),
	}))

	stored, err = store.Deploys.GetByID(context.Background(), got.ID)
	require.NoError(t, err)
	assert.Equal(t, deploy.StatusHealthy, stored.Status)
}

// TestIntegration_OneActivePerStack proves the one-active-deploy guard over real SQLite:
// a second deploy while the first is still active is rejected, and the partial
// unique index is the backstop.
func TestIntegration_OneActivePerStack(t *testing.T) {
	store := openStore(t)
	svc := newService(t, store)
	seedStack(t, store)

	first, err := svc.Deploy(context.Background(), deploy.DeployRequest{StackID: "svc-1", Image: "img:v1"})
	require.NoError(t, err)
	assert.Equal(t, deploy.StatusPending, first.Status)

	_, err = svc.Deploy(context.Background(), deploy.DeployRequest{StackID: "svc-1", Image: "img:v2"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "active deploy")

	require.NoError(t, svc.HandleStatusChanged(context.Background(), eventbus.Event{
		Payload: json.RawMessage(`{"id":"` + first.ID + `","status":"healthy"}`),
	}))

	second, err := svc.Deploy(context.Background(), deploy.DeployRequest{StackID: "svc-1", Image: "img:v2"})
	require.NoError(t, err)
	assert.Equal(t, deploy.StatusPending, second.Status)
}

// TestIntegration_RunnerFailurePath lands a runner-reported failure: the streamed output stays in time order
// and the error detail lands as the last log line.
func TestIntegration_RunnerFailurePath(t *testing.T) {
	store := openStore(t)
	svc := newService(t, store)
	seedStack(t, store)

	got, err := svc.Deploy(context.Background(), deploy.DeployRequest{StackID: "svc-1", Image: "ghcr.io/oscar/api:v1"})
	require.NoError(t, err)

	require.NoError(t, svc.HandleLog(context.Background(), eventbus.Event{
		Payload: json.RawMessage(`{"id":"` + got.ID + `","phase":"deploy","log":"docker pull ghcr.io/oscar/api:v1\ncontainer exited 1\n","ts":1695379028112}`),
	}))
	require.NoError(t, svc.HandleStatusChanged(context.Background(), eventbus.Event{
		Payload: json.RawMessage(`{"id":"` + got.ID + `","status":"failed","error":"container exited 1"}`),
	}))

	stored, err := store.Deploys.GetByID(context.Background(), got.ID)
	require.NoError(t, err)
	assert.Equal(t, deploy.StatusFailed, stored.Status)
	lines, err := svc.Log(context.Background(), got.ID, 0)
	require.NoError(t, err)
	require.Len(t, lines, 3)
	assert.Equal(t, "docker pull ghcr.io/oscar/api:v1", lines[0].Text)
	assert.Equal(t, "deploy", lines[0].Phase)
	assert.Equal(t, "container exited 1", lines[1].Text)
	assert.Equal(t, "deploy failed: container exited 1", lines[2].Text)
	assert.Equal(t, "", lines[2].Phase)
	assert.True(t, outboxTopics(t, store)[deploy.TopicDeployUpdated], "deploy.updated written via the outbox")
}

// TestIntegration_RollbackAndStackEvents covers the one-click rollback
// and the stack lifecycle events written through the outbox.
func TestIntegration_RollbackAndStackEvents(t *testing.T) {
	store := openStore(t)
	svc := newService(t, store)
	seedStack(t, store)
	hourAgo := time.Now().UTC().Add(-time.Hour)
	require.NoError(t, store.Deploys.Create(context.Background(), &deploy.Deploy{ID: "d-older", StackID: "svc-1", Service: "api", Image: "img:v0",
		Status: deploy.StatusHealthy, CreatedAt: hourAgo, UpdatedAt: hourAgo}))

	first, err := svc.Deploy(context.Background(), deploy.DeployRequest{StackID: "svc-1", Image: "img:v1", TriggeredBy: "user-1"})
	require.NoError(t, err)
	require.NoError(t, svc.HandleStatusChanged(context.Background(), eventbus.Event{
		Payload: json.RawMessage(`{"id":"` + first.ID + `","status":"healthy"}`),
	}))
	second, err := svc.Deploy(context.Background(), deploy.DeployRequest{StackID: "svc-1", Image: "img:v2"})
	require.NoError(t, err)
	require.NoError(t, svc.HandleStatusChanged(context.Background(), eventbus.Event{
		Payload: json.RawMessage(`{"id":"` + second.ID + `","status":"failed","error":"bad image"}`),
	}))

	rolled, err := svc.Rollback(context.Background(), "svc-1", "user-1")
	require.NoError(t, err)
	assert.Equal(t, "img:v1", rolled.Image, "rollback uses the newest healthy image, not the failed or an older one")

	created, err := svc.CreateStack(context.Background(), deploy.Stack{
		ProjectID:     "project-general",
		Name:          "web",
		Machine:       "10.0.0.1:22",
		Strategy:      deploy.StrategyRun,
		DockerNetwork: "net1",
	}, nil)
	require.NoError(t, err)

	created2Svcs, err := svc.ListServices(context.Background(), created.ID)
	require.NoError(t, err)
	require.Len(t, created2Svcs, 1, "a run stack gets exactly one pending service named after its slug")
	assert.Equal(t, created.Slug, created2Svcs[0].Name)

	require.NoError(t, svc.DeleteStack(context.Background(), created.ID))

	topics := outboxTopics(t, store)
	assert.True(t, topics[deploy.TopicDeployRequested], "deploy.requested written via the outbox")
	assert.True(t, topics[deploy.TopicStackCreated], "stack.created (service.created) written via the outbox")
	assert.True(t, topics[deploy.TopicStackDeleted], "stack.deleted (service.deleted) written via the outbox")
}

// leavingExposures is somebody who closes the page while the provider releases the deleted stack's hostnames.
type leavingExposures struct {
	deploy.ExposureManager
	leave func()
}

func (l leavingExposures) RemoveExposures(context.Context, *deploy.Stack, []*deploy.Container) error {
	l.leave()
	return nil
}

func TestIntegration_DeleteStack_CallerGoneMeanwhile_DeletesItAllTheSame(t *testing.T) {
	t.Parallel()
	store := openStore(t)
	svc := newService(t, store)
	seedStack(t, store)
	ctx, leave := context.WithCancel(t.Context())
	svc.SetExposureManager(leavingExposures{leave: leave})

	require.NoError(t, svc.DeleteStack(ctx, "svc-1"), "its hostnames are gone already")
	_, err := store.Stacks.GetByID(t.Context(), "svc-1")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

// TestIntegration_DeployRequestedEnvNeverOnTheWire is ticket 14's end-to-end
// guard: a secret in a stack's Env must not appear in the outbox row's raw
// bytes — the exact payload every bus subscriber (automation, webhooks-out,
// dead-letter storage) would see.
func TestIntegration_DeployRequestedEnvNeverOnTheWire(t *testing.T) {
	store := openStore(t)
	svc := newService(t, store)
	def := seedStack(t, store)
	def.Env = map[string]string{"API_TOKEN": "sup3rSecretValue"}
	require.NoError(t, store.Stacks.Update(context.Background(), def))

	_, err := svc.Deploy(context.Background(), deploy.DeployRequest{StackID: "svc-1", Image: "ghcr.io/oscar/api:v1"})
	require.NoError(t, err)

	pending, err := store.Outbox.Unpublished(context.Background(), 100)
	require.NoError(t, err)
	var raw []byte
	for _, e := range pending {
		if e.Topic == deploy.TopicDeployRequested {
			raw = e.Payload
		}
	}
	require.NotEmpty(t, raw, "deploy.requested must be in the outbox")
	assert.NotContains(t, string(raw), "sup3rSecretValue", "the raw outbox row is what every subscriber sees; it must never carry the secret")
	assert.Contains(t, string(raw), "API_TOKEN", "the key still travels")
}

// TestIntegration_StatusChanged_FansOutToAllConsumers is the ws-33 production
// wiring regression: with the real bus + dedupe (the production configuration),
// one deploy.status_changed event must reach all four consumers — the deploy
// domain, live push, automations, and integrations fan-out — not just whichever
// one wins the dedupe race.
func TestIntegration_StatusChanged_FansOutToAllConsumers(t *testing.T) {
	store := openStore(t)
	svc := newService(t, store)
	seedStack(t, store)
	ctx := context.Background()

	got, err := svc.Deploy(ctx, deploy.DeployRequest{StackID: "svc-1", Image: "ghcr.io/oscar/api:v1"})
	require.NoError(t, err)

	bus := inprocess.New(inprocess.Options{
		Logger:      testutil.DiscardLogger(),
		DedupeStore: store.ProcessedEvents,
	})
	defer func() { require.NoError(t, bus.Close()) }()

	handled := make(chan string, 4)
	require.NoError(t, bus.SubscribeWithConsumer(ctx, "deploy.live_status", deploy.TopicDeployStatusChanged, func(ctx context.Context, ev eventbus.Event) error {
		if err := svc.HandleStatusChanged(ctx, ev); err != nil {
			return err
		}
		handled <- "deploy.live_status"
		return nil
	}))
	require.NoError(t, bus.SubscribeWithConsumer(ctx, "live.push", deploy.TopicDeployStatusChanged, func(ctx context.Context, ev eventbus.Event) error {
		handled <- "live.push"
		return nil
	}))
	require.NoError(t, bus.SubscribeWithConsumer(ctx, "automations", deploy.TopicDeployStatusChanged, func(ctx context.Context, ev eventbus.Event) error {
		handled <- "automations"
		return nil
	}))
	require.NoError(t, bus.SubscribeWithConsumer(ctx, "integrations.fanout", deploy.TopicDeployStatusChanged, func(ctx context.Context, ev eventbus.Event) error {
		handled <- "integrations.fanout"
		return nil
	}))

	require.NoError(t, bus.Publish(ctx, deploy.TopicDeployStatusChanged, deploy.DeployStatusChangedEvent{
		ID: got.ID, Status: string(deploy.StatusHealthy),
	}))

	require.ElementsMatch(t, []string{"deploy.live_status", "live.push", "automations", "integrations.fanout"}, []string{<-handled, <-handled, <-handled, <-handled},
		"all four consumers must process the event")
	stored, err := store.Deploys.GetByID(ctx, got.ID)
	require.NoError(t, err)
	assert.Equal(t, deploy.StatusHealthy, stored.Status)
}

// GET /api/stacks?workspace_id= lists only that workspace's stacks, so a workspace-scoped client never shows another's.
func TestIntegration_ListStacks_WorkspaceFilter(t *testing.T) {
	ctx := t.Context()
	store := openStore(t)
	now := time.Now().UTC()
	require.NoError(t, store.Workspaces.Create(ctx, &tenancy.Workspace{ID: "ws-other", Name: "Other", CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, store.Projects.Create(ctx, &workspace.Project{ID: "p-other", WorkspaceID: "ws-other", Name: "Other", Prefix: "OT", CreatedAt: now, UpdatedAt: now}))
	seedStack(t, store)
	require.NoError(t, store.Stacks.Create(ctx, &deploy.Stack{
		ID: "svc-other", ProjectID: "p-other", Name: "worker", Slug: "worker", Machine: "10.0.0.1:22",
		Strategy: deploy.StrategyRun, Managed: true, CreatedAt: now, UpdatedAt: now,
	}))
	h := deploy.NewHandler(newService(t, store)).Routes()

	tests := []struct {
		query string
		want  []string
	}{
		{"?workspace_id=workspace-default", []string{"svc-1"}},
		{"?workspace_id=ws-other", []string{"svc-other"}},
		{"?workspace_id=ws-other&project_id=project-general", []string{"svc-1"}},
		{"", []string{"svc-1", "svc-other"}},
	}
	for _, tt := range tests {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/stacks"+tt.query, nil))
		require.Equal(t, http.StatusOK, rec.Code, tt.query)
		var stacks []deploy.Stack
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &stacks))
		ids := make([]string, 0, len(stacks))
		for _, s := range stacks {
			ids = append(ids, s.ID)
		}
		assert.ElementsMatch(t, tt.want, ids, tt.query)
	}
}

// A build that fails after the checkout is retried on the same commit with the stack as it is by then.
func TestIntegration_RetryRebuildsTheSameCommit(t *testing.T) {
	ctx := t.Context()
	store := openStore(t)
	svc := newService(t, store)
	stack := seedStack(t, store)
	stack.BuildSource = &deploy.BuildSource{RepoOwner: "acme", RepoName: "api", Branch: "main", Dockerfile: "Dockerfile"}
	require.NoError(t, store.Stacks.Update(ctx, stack))
	h := deploy.NewHandler(svc).Routes()

	first, err := svc.Deploy(ctx, deploy.DeployRequest{StackID: "svc-1", Ref: "main"})
	require.NoError(t, err)
	require.NoError(t, svc.HandleStatusChanged(ctx, eventbus.Event{
		Payload: json.RawMessage(`{"id":"` + first.ID + `","status":"failed","error":"DATABASE_URL is not set","commit":"9f2c1ab"}`),
	}))
	stack.Env = map[string]string{"DATABASE_URL": "postgres://db"}
	require.NoError(t, store.Stacks.Update(ctx, stack))

	retry := func(id string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/deploys/"+id+"/retry", nil))
		return rec
	}
	rec := retry(first.ID)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var retried deploy.Deploy
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &retried))
	assert.Equal(t, "9f2c1ab", retried.Ref)
	assert.Equal(t, deploy.StatusPending, retried.Status)

	pending, err := store.Outbox.Unpublished(ctx, 100)
	require.NoError(t, err)
	var requested deploy.DeployRequestedEvent
	var announced deploy.DeployRetriedEvent
	for _, e := range pending {
		if e.Topic == deploy.TopicDeployRequested && strings.Contains(string(e.Payload), retried.ID) {
			require.NoError(t, json.Unmarshal(e.Payload, &requested))
		}
		if e.Topic == deploy.TopicDeployRetried {
			require.NoError(t, json.Unmarshal(e.Payload, &announced))
		}
	}
	assert.Equal(t, "9f2c1ab", requested.Ref)
	assert.Contains(t, requested.Env, "DATABASE_URL", "the retry carries the setting fixed since the failure")
	assert.Equal(t, deploy.DeployRetriedEvent{ID: retried.ID, RetryOf: first.ID, StackID: "svc-1", Ref: "9f2c1ab"}, announced)

	assert.Equal(t, http.StatusConflict, retry(retried.ID).Code, "the retry is still running, so it is not a failed deploy")
}

func TestIntegration_RecoverAfterRestart(t *testing.T) {
	ctx := context.Background()
	start := func(t *testing.T) (*storage.Store, *deploy.Service, *deploy.Deploy) {
		store := openStore(t)
		svc := newService(t, store)
		seedStack(t, store)
		d, err := svc.Deploy(ctx, deploy.DeployRequest{StackID: "svc-1", Image: "img:v1"})
		require.NoError(t, err)
		return store, svc, d
	}
	status := func(t *testing.T, store *storage.Store, id string) deploy.Status {
		d, err := store.Deploys.GetByID(ctx, id)
		require.NoError(t, err)
		return d.Status
	}

	t.Run("a deploy whose request was handed out fails and frees its stack", func(t *testing.T) {
		store, svc, d := start(t)
		pending, err := store.Outbox.Unpublished(ctx, 10)
		require.NoError(t, err)
		for _, e := range pending {
			require.NoError(t, store.Outbox.MarkPublished(ctx, e.ID))
		}

		require.NoError(t, svc.RecoverAfterRestart(ctx))
		assert.Equal(t, deploy.StatusFailed, status(t, store, d.ID))
		_, err = svc.Deploy(ctx, deploy.DeployRequest{StackID: "svc-1", Image: "img:v2"})
		require.NoError(t, err, "the stack takes a new deploy")
	})
	t.Run("a deploy whose request still waits is left for the relay", func(t *testing.T) {
		store, svc, d := start(t)
		require.NoError(t, svc.RecoverAfterRestart(ctx))
		assert.Equal(t, deploy.StatusPending, status(t, store, d.ID))
		assert.True(t, outboxTopics(t, store)[deploy.TopicDeployRequested])
	})
	t.Run("a cancelled deploy fails and its waiting request is dropped", func(t *testing.T) {
		store, svc, d := start(t)
		require.NoError(t, svc.Cancel(ctx, d.ID))
		require.NoError(t, svc.RecoverAfterRestart(ctx))
		assert.Equal(t, deploy.StatusFailed, status(t, store, d.ID))
		assert.Empty(t, outboxTopics(t, store)[deploy.TopicDeployRequested], "the request must not run the cancelled deploy")
	})
}

// TestIntegration_RollbackOfABuiltStackBuildsTheCommitAgain: a build records the commit it checked out, and never an image.
func TestIntegration_RollbackOfABuiltStackBuildsTheCommitAgain(t *testing.T) {
	const v1, v2, v3 = "1111111111111111111111111111111111111111", "2222222222222222222222222222222222222222", "3333333333333333333333333333333333333333"
	type past struct {
		ref, commit, image string
		status             deploy.Status
		repository         string
	}
	// kept is a deploy that failed before it took the old version down, as its runner reports it.
	const kept = deploy.Status("kept")
	ok, failed := deploy.StatusHealthy, deploy.StatusFailed
	for name, tc := range map[string]struct {
		history    []past
		ref, image string
		err        error
		says       string
	}{
		"after a failed deploy":                                 {history: []past{{"main", v1, "", ok, ""}, {"main", v2, "", ok, ""}, {"main", v3, "", failed, ""}}, ref: v2},
		"while the newest one is up":                            {history: []past{{"main", v1, "", ok, ""}, {"main", v2, "", ok, ""}}, ref: v1},
		"past the same commit deployed twice":                   {history: []past{{"main", v1, "", ok, ""}, {"main", v2, "", ok, ""}, {v2, v2, "", ok, ""}}, ref: v1},
		"again after a rollback, not to the version just left":  {history: []past{{"main", v1, "", ok, ""}, {"main", v2, "", ok, ""}, {"main", v3, "", ok, ""}, {v2, v2, "", ok, ""}}, ref: v1},
		"a push records the commit as its ref":                  {history: []past{{v1, "", "", ok, ""}, {"main", v3, "", failed, ""}}, ref: v1},
		"to an image from before it had a repository":           {history: []past{{"", "", "img:1", ok, ""}, {"main", v1, "", ok, ""}}, image: "img:1"},
		"to the image before the one that is up":                {history: []past{{"", "", "img:1", ok, ""}, {"", "", "img:2", ok, ""}}, image: "img:1"},
		"to the last healthy image after a failed deploy":       {history: []past{{"", "", "img:1", ok, ""}, {"", "", "img:2", ok, ""}, {"", "", "img:3", failed, ""}}, image: "img:2"},
		"nothing but the image that is up, deployed twice":      {history: []past{{"", "", "img:1", ok, ""}, {"", "", "img:1", ok, ""}}, err: apperrs.ErrNotFound, says: "no earlier healthy version"},
		"after deploys that left the old version up":            {history: []past{{"main", v1, "", ok, ""}, {"main", v2, "", ok, ""}, {"main", v3, "", kept, ""}, {"main", v3, "", kept, ""}}, ref: v1},
		"the same for an image":                                 {history: []past{{"", "", "img:1", ok, ""}, {"", "", "img:2", ok, ""}, {"", "", "img:3", kept, ""}}, image: "img:1"},
		"after one that took it down, and one that got nowhere": {history: []past{{"main", v1, "", ok, ""}, {"main", v2, "", ok, ""}, {"main", v3, "", failed, ""}, {"main", v3, "", kept, ""}}, ref: v2},
		"nothing but the version that is up":                    {history: []past{{"main", v1, "", ok, ""}}, err: apperrs.ErrNotFound, says: "no earlier healthy version"},
		"a commit of the repository, spelled another way":       {history: []past{{"main", v1, "", ok, "Acme/API"}, {"main", v3, "", failed, "acme/api"}}, ref: v1},
		"a commit of the repository it had before":              {history: []past{{"main", v1, "", ok, "acme/old"}, {"main", v3, "", failed, "acme/api"}}, err: apperrs.ErrConflict, says: "commit 1111111 is of acme/old, and api builds from acme/api now"},
		"a commit nobody recorded":                              {history: []past{{"main", "", "", ok, ""}, {"main", v3, "", failed, ""}}, err: apperrs.ErrConflict, says: "did not record its commit"},
	} {
		t.Run(name, func(t *testing.T) {
			store := openStore(t)
			svc := newService(t, store)
			stack := seedStack(t, store)
			stack.BuildSource = &deploy.BuildSource{RepoOwner: "acme", RepoName: "api", ComposePath: "docker-compose.yml"}
			require.NoError(t, store.Stacks.Update(t.Context(), stack))
			at := time.Now().UTC().Add(-time.Hour)
			for i, p := range tc.history {
				id := fmt.Sprintf("d%d", i+1)
				when := at.Add(time.Duration(i) * time.Minute)
				status := p.status
				if status == kept {
					status = deploy.StatusRunning
				}
				require.NoError(t, store.Deploys.Create(t.Context(), &deploy.Deploy{ID: id, StackID: "svc-1", Service: "api", Ref: p.ref, Image: p.image, Repository: p.repository, Status: status, CreatedAt: when, UpdatedAt: when}))
				if p.status == kept {
					require.NoError(t, svc.HandleStatusChanged(t.Context(), eventbus.Event{Payload: json.RawMessage(`{"id":"` + id + `","status":"failed","error":"cancelled","old_serves":true}`)}))
				}
				if p.commit != "" {
					require.NoError(t, store.Deploys.SetCommit(t.Context(), id, p.commit))
				}
			}
			page, err := svc.PageStackDeploys(t.Context(), "svc-1", "", paging.Window{Limit: 1})
			require.NoError(t, err)

			got, err := svc.Rollback(t.Context(), "svc-1", "user-1")
			if tc.err != nil {
				require.ErrorIs(t, err, tc.err)
				assert.ErrorContains(t, err, tc.says)
				assert.Nil(t, page.RollbackTo, "the page offers only what the server does")
				assert.Equal(t, errors.Is(tc.err, apperrs.ErrConflict), page.RollbackRefused != "", "and says why when there is a version to go back to")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, []string{tc.ref, tc.image, "user-1"}, []string{got.Ref, got.Image, got.TriggeredBy})
			require.NotNil(t, page.RollbackTo)
			assert.Equal(t, tc.image, page.RollbackTo.Image)
			lines, err := svc.Log(t.Context(), got.ID, 0)
			require.NoError(t, err)
			assert.Empty(t, requested(t, store).KeepImages, "a compose file's images are built over each other")
			if tc.ref == "" {
				assert.Empty(t, lines)
				return
			}
			require.Len(t, lines, 1)
			assert.Contains(t, lines[0].Text, "rollback to commit "+tc.ref[:7])
			assert.Equal(t, "acme/api", got.Repository, "a build keeps the repository it is started from")
		})
	}
}

// TestIntegration_ABuildNamesTheImagesARollbackWouldUse: the runner removes old images once the build is up, and only the
// server knows which came up healthy.
func TestIntegration_ABuildNamesTheImagesARollbackWouldUse(t *testing.T) {
	const v1, v2, v3, v4 = "1111111111111111111111111111111111111111", "2222222222222222222222222222222222222222", "3333333333333333333333333333333333333333", "4444444444444444444444444444444444444444"
	ok, failed := deploy.StatusHealthy, deploy.StatusFailed
	type past struct {
		commit string
		status deploy.Status
	}
	history := []past{{v1, ok}, {v2, ok}, {v3, ok}, {v4, failed}, {v4, failed}, {v4, failed}}
	for name, tc := range map[string]struct {
		history  []past
		ref      string
		rollback bool
		edited   bool
		keep     []string
		reuse    string
	}{
		"the first build has none":                        {ref: "main"},
		"nothing came up yet":                             {history: []past{{v1, failed}}, ref: "main"},
		"the last healthy one, however many failed since": {history: history, ref: v4, keep: []string{"d3", "d2"}},
		"the same version again: the one before it too":   {history: history, ref: v3, keep: []string{"d3", "d2"}},
		"an older version: the one before that":           {history: history, ref: v2, keep: []string{"d3", "d2", "d1"}},
		"a rollback starts the image it goes back to":     {history: history, rollback: true, keep: []string{"d3", "d2"}, reuse: "d3"},
		"unless the settings changed since":               {history: history, rollback: true, edited: true, keep: []string{"d3", "d2"}},
	} {
		t.Run(name, func(t *testing.T) {
			store := openStore(t)
			svc := newService(t, store)
			stack := seedStack(t, store)
			at := time.Now().UTC().Add(-time.Hour)
			stack.Strategy, stack.DockerNetwork, stack.UpdatedAt = deploy.StrategyRun, "shop", at
			stack.BuildSource = &deploy.BuildSource{RepoOwner: "acme", RepoName: "api", Dockerfile: "Dockerfile"}
			if tc.edited {
				stack.UpdatedAt = at.Add(30 * time.Minute)
			}
			require.NoError(t, store.Stacks.Update(t.Context(), stack))
			for i, p := range tc.history {
				id, when := fmt.Sprintf("d%d", i+1), at.Add(time.Duration(i)*time.Minute)
				require.NoError(t, store.Deploys.Create(t.Context(), &deploy.Deploy{ID: id, StackID: "svc-1", Service: "api", Ref: "main", Status: p.status, CreatedAt: when, UpdatedAt: when}))
				require.NoError(t, store.Deploys.SetCommit(t.Context(), id, p.commit))
				require.NoError(t, store.Deploys.SetBuiltWith(t.Context(), id, "built by "+id))
			}
			start := func() (*deploy.Deploy, error) {
				return svc.Deploy(t.Context(), deploy.DeployRequest{StackID: "svc-1", Ref: tc.ref})
			}
			if tc.rollback {
				start = func() (*deploy.Deploy, error) { return svc.Rollback(t.Context(), "svc-1", "user-1") }
			}
			d, err := start()
			require.NoError(t, err)
			got := requested(t, store)
			assert.Equal(t, tc.keep, got.KeepImages)
			kept, err := store.Deploys.GetByID(t.Context(), d.ID)
			require.NoError(t, err)
			assert.Equal(t, tc.reuse != "", kept.BuiltWith == "built by d3", "an image started again was built by what built it first: %q", kept.BuiltWith)
			assert.Equal(t, []string{"svc-1", tc.reuse}, []string{got.StackID, got.ReuseImage})
		})
	}
}

// TestCreateStack_ItsServicesComeWithItOrNothingDoes: a server stopped between the two left a stack without its services,
// whose name was then taken.
func TestCreateStack_ItsServicesComeWithItOrNothingDoes(t *testing.T) {
	db := migrated.DB(t)
	store := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	svc := newService(t, store)
	seedStack(t, store)
	_, err := db.Exec(`CREATE TRIGGER stop BEFORE INSERT ON services WHEN NEW.name = 'web' BEGIN SELECT RAISE(ABORT, 'stopped'); END`)
	require.NoError(t, err)
	create := func() error {
		_, err := svc.CreateStack(t.Context(), deploy.Stack{ProjectID: "project-general", Name: "shop", Machine: "10.0.0.1:22", Strategy: deploy.StrategyCompose},
			map[string]deploy.Declared{"db": {}, "web": {}})
		return err
	}
	require.Error(t, create())
	assert.Zero(t, countTopic(t, store, deploy.TopicStackCreated))
	_, err = db.Exec(`DROP TRIGGER stop`)
	require.NoError(t, err)
	require.NoError(t, create(), "nothing of the first try holds its name")
}

func TestRetry_OfACommitOfTheRepositoryItHadBeforeIsRefused(t *testing.T) {
	store := openStore(t)
	svc := newService(t, store)
	stack := seedStack(t, store)
	stack.BuildSource = &deploy.BuildSource{RepoOwner: "acme", RepoName: "old", ComposePath: "docker-compose.yml"}
	require.NoError(t, store.Stacks.Update(t.Context(), stack))
	d, err := svc.Deploy(t.Context(), deploy.DeployRequest{StackID: "svc-1", Ref: "main"})
	require.NoError(t, err)
	require.NoError(t, store.Deploys.SetCommit(t.Context(), d.ID, strings.Repeat("a", 40)))
	require.NoError(t, svc.HandleStatusChanged(t.Context(), eventbus.Event{Payload: json.RawMessage(`{"id":"` + d.ID + `","status":"failed","error":"no space"}`)}))
	stack.BuildSource.RepoName = "api"
	require.NoError(t, store.Stacks.Update(t.Context(), stack))

	_, err = svc.Retry(t.Context(), d.ID, "user-1")
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.ErrorContains(t, err, "acme/old")
}
