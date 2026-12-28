package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

func validRequest() DeployRequest {
	return DeployRequest{
		StackID: "svc-1",
		Image:   "ghcr.io/oscar/api:v1",
	}
}

func validStack() Stack {
	return Stack{
		ID:          "svc-1",
		ProjectID:   "proj-1",
		Name:        "api",
		Slug:        "api",
		Machine:     "10.0.0.1:22",
		Strategy:    StrategyCompose,
		ComposePath: "docker-compose.yml",
		Env:         map[string]string{"PORT": "8080"},
		Managed:     true,
	}
}

func newTestService(repo *fakeRepo) *Service {
	stacks := newFakeStackRepo()
	stack := validStack()
	if err := stacks.Create(context.Background(), &stack); err != nil {
		panic(err)
	}
	return newTestServiceWith(repo, stacks, newFakeContainerRepo(), newFakeProjects())
}

func newTestServiceWith(repo *fakeRepo, stacks *fakeStackRepo, containers *fakeContainerRepo, projects *fakeProjects) *Service {
	stacks.containers = containers
	s := NewService(repo, stacks, containers, projects)
	s.SetGate(allowGate{})
	s.now = func() time.Time { return time.Date(2026, 8, 2, 12, 0, 0, 0, time.UTC) }
	return s
}

// allowGate lets every caller through, for tests about what happens past the permission check.
type allowGate struct{}

func (allowGate) RequireProject(context.Context, string, permissions.Action) error { return nil }

func (allowGate) RequireAnywhere(context.Context, permissions.Action) error { return nil }

func (allowGate) RequireStack(context.Context, string, string, permissions.Action) error { return nil }

func (allowGate) CallerStacks(context.Context, string, permissions.Action) (permissions.StackReach, bool, error) {
	return permissions.StackReach{}, true, nil
}

func (allowGate) RequireMachine(context.Context, string, permissions.Action) error { return nil }

func (allowGate) RequireMachineNamed(context.Context, string, permissions.Action) error { return nil }

func (allowGate) RequireMachineOfStack(context.Context, string, permissions.Action) error {
	return nil
}

func (allowGate) CallerMachines(context.Context) ([]string, bool, error) { return nil, false, nil }

func requireStack(t *testing.T, stacks *fakeStackRepo, stack Stack) {
	t.Helper()
	if stack.ID == "" {
		stack.ID = "svc-1"
	}
	if stack.Slug == "" {
		stack.Slug = Slug(stack.Name, dnsLabelMaxLen)
	}
	if err := stacks.Create(context.Background(), &stack); err != nil {
		t.Fatal(err)
	}
}

func TestDeploy_ValidationError(t *testing.T) {
	t.Run("missing stack is invalid", func(t *testing.T) {
		s := newTestService(newFakeRepo())
		req := validRequest()
		req.StackID = ""
		_, err := s.Deploy(context.Background(), req)
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})
	t.Run("neither image nor ref is invalid", func(t *testing.T) {
		s := newTestService(newFakeRepo())
		req := validRequest()
		req.Image = ""
		_, err := s.Deploy(context.Background(), req)
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})
	t.Run("unknown stack is not found", func(t *testing.T) {
		s := newTestService(newFakeRepo())
		req := validRequest()
		req.StackID = "nope"
		_, err := s.Deploy(context.Background(), req)
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrNotFound))
	})
}

func TestDeploy_RepoCreateError(t *testing.T) {
	repo := newFakeRepo()
	repo.createErr = errors.New("disk full")
	s := newTestService(repo)

	_, err := s.Deploy(context.Background(), validRequest())
	require.Error(t, err)
	assert.ErrorIs(t, err, repo.createErr)
}

func TestDeploy_OneActivePerStack(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)
	now := time.Date(2026, 8, 2, 12, 0, 0, 0, time.UTC)
	require.NoError(t, repo.Create(context.Background(), &Deploy{ID: "d0", StackID: "svc-1", Service: "api", Status: StatusPending, CreatedAt: now, UpdatedAt: now}))

	_, err := s.Deploy(context.Background(), validRequest())
	require.Error(t, err)
	assert.True(t, errors.Is(err, apperrs.ErrConflict))
	assert.Contains(t, err.Error(), "active deploy")
}

func TestDeploy_PublishOnly(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)

	got, err := s.Deploy(context.Background(), validRequest())
	require.NoError(t, err)
	assert.Equal(t, StatusPending, got.Status, "publish-only deploy stays pending; the runner owns the rest")
	assert.Equal(t, "svc-1", got.StackID)
	assert.Equal(t, "svc-1", got.ServiceID, "deprecated alias mirrors StackID")
	assert.Equal(t, "api", got.Service)
	assert.Equal(t, "10.0.0.1:22", got.Target)
	assert.Equal(t, StrategyCompose, got.Strategy)

	reqEv := repo.of(TopicDeployRequested)
	require.NotNil(t, reqEv.Payload, "deploy.requested was enqueued via the outbox")
	payload := deployRequestedPayload(t, reqEv)
	assert.Equal(t, "deploy", payload.Kind)
	assert.Equal(t, DeployUpdatedEvent{ID: got.ID, StackID: "svc-1", Status: "pending", CreatedAt: got.CreatedAt}, repo.of(TopicDeployUpdated).Payload,
		"an open history hears of the deploy before a runner takes it")
	assert.Equal(t, "api", payload.Service)
	assert.Equal(t, "10.0.0.1:22", payload.Target)
	assert.Equal(t, "ghcr.io/oscar/api:v1", payload.Image)
	assert.Equal(t, "compose", payload.Strategy)
	assert.Equal(t, map[string]string{"PORT": ""}, payload.Env, "env values are redacted to empty strings before the event leaves the deploy domain; only the keys travel")
	assert.Equal(t, "docker-compose.yml", payload.ComposePath)
	assert.Empty(t, repo.of(TopicDeployStatusChanged).Payload, "the deploy domain never publishes terminal states")
}

// TestDeploy_PublishRedactsEnvValues is ticket 14's guard: a secret placed in
// a stack's Env must never appear in the deploy.requested payload, however
// it is marshaled onto the wire.
func TestDeploy_PublishRedactsEnvValues(t *testing.T) {
	repo := newFakeRepo()
	stacks := newFakeStackRepo()
	stack := validStack()
	stack.Env = map[string]string{"DB_PASSWORD": "sup3rSecretValue", "PORT": "8080"}
	require.NoError(t, stacks.Create(context.Background(), &stack))
	s := newTestServiceWith(repo, stacks, newFakeContainerRepo(), newFakeProjects())

	_, err := s.Deploy(context.Background(), validRequest())
	require.NoError(t, err)

	raw, err := json.Marshal(repo.of(TopicDeployRequested).Payload)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "sup3rSecretValue", "the secret value must never reach the published payload")
	assert.Contains(t, string(raw), "DB_PASSWORD", "the key still travels so consumers know which env vars exist")

	payload := deployRequestedPayload(t, repo.of(TopicDeployRequested))
	assert.Equal(t, map[string]string{"DB_PASSWORD": "", "PORT": ""}, payload.Env)
}

// TestStackEvents_CarryEnvKeysNeverValues: service.created and service.updated reach every reader and integration, so they carry keys only.
func TestStackEvents_CarryEnvKeysNeverValues(t *testing.T) {
	stacks := newFakeStackRepo()
	projects := newFakeProjects()
	projects.exists["proj-1"] = true
	s := newTestServiceWith(newFakeRepo(), stacks, newFakeContainerRepo(), projects)
	input := validStack()
	input.ID = ""
	input.Env = map[string]string{"DB_PASSWORD": "sup3rSecretValue", "DB_REF": "op://acme/db/password"}
	created, err := s.CreateStack(context.Background(), input, nil)
	require.NoError(t, err)
	changed := *created
	changed.Env = map[string]string{"DB_PASSWORD": "an0therSecretValue", "PORT": "8080"}
	_, err = s.UpdateStack(context.Background(), changed)
	require.NoError(t, err)

	require.Len(t, stacks.outbox, 2)
	for _, evt := range stacks.outbox {
		raw, err := json.Marshal(evt.Payload)
		require.NoError(t, err)
		assert.NotContains(t, string(raw), "SecretValue", evt.Topic)
		assert.NotContains(t, string(raw), "op://", "%s: a reference is held as closely as a value", evt.Topic)
		var e StackEvent
		require.NoError(t, json.Unmarshal(raw, &e))
		assert.Contains(t, e.Stack.Env, "DB_PASSWORD", "%s: the key still travels", evt.Topic)
		assert.True(t, e.Stack.EnvMasked, evt.Topic)
	}
	got, err := s.GetStack(context.Background(), created.ID)
	require.NoError(t, err)
	assert.Equal(t, "an0therSecretValue", got.Env["DB_PASSWORD"], "the stack keeps its values")
}

// deployRequestedPayload decodes an outbox event's payload as
// DeployRequestedEvent, round-tripping through JSON the way the real relay
// does (repo.of returns the Go value the use-case handed to the repo, not
// the wire bytes).
func deployRequestedPayload(t *testing.T, evt eventbus.OutboxEvent) DeployRequestedEvent {
	t.Helper()
	b, err := json.Marshal(evt.Payload)
	require.NoError(t, err)
	var payload DeployRequestedEvent
	require.NoError(t, json.Unmarshal(b, &payload))
	return payload
}

// TestDeploy_GatewayJoinLastStep proves a stack whose network already has a
// gateway watching it carries gateway_container/join_networks on the deploy.requested payload, so the
// runner's last deploy step rejoins it (a compose deploy can recreate its own network on every `up -d`).
func TestDeploy_GatewayJoinLastStep(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)
	s.SetGatewayJoin(fakeGatewayJoin{containers: map[string]string{"api_default": "gateway-container"}})

	_, err := s.Deploy(context.Background(), validRequest())
	require.NoError(t, err)

	payload := deployRequestedPayload(t, repo.of(TopicDeployRequested))
	assert.Equal(t, "gateway-container", payload.GatewayContainer)
	assert.Equal(t, []string{"api_default"}, payload.JoinNetworks)
}

// TestDeploy_NoGatewayJoinWhenNoneServesTheNetwork covers the common case: no gateway watches this stack's
// network yet, so the deploy carries no join step at all.
func TestDeploy_NoGatewayJoinWhenNoneServesTheNetwork(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)
	s.SetGatewayJoin(fakeGatewayJoin{containers: map[string]string{}})

	_, err := s.Deploy(context.Background(), validRequest())
	require.NoError(t, err)

	payload := deployRequestedPayload(t, repo.of(TopicDeployRequested))
	assert.Empty(t, payload.GatewayContainer)
	assert.Empty(t, payload.JoinNetworks)
}

// A deploy names the stack's services some exposure routes to, which the runner swaps; a failed lookup swaps nothing.
func TestDeploy_SwapServices_NameTheRoutedServices(t *testing.T) {
	tests := []struct {
		name string
		join fakeGatewayJoin
		want []string
	}{
		{name: "routed services are named", join: fakeGatewayJoin{routed: []string{"c-web", "c-elsewhere"}}, want: []string{"web"}},
		{name: "nothing routed swaps nothing", join: fakeGatewayJoin{}},
		{name: "a failed lookup swaps nothing", join: fakeGatewayJoin{routed: []string{"c-web"}, err: assert.AnError}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeRepo()
			stacks := newFakeStackRepo()
			stack := validStack()
			require.NoError(t, stacks.Create(t.Context(), &stack))
			containers := newFakeContainerRepo()
			require.NoError(t, containers.Create(t.Context(), &Container{ID: "c-web", StackID: stack.ID, Name: "web"}))
			require.NoError(t, containers.Create(t.Context(), &Container{ID: "c-db", StackID: stack.ID, Name: "db"}))
			s := newTestServiceWith(repo, stacks, containers, newFakeProjects())
			s.SetGatewayJoin(tt.join)

			_, err := s.Deploy(t.Context(), validRequest())
			require.NoError(t, err)

			assert.Equal(t, tt.want, deployRequestedPayload(t, repo.of(TopicDeployRequested)).SwapServices)
		})
	}
}

func TestDeploy_PortsPassThrough(t *testing.T) {
	repo := newFakeRepo()
	stacks := newFakeStackRepo()
	stack := validStack()
	stack.Strategy = StrategyRun
	stack.ComposePath = ""
	stack.DockerNetwork = "net1"
	stack.Ports = []string{"80:80", "443:443"}
	require.NoError(t, stacks.Create(context.Background(), &stack))
	s := newTestServiceWith(repo, stacks, newFakeContainerRepo(), newFakeProjects())

	req := DeployRequest{StackID: "svc-1", Image: "traefik:v3"}
	_, err := s.Deploy(context.Background(), req)
	require.NoError(t, err)

	payload := deployRequestedPayload(t, repo.of(TopicDeployRequested))
	assert.Equal(t, []string{"80:80", "443:443"}, payload.Ports)
	assert.Equal(t, "net1", payload.Network)
}

func TestDeploy_RefBuildKind(t *testing.T) {
	repo := newFakeRepo()
	stacks := newFakeStackRepo()
	stack := validStack()
	stack.BuildSource = &BuildSource{RepoOwner: "org", RepoName: "app", Branch: "main", Dockerfile: "Dockerfile"}
	requireStack(t, stacks, stack)
	s := newTestServiceWith(repo, stacks, newFakeContainerRepo(), newFakeProjects())

	req := DeployRequest{StackID: "svc-1", Ref: "main"}
	got, err := s.Deploy(context.Background(), req)
	require.NoError(t, err)
	assert.Equal(t, StatusPending, got.Status)
	assert.Equal(t, KindBuild, got.Kind, "a ref trigger records a build-kind deploy")
	assert.Equal(t, "main", got.Ref, "the deploy records the ref it was asked to build")

	payload := deployRequestedPayload(t, repo.of(TopicDeployRequested))
	assert.Equal(t, "build", payload.Kind)
	assert.Equal(t, "main", payload.Ref)
	assert.Equal(t, "org/app", payload.Repo)
	assert.Equal(t, "Dockerfile", payload.Dockerfile)
}

func TestDeploy_RefBuildRequiresBuildSource(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)

	_, err := s.Deploy(context.Background(), DeployRequest{StackID: "svc-1", Ref: "main"})
	require.Error(t, err)
	assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	assert.Contains(t, err.Error(), "build source")
	assert.Empty(t, repo.of(TopicDeployRequested).Payload, "nothing is enqueued for an unbuildable stack")
}

func TestDeploy_Provenance(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)

	req := validRequest()
	req.TriggeredBy = "user-1"
	req.RuleID = "rule-1"
	req.RuleName = "auto deploy"
	req.TicketID = "T-42"
	req.PRNumber = 7
	got, err := s.Deploy(context.Background(), req)
	require.NoError(t, err)
	assert.Equal(t, "user-1", got.TriggeredBy)
	assert.Equal(t, "rule-1", got.RuleID)
	assert.Equal(t, "T-42", got.TicketID)
	assert.Equal(t, 7, got.PRNumber)
}

func TestRollback(t *testing.T) {
	t.Run("rolls back to last healthy image", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		now := time.Date(2026, 8, 2, 12, 0, 0, 0, time.UTC)
		require.NoError(t, repo.Create(context.Background(), &Deploy{ID: "d1", StackID: "svc-1", Service: "api", Image: "img:v1", Status: StatusHealthy, CreatedAt: now, UpdatedAt: now}))
		require.NoError(t, repo.Create(context.Background(), &Deploy{ID: "d2", StackID: "svc-1", Service: "api", Image: "img:v2", Status: StatusHealthy, CreatedAt: now.Add(time.Hour), UpdatedAt: now.Add(time.Hour)}))
		require.NoError(t, repo.Create(context.Background(), &Deploy{ID: "d3", StackID: "svc-1", Service: "api", Image: "img:v3", Status: StatusFailed, CreatedAt: now.Add(2 * time.Hour), UpdatedAt: now.Add(2 * time.Hour)}))

		got, err := s.Rollback(context.Background(), "svc-1", "user-1")
		require.NoError(t, err)
		assert.Equal(t, "img:v2", got.Image, "rollback redeploys the last healthy image, not the failed one")
		assert.Equal(t, "user-1", got.TriggeredBy)

		payload := deployRequestedPayload(t, repo.of(TopicDeployRequested))
		assert.Equal(t, "img:v2", payload.Image)
	})
	t.Run("a caller who cannot deploy learns nothing of the stack", func(t *testing.T) {
		s := newTestService(newFakeRepo())
		s.SetGate(refusingGate{refused: []permissions.Action{permissions.DeploysWrite}})
		_, err := s.Rollback(asUser(t), "svc-1", "user-1")
		require.ErrorIs(t, err, apperrs.ErrForbidden, "not that it has no healthy deploy")
	})
	t.Run("no healthy deploy is not found", func(t *testing.T) {
		s := newTestService(newFakeRepo())
		_, err := s.Rollback(context.Background(), "svc-1", "user-1")
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrNotFound))
	})
	t.Run("blank stack is invalid", func(t *testing.T) {
		s := newTestService(newFakeRepo())
		_, err := s.Rollback(context.Background(), " ", "user-1")
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})
}

// refusingGate refuses the listed actions on every stack and lets the rest through.
type refusingGate struct {
	allowGate
	refused []permissions.Action
}

func (g refusingGate) RequireStack(_ context.Context, _, _ string, action permissions.Action) error {
	if slices.Contains(g.refused, action) {
		return fmt.Errorf("%w: %s required", apperrs.ErrForbidden, action)
	}
	return nil
}

// asUser is a signed-in caller; a context with no actor is the server's own work, which the deploy checks let through.
func asUser(t *testing.T) context.Context {
	t.Helper()
	return identity.WithActor(t.Context(), identity.Actor{ID: "user-1"})
}

func TestRetry(t *testing.T) {
	// retryFixture is a build-source stack with one failed deploy per row the test seeds.
	retryFixture := func(t *testing.T, failed ...*Deploy) (*Service, *fakeStackRepo, *fakeRepo) {
		t.Helper()
		repo := newFakeRepo()
		stacks := newFakeStackRepo()
		stack := validStack()
		stack.BuildSource = &BuildSource{RepoOwner: "org", RepoName: "app", Branch: "main", Dockerfile: "Dockerfile"}
		requireStack(t, stacks, stack)
		for _, d := range failed {
			seedDeploy(t, repo, d)
		}
		return newTestServiceWith(repo, stacks, newFakeContainerRepo(), newFakeProjects()), stacks, repo
	}
	failedBuild := func(commit string) *Deploy {
		return &Deploy{ID: "d1", StackID: "svc-1", Service: "api", Kind: KindBuild, Status: StatusFailed, Ref: "main", Commit: commit, CreatedAt: at(1), UpdatedAt: at(1)}
	}

	t.Run("rebuilds the commit the failed deploy built with the stack's current settings", func(t *testing.T) {
		s, stacks, repo := retryFixture(t, failedBuild("9f2c1ab"))
		stacks.stored["svc-1"].Env["DATABASE_URL"] = "postgres://db"

		got, err := s.Retry(t.Context(), "d1", "user-1")
		require.NoError(t, err)
		assert.Equal(t, "user-1", got.TriggeredBy)
		assert.Equal(t, KindBuild, got.Kind)
		assert.Equal(t, "9f2c1ab", got.Ref, "a retry of a retry keeps the commit")

		payload := deployRequestedPayload(t, repo.of(TopicDeployRequested))
		assert.Equal(t, "9f2c1ab", payload.Ref, "the commit, not the branch it came from")
		assert.Equal(t, map[string]string{"PORT": "", "DATABASE_URL": ""}, payload.Env, "the stack as it is now")

		retried, err := json.Marshal(repo.of(TopicDeployRetried).Payload)
		require.NoError(t, err)
		assert.JSONEq(t, `{"id":"`+got.ID+`","retry_of":"d1","stack_id":"svc-1","ref":"9f2c1ab"}`, string(retried))
	})

	t.Run("asks for the ref when the failed deploy never reported a commit", func(t *testing.T) {
		s, _, repo := retryFixture(t, failedBuild(""))

		got, err := s.Retry(t.Context(), "d1", "user-1")
		require.NoError(t, err)
		assert.Equal(t, "main", got.Ref)
		assert.Equal(t, "main", deployRequestedPayload(t, repo.of(TopicDeployRequested)).Ref)
	})

	t.Run("redeploys the image of a failed image deploy", func(t *testing.T) {
		s, _, repo := retryFixture(t, &Deploy{ID: "d1", StackID: "svc-1", Kind: KindDeploy, Status: StatusFailed, Image: "img:v2", CreatedAt: at(1), UpdatedAt: at(1)})

		got, err := s.Retry(t.Context(), "d1", "user-1")
		require.NoError(t, err)
		assert.Equal(t, KindDeploy, got.Kind)
		assert.Equal(t, "img:v2", deployRequestedPayload(t, repo.of(TopicDeployRequested)).Image)
	})

	t.Run("only a failed deploy can be retried", func(t *testing.T) {
		for _, status := range []Status{StatusPending, StatusRunning, StatusHealthy} {
			failed := failedBuild("9f2c1ab")
			failed.Status = status
			s, _, repo := retryFixture(t, failed)

			_, err := s.Retry(t.Context(), "d1", "user-1")
			require.ErrorIs(t, err, apperrs.ErrConflict, string(status))
			assert.Empty(t, repo.of(TopicDeployRetried).Topic, string(status))
		}
	})

	t.Run("a deploy that recorded nothing to rebuild is a conflict", func(t *testing.T) {
		s, _, repo := retryFixture(t, &Deploy{ID: "d1", StackID: "svc-1", Kind: KindBuild, Status: StatusFailed, CreatedAt: at(1), UpdatedAt: at(1)})

		_, err := s.Retry(t.Context(), "d1", "user-1")
		require.ErrorIs(t, err, apperrs.ErrConflict)
		assert.Contains(t, err.Error(), "did not record")
		assert.Empty(t, repo.of(TopicDeployRequested).Topic)
	})

	t.Run("a deploy of a deleted stack is a conflict", func(t *testing.T) {
		s, _, _ := retryFixture(t, &Deploy{ID: "d1", Kind: KindBuild, Status: StatusFailed, Ref: "main", CreatedAt: at(1), UpdatedAt: at(1)})

		_, err := s.Retry(t.Context(), "d1", "user-1")
		require.ErrorIs(t, err, apperrs.ErrConflict)
	})

	t.Run("a caller who cannot deploy is refused", func(t *testing.T) {
		s, _, repo := retryFixture(t, failedBuild("9f2c1ab"))
		s.SetGate(refusingGate{refused: []permissions.Action{permissions.DeploysWrite}})

		_, err := s.Retry(asUser(t), "d1", "user-1")
		require.ErrorIs(t, err, apperrs.ErrForbidden)
		assert.Empty(t, repo.of(TopicDeployRequested).Topic)
	})

	t.Run("a caller who cannot read the deploy learns nothing of its state", func(t *testing.T) {
		healthy := failedBuild("9f2c1ab")
		healthy.Status = StatusHealthy
		s, _, _ := retryFixture(t, healthy)
		s.SetGate(refusingGate{refused: []permissions.Action{permissions.DeploysRead, permissions.DeploysWrite}})

		_, err := s.Retry(asUser(t), "d1", "user-1")
		require.ErrorIs(t, err, apperrs.ErrForbidden, "not the conflict that would tell them it is healthy")
	})

	t.Run("a missing or blank id", func(t *testing.T) {
		s, _, _ := retryFixture(t)
		_, err := s.Retry(t.Context(), "nope", "user-1")
		require.ErrorIs(t, err, apperrs.ErrNotFound)
		_, err = s.Retry(t.Context(), " ", "user-1")
		require.ErrorIs(t, err, apperrs.ErrInvalid)
	})
}

func TestStackCRUD(t *testing.T) {
	t.Run("create derives the slug, persists, and publishes stack.created", func(t *testing.T) {
		stacks := newFakeStackRepo()
		projects := newFakeProjects()
		projects.exists["proj-1"] = true
		s := newTestServiceWith(newFakeRepo(), stacks, newFakeContainerRepo(), projects)

		input := validStack()
		input.ID = ""
		input.Slug = ""
		got, err := s.CreateStack(context.Background(), input, nil)
		require.NoError(t, err)
		assert.NotEmpty(t, got.ID)
		assert.Equal(t, "api", got.Slug)
		assert.True(t, got.Managed)
		assert.Contains(t, stacks.topics(), TopicStackCreated)

		evt := stacks.outbox[len(stacks.outbox)-1]
		require.Equal(t, TopicStackCreated, evt.Topic)
		b, err := json.Marshal(evt.Payload)
		require.NoError(t, err)
		var e StackEvent
		require.NoError(t, json.Unmarshal(b, &e))
		assert.Equal(t, "api", e.Stack.Name)
	})
	t.Run("a compose stack with no explicit compose path defaults to docker-compose.yml", func(t *testing.T) {
		stacks := newFakeStackRepo()
		projects := newFakeProjects()
		projects.exists["proj-1"] = true
		s := newTestServiceWith(newFakeRepo(), stacks, newFakeContainerRepo(), projects)

		input := validStack()
		input.ID = ""
		input.ComposePath = ""
		got, err := s.CreateStack(context.Background(), input, nil)
		require.NoError(t, err)
		assert.Equal(t, "docker-compose.yml", got.ComposePath)
	})
	t.Run("a run stack with no declared list gets exactly one pending service named after the slug", func(t *testing.T) {
		stacks := newFakeStackRepo()
		containers := newFakeContainerRepo()
		projects := newFakeProjects()
		projects.exists["proj-1"] = true
		s := newTestServiceWith(newFakeRepo(), stacks, containers, projects)

		input := validStack()
		input.ID = ""
		input.Strategy = StrategyRun
		input.ComposePath = ""
		input.DockerNetwork = "net1"
		got, err := s.CreateStack(context.Background(), input, nil)
		require.NoError(t, err)

		svcs, err := s.ListServices(context.Background(), got.ID)
		require.NoError(t, err)
		require.Len(t, svcs, 1)
		assert.Equal(t, got.Slug, svcs[0].Name)
		assert.Equal(t, ServiceStatusPending, svcs[0].Status)
	})
	t.Run("a compose stack gets one pending service per declared entry", func(t *testing.T) {
		stacks := newFakeStackRepo()
		containers := newFakeContainerRepo()
		projects := newFakeProjects()
		projects.exists["proj-1"] = true
		s := newTestServiceWith(newFakeRepo(), stacks, containers, projects)

		input := validStack()
		input.ID = ""
		got, err := s.CreateStack(context.Background(), input, map[string]Declared{
			"web": {Image: "nginx"},
			"db":  {Image: "postgres"},
		})
		require.NoError(t, err)

		svcs, err := s.ListServices(context.Background(), got.ID)
		require.NoError(t, err)
		require.Len(t, svcs, 2)
		var names []string
		for _, svc := range svcs {
			names = append(names, svc.Name)
			assert.Equal(t, ServiceStatusPending, svc.Status)
		}
		assert.ElementsMatch(t, []string{"web", "db"}, names)
	})
	t.Run("duplicate slug on same machine is a conflict", func(t *testing.T) {
		stacks := newFakeStackRepo()
		projects := newFakeProjects()
		projects.exists["proj-1"] = true
		s := newTestServiceWith(newFakeRepo(), stacks, newFakeContainerRepo(), projects)
		first := validStack()
		first.ID = ""
		_, err := s.CreateStack(context.Background(), first, nil)
		require.NoError(t, err)

		second := validStack()
		second.ID = ""
		_, err = s.CreateStack(context.Background(), second, nil)
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrConflict))
		assert.Contains(t, err.Error(), "already exists on machine")
	})
	t.Run("same name on different machine is allowed", func(t *testing.T) {
		stacks := newFakeStackRepo()
		projects := newFakeProjects()
		projects.exists["proj-1"] = true
		s := newTestServiceWith(newFakeRepo(), stacks, newFakeContainerRepo(), projects)
		first := validStack()
		first.ID = ""
		_, err := s.CreateStack(context.Background(), first, nil)
		require.NoError(t, err)

		dup := validStack()
		dup.ID = ""
		dup.Machine = "other:22"
		_, err = s.CreateStack(context.Background(), dup, nil)
		require.NoError(t, err)
	})
	t.Run("unknown project is invalid", func(t *testing.T) {
		stacks := newFakeStackRepo()
		projects := newFakeProjects()
		s := newTestServiceWith(newFakeRepo(), stacks, newFakeContainerRepo(), projects)
		input := validStack()
		input.ID = ""
		_, err := s.CreateStack(context.Background(), input, nil)
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
		assert.Contains(t, err.Error(), "does not exist")
	})
	t.Run("build source must reference a project repo", func(t *testing.T) {
		stacks := newFakeStackRepo()
		projects := newFakeProjects()
		projects.exists["proj-1"] = true
		projects.repos["proj-1"] = []string{"acme/api"}
		s := newTestServiceWith(newFakeRepo(), stacks, newFakeContainerRepo(), projects)

		stack := validStack()
		stack.ID = ""
		stack.BuildSource = &BuildSource{RepoOwner: "acme", RepoName: "api"}
		_, err := s.CreateStack(context.Background(), stack, nil)
		require.NoError(t, err)

		bad := validStack()
		bad.ID = ""
		bad.Machine = "other:22"
		bad.BuildSource = &BuildSource{RepoOwner: "other", RepoName: "thing"}
		_, err = s.CreateStack(context.Background(), bad, nil)
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
		assert.Contains(t, err.Error(), "not in project")
	})
	t.Run("get requires id", func(t *testing.T) {
		s := newTestService(newFakeRepo())
		_, err := s.GetStack(context.Background(), " ")
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})
	t.Run("get returns the stack", func(t *testing.T) {
		s := newTestService(newFakeRepo())
		got, err := s.GetStack(context.Background(), "svc-1")
		require.NoError(t, err)
		assert.Equal(t, "api", got.Name)
	})
	t.Run("list without a project spans every project", func(t *testing.T) {
		stacks := newFakeStackRepo()
		projects := newFakeProjects()
		projects.exists["proj-1"] = true
		projects.exists["proj-2"] = true
		s := newTestServiceWith(newFakeRepo(), stacks, newFakeContainerRepo(), projects)
		first := validStack()
		first.ID = ""
		_, err := s.CreateStack(context.Background(), first, nil)
		require.NoError(t, err)
		other := validStack()
		other.ID = ""
		other.Name = "worker"
		other.ProjectID = "proj-2"
		_, err = s.CreateStack(context.Background(), other, nil)
		require.NoError(t, err)

		got, err := s.ListStacks(context.Background(), "")
		require.NoError(t, err)
		assert.Len(t, got, 2)
	})
	t.Run("list scopes to project", func(t *testing.T) {
		stacks := newFakeStackRepo()
		projects := newFakeProjects()
		projects.exists["proj-1"] = true
		s := newTestServiceWith(newFakeRepo(), stacks, newFakeContainerRepo(), projects)
		input := validStack()
		input.ID = ""
		_, err := s.CreateStack(context.Background(), input, nil)
		require.NoError(t, err)

		got, err := s.ListStacks(context.Background(), "proj-1")
		require.NoError(t, err)
		require.Len(t, got, 1)
		other, err := s.ListStacks(context.Background(), "proj-2")
		require.NoError(t, err)
		assert.Empty(t, other)
	})
	t.Run("update publishes stack.updated and keeps the slug fixed", func(t *testing.T) {
		stacks := newFakeStackRepo()
		projects := newFakeProjects()
		projects.exists["proj-1"] = true
		s := newTestServiceWith(newFakeRepo(), stacks, newFakeContainerRepo(), projects)
		input := validStack()
		input.ID = ""
		created, err := s.CreateStack(context.Background(), input, nil)
		require.NoError(t, err)

		updated := *created
		updated.Name = "api-v2"
		got, err := s.UpdateStack(context.Background(), updated)
		require.NoError(t, err)
		assert.Equal(t, "api-v2", got.Name)
		assert.Equal(t, "api", got.Slug, "slug is derived once at creation and never re-derived")
		assert.Contains(t, stacks.topics(), TopicStackUpdated)

		persisted, err := s.GetStack(context.Background(), created.ID)
		require.NoError(t, err)
		assert.Equal(t, "api-v2", persisted.Name)
	})
	t.Run("update requires id", func(t *testing.T) {
		s := newTestService(newFakeRepo())
		_, err := s.UpdateStack(context.Background(), validStack())
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})
	t.Run("update with a build source links the repo and flips managed", func(t *testing.T) {
		stacks := newFakeStackRepo()
		projects := newFakeProjects()
		projects.exists["proj-1"] = true
		s := newTestServiceWith(newFakeRepo(), stacks, newFakeContainerRepo(), projects)
		unmanaged := validStack()
		unmanaged.Managed = false
		requireStack(t, stacks, unmanaged)

		updated := unmanaged
		updated.BuildSource = &BuildSource{RepoOwner: "oscar97", RepoName: "app", Branch: "main", ComposePath: "docker-compose.yml"}
		got, err := s.UpdateStack(context.Background(), updated)
		require.NoError(t, err)
		assert.True(t, got.Managed, "attaching a build source flips an unmanaged stack to managed")
		assert.Contains(t, projects.repos["proj-1"], "oscar97/app")
	})
	t.Run("update on an already-managed stack stays managed with no build source", func(t *testing.T) {
		stacks := newFakeStackRepo()
		projects := newFakeProjects()
		projects.exists["proj-1"] = true
		s := newTestServiceWith(newFakeRepo(), stacks, newFakeContainerRepo(), projects)
		managed := validStack()
		managed.BuildSource = &BuildSource{RepoOwner: "oscar97", RepoName: "app"}
		requireStack(t, stacks, managed)
		projects.repos["proj-1"] = []string{"oscar97/app"}

		updated := managed
		updated.BuildSource = nil
		got, err := s.UpdateStack(context.Background(), updated)
		require.NoError(t, err)
		assert.True(t, got.Managed, "an update never flips a managed stack back to unmanaged")
	})
	t.Run("update with no build source on either side leaves managed untouched and never links", func(t *testing.T) {
		stacks := newFakeStackRepo()
		projects := newFakeProjects()
		projects.exists["proj-1"] = true
		s := newTestServiceWith(newFakeRepo(), stacks, newFakeContainerRepo(), projects)
		unmanaged := validStack()
		unmanaged.Managed = false
		requireStack(t, stacks, unmanaged)

		updated := unmanaged
		updated.Name = "api-renamed"
		got, err := s.UpdateStack(context.Background(), updated)
		require.NoError(t, err)
		assert.False(t, got.Managed)
		assert.Empty(t, projects.repos["proj-1"])
	})
	t.Run("delete publishes stack.deleted, drops services, and keeps deploys", func(t *testing.T) {
		repo := newFakeRepo()
		stacks := newFakeStackRepo()
		containers := newFakeContainerRepo()
		projects := newFakeProjects()
		projects.exists["proj-1"] = true
		s := newTestServiceWith(repo, stacks, containers, projects)
		input := validStack()
		input.ID = ""
		input.Strategy = StrategyRun
		input.ComposePath = ""
		input.DockerNetwork = "net1"
		created, err := s.CreateStack(context.Background(), input, nil)
		require.NoError(t, err)
		now := time.Date(2026, 8, 2, 12, 0, 0, 0, time.UTC)
		require.NoError(t, repo.Create(context.Background(), &Deploy{ID: "d1", StackID: created.ID, Service: "api", Status: StatusHealthy, CreatedAt: now, UpdatedAt: now}))

		require.NoError(t, s.DeleteStack(context.Background(), created.ID))
		assert.Contains(t, stacks.topics(), TopicStackDeleted)
		_, err = s.GetStack(context.Background(), created.ID)
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrNotFound))
		svcs, err := containers.ListByStack(context.Background(), created.ID)
		require.NoError(t, err)
		assert.Empty(t, svcs, "services are dropped with the stack")
		deploys, err := s.ListByStackID(context.Background(), created.ID)
		require.NoError(t, err)
		require.Len(t, deploys, 1, "deploy history is kept on stack delete")
	})
	t.Run("delete tells the machine's runner what to remove, and that an imported stack's containers are not Nexul's", func(t *testing.T) {
		for name, tc := range map[string]struct {
			strategy Strategy
			managed  bool
		}{
			"a run stack":       {strategy: StrategyRun, managed: true},
			"a compose stack":   {strategy: StrategyCompose, managed: true},
			"an imported stack": {strategy: StrategyCompose, managed: false},
		} {
			t.Run(name, func(t *testing.T) {
				stacks := newFakeStackRepo()
				s := newTestServiceWith(newFakeRepo(), stacks, newFakeContainerRepo(), newFakeProjects())
				stack := validStack()
				stack.ID, stack.ProjectID, stack.Machine, stack.Strategy = "st-1", "", "host-a", tc.strategy
				stack.Slug, stack.Managed = "edge", tc.managed
				stacks.stored[stack.ID] = &stack

				require.NoError(t, s.DeleteStack(t.Context(), stack.ID))

				require.Len(t, stacks.outbox, 1)
				assert.Equal(t, StackDeletedEvent{
					ID: stack.ID, Name: stack.Name, ServiceIDs: []string{}, Machine: "host-a", Slug: "edge", Strategy: tc.strategy, Managed: tc.managed, OwnContainers: []string{},
				}, stacks.outbox[0].Payload)
			})
		}
	})
	t.Run("delete releases the stack's hostnames via the exposure manager", func(t *testing.T) {
		repo := newFakeRepo()
		stacks := newFakeStackRepo()
		containers := newFakeContainerRepo()
		projects := newFakeProjects()
		projects.exists["proj-1"] = true
		s := newTestServiceWith(repo, stacks, containers, projects)
		exposures := newFakeExposureManager()
		s.SetExposureManager(exposures)
		input := validStack()
		input.ID = ""
		input.Strategy = StrategyRun
		input.ComposePath = ""
		input.DockerNetwork = "net1"
		created, err := s.CreateStack(context.Background(), input, nil)
		require.NoError(t, err)
		require.NoError(t, s.DeleteStack(context.Background(), created.ID))

		assert.Equal(t, []string{created.ID}, exposures.removes)
	})
	t.Run("delete requires id", func(t *testing.T) {
		s := newTestService(newFakeRepo())
		err := s.DeleteStack(context.Background(), " ")
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})
	t.Run("delete missing is not found", func(t *testing.T) {
		s := newTestService(newFakeRepo())
		err := s.DeleteStack(context.Background(), "nope")
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrNotFound))
	})
}

func TestHandleStatusChanged(t *testing.T) {
	t.Run("malformed payload is fatal", func(t *testing.T) {
		s := newTestService(newFakeRepo())
		err := s.HandleStatusChanged(context.Background(), eventbus.Event{Payload: json.RawMessage(`{not json`)})
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrFatal))
	})
	t.Run("unknown status is fatal", func(t *testing.T) {
		s := newTestService(newFakeRepo())
		ev := eventbus.Event{Payload: mustMarshal(t, DeployStatusChangedEvent{ID: "d1", Status: "exploded"})}
		err := s.HandleStatusChanged(context.Background(), ev)
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrFatal))
	})
	t.Run("healthy lands the record and enqueues deploy.updated with the status", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		require.NoError(t, repo.Create(context.Background(), &Deploy{ID: "d1", StackID: "s1", Status: StatusPending}))
		require.NoError(t, s.HandleStatusChanged(context.Background(), eventbus.Event{Payload: mustMarshal(t, DeployStatusChangedEvent{ID: "d1", Status: string(StatusHealthy)})}))

		got, err := repo.GetByID(context.Background(), "d1")
		require.NoError(t, err)
		assert.Equal(t, StatusHealthy, got.Status)
		assert.Equal(t, []DeployUpdatedEvent{{ID: "d1", Status: "healthy", StackID: "s1"}}, repo.updatedEvents())
	})
	t.Run("a reported commit lands on the deploy, failed or healthy", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		require.NoError(t, repo.Create(context.Background(), &Deploy{ID: "d1", StackID: "s1", Status: StatusPending}))
		require.NoError(t, s.HandleStatusChanged(context.Background(), eventbus.Event{Payload: mustMarshal(t, DeployStatusChangedEvent{ID: "d1", Status: string(StatusFailed), Error: "build failed", Commit: "9f2c1ab"})}))

		got, err := repo.GetByID(context.Background(), "d1")
		require.NoError(t, err)
		assert.Equal(t, "9f2c1ab", got.Commit)
		assert.Equal(t, StatusFailed, got.Status)
	})
	t.Run("failed appends the error as a phase-less log line", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		require.NoError(t, repo.Create(context.Background(), &Deploy{ID: "d1", Status: StatusPending}))
		require.NoError(t, s.HandleStatusChanged(context.Background(), eventbus.Event{Payload: mustMarshal(t, DeployStatusChangedEvent{ID: "d1", Status: string(StatusFailed), Error: "oom-killed"})}))

		got, err := repo.GetByID(context.Background(), "d1")
		require.NoError(t, err)
		assert.Equal(t, StatusFailed, got.Status)
		lines, err := s.Log(context.Background(), "d1", 0)
		require.NoError(t, err)
		require.Len(t, lines, 1)
		assert.Equal(t, LogLine{Seq: 1, TS: s.now().UnixMilli(), Phase: "", Text: "deploy failed: oom-killed"}, lines[0])
	})
	t.Run("failed with a log write error is reported", func(t *testing.T) {
		repo := newFakeRepo()
		repo.appendErr = errors.New("disk full")
		s := newTestService(repo)
		require.NoError(t, repo.Create(context.Background(), &Deploy{ID: "d1", Status: StatusPending}))
		err := s.HandleStatusChanged(context.Background(), eventbus.Event{Payload: mustMarshal(t, DeployStatusChangedEvent{ID: "d1", Status: string(StatusFailed), Error: "oom-killed"})})
		require.ErrorContains(t, err, "disk full")
	})
	t.Run("invalid transition is rejected", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		// healthy is terminal; nothing may move a healthy deploy.
		require.NoError(t, repo.Create(context.Background(), &Deploy{ID: "d1", Status: StatusHealthy}))
		err := s.HandleStatusChanged(context.Background(), eventbus.Event{Payload: mustMarshal(t, DeployStatusChangedEvent{ID: "d1", Status: string(StatusFailed)})})
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})
	t.Run("redelivered terminal event is a no-op (idempotent)", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		require.NoError(t, repo.Create(context.Background(), &Deploy{ID: "d1", Status: StatusFailed}))
		// at-least-once redelivery of the same terminal event must not error.
		require.NoError(t, s.HandleStatusChanged(context.Background(), eventbus.Event{Payload: mustMarshal(t, DeployStatusChangedEvent{ID: "d1", Status: string(StatusFailed), Error: "cancelled"})}))
		got, err := repo.GetByID(context.Background(), "d1")
		require.NoError(t, err)
		assert.Equal(t, StatusFailed, got.Status)
		assert.Empty(t, repo.updatedEvents(), "an unchanged status announces nothing")
	})
	t.Run("missing deploy is an error", func(t *testing.T) {
		s := newTestService(newFakeRepo())
		err := s.HandleStatusChanged(context.Background(), eventbus.Event{Payload: mustMarshal(t, DeployStatusChangedEvent{ID: "nope", Status: string(StatusHealthy)})})
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrNotFound))
	})
	t.Run("healthy with an address stores it on the record", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		require.NoError(t, repo.Create(context.Background(), &Deploy{ID: "d1", Status: StatusPending}))
		require.NoError(t, s.HandleStatusChanged(context.Background(), eventbus.Event{Payload: mustMarshal(t, DeployStatusChangedEvent{ID: "d1", Status: string(StatusHealthy), Address: "172.18.0.4"})}))

		got, err := repo.GetByID(context.Background(), "d1")
		require.NoError(t, err)
		assert.Equal(t, "172.18.0.4", got.Address)
	})
	t.Run("an event without an address leaves the record untouched", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		require.NoError(t, repo.Create(context.Background(), &Deploy{ID: "d1", Status: StatusPending, Address: "172.18.0.4"}))
		require.NoError(t, s.HandleStatusChanged(context.Background(), eventbus.Event{Payload: mustMarshal(t, DeployStatusChangedEvent{ID: "d1", Status: string(StatusHealthy)})}))

		got, err := repo.GetByID(context.Background(), "d1")
		require.NoError(t, err)
		assert.Equal(t, "172.18.0.4", got.Address, "an event with no address must not clear a previously reported one")
	})

	t.Run("reconcile upserts observed services and stops missing ones", func(t *testing.T) {
		repo := newFakeRepo()
		containers := newFakeContainerRepo()
		stacks := newFakeStackRepo()
		require.NoError(t, stacks.Create(context.Background(), &Stack{ID: "svc-1", Name: "api", Slug: "api"}))
		s := newTestServiceWith(repo, stacks, containers, newFakeProjects())
		require.NoError(t, repo.Create(context.Background(), &Deploy{ID: "d1", StackID: "svc-1", Status: StatusPending}))
		require.NoError(t, containers.Create(context.Background(), &Container{
			ID: "c-web", StackID: "svc-1", Name: "web", Declared: Declared{Image: "nginx"}, Status: ServiceStatusPending,
		}))
		require.NoError(t, containers.Create(context.Background(), &Container{
			ID: "c-worker", StackID: "svc-1", Name: "worker", Status: ServiceStatusPending,
		}))

		ev := DeployStatusChangedEvent{
			ID: "d1", Status: string(StatusHealthy),
			Services: []ObservedService{
				{
					Name: "web", ContainerName: "api-web-1", Image: "nginx:1", Status: "healthy",
					Networks:    []Network{{Name: "api_default", Address: "172.18.0.2"}},
					Ports:       []string{"8080:80/tcp"},
					Healthcheck: new(true),
				},
				{Name: "cache", ContainerName: "api-cache-1", Image: "redis:7", Status: "running"},
			},
		}
		require.NoError(t, s.HandleStatusChanged(context.Background(), eventbus.Event{Payload: mustMarshal(t, ev)}))

		services, err := containers.ListByStack(context.Background(), "svc-1")
		require.NoError(t, err)
		byName := map[string]*Container{}
		for _, svc := range services {
			byName[svc.Name] = svc
		}
		require.Len(t, byName, 3)

		web := byName["web"]
		assert.Equal(t, "c-web", web.ID, "an observed service matching an existing row keeps its id")
		assert.Equal(t, ServiceStatusHealthy, web.Status)
		assert.Equal(t, "nginx", web.Declared.Image, "the compose parse's declared data survives an observation upsert")
		assert.Equal(t, "api-web-1", web.ContainerName)
		assert.Equal(t, []Network{{Name: "api_default", Address: "172.18.0.2"}}, web.Networks)
		assert.Equal(t, []string{"8080:80/tcp"}, web.Ports)
		assert.Equal(t, new(true), web.Healthcheck, "whether the container has a healthcheck is kept for the stack page")

		worker := byName["worker"]
		assert.Equal(t, ServiceStatusStopped, worker.Status, "a service missing from the report is marked stopped, never deleted")

		cache := byName["cache"]
		assert.NotEmpty(t, cache.ID, "a container the report finds with no matching row gets a fresh id")
		assert.Equal(t, ServiceStatusRunning, cache.Status)
		assert.Nil(t, cache.Healthcheck, "a runner that does not say leaves it unknown")
	})

	t.Run("the containers land before the deploy ends, and not for a status it refuses", func(t *testing.T) {
		repo := newFakeRepo()
		containers := newFakeContainerRepo()
		stacks := newFakeStackRepo()
		require.NoError(t, stacks.Create(t.Context(), &Stack{ID: "svc-1", Name: "api", Slug: "api"}))
		s := newTestServiceWith(repo, stacks, containers, newFakeProjects())
		require.NoError(t, repo.Create(t.Context(), &Deploy{ID: "d1", StackID: "svc-1", Status: StatusPending}))
		require.NoError(t, repo.Create(t.Context(), &Deploy{ID: "d2", StackID: "svc-1", Status: StatusFailed}))
		var during []Status
		containers.onUpsert = func() {
			d, err := repo.GetByID(t.Context(), "d1")
			require.NoError(t, err)
			during = append(during, d.Status)
		}
		report := func(id, image string) error {
			return s.HandleStatusChanged(t.Context(), eventbus.Event{Payload: mustMarshal(t, DeployStatusChangedEvent{
				ID: id, Status: string(StatusHealthy), Services: []ObservedService{{Name: "api", ContainerName: "api", Image: image, Status: "running"}},
			})})
		}

		require.NoError(t, report("d1", "api:2"))
		assert.Equal(t, []Status{StatusPending}, during, "a page that reads them on the deploy's last frame finds the new ones")
		require.Error(t, report("d2", "api:1"))
		assert.Len(t, during, 1)
	})

	t.Run("a compose stack's placeholder row leaves once a report shows what runs", func(t *testing.T) {
		repo := newFakeRepo()
		containers := newFakeContainerRepo()
		stacks := newFakeStackRepo()
		require.NoError(t, stacks.Create(context.Background(), &Stack{ID: "svc-1", Name: "shop", Slug: "shop", Strategy: StrategyCompose}))
		s := newTestServiceWith(repo, stacks, containers, newFakeProjects())
		require.NoError(t, repo.Create(context.Background(), &Deploy{ID: "d1", StackID: "svc-1", Status: StatusPending}))
		for _, svc := range declaredServices(&Stack{ID: "svc-1", Slug: "shop"}, nil) {
			require.NoError(t, containers.Create(context.Background(), &svc))
		}

		ev := DeployStatusChangedEvent{ID: "d1", Status: string(StatusHealthy), Services: []ObservedService{
			{Name: "api", ContainerName: "shop-api-1", Status: "healthy"},
			{Name: "web", ContainerName: "shop-web-1", Status: "running"},
		}}
		require.NoError(t, s.HandleStatusChanged(context.Background(), eventbus.Event{Payload: mustMarshal(t, ev)}))

		services, err := containers.ListByStack(context.Background(), "svc-1")
		require.NoError(t, err)
		names := []string{}
		for _, svc := range services {
			names = append(names, svc.Name)
		}
		assert.ElementsMatch(t, []string{"api", "web"}, names, "the guess named after the stack never ran, so it is no service")
	})

	t.Run("a compose stack's placeholder keeps what a hostname points at", func(t *testing.T) {
		api := ObservedService{Name: "api", ContainerName: "shop-api-1", Status: "healthy"}
		web := ObservedService{Name: "web", ContainerName: "shop-web-1", Status: "running"}
		for name, tt := range map[string]struct {
			observed []ObservedService
			want     string
		}{
			"it becomes the one service that runs":            {[]ObservedService{api}, "api"},
			"it stays beside several, none of which it names": {[]ObservedService{api, web}, "shop"},
		} {
			t.Run(name, func(t *testing.T) {
				repo, containers, stacks := newFakeRepo(), newFakeContainerRepo(), newFakeStackRepo()
				require.NoError(t, stacks.Create(t.Context(), &Stack{ID: "svc-1", Name: "shop", Slug: "shop", Strategy: StrategyCompose}))
				s := newTestServiceWith(repo, stacks, containers, newFakeProjects())
				s.SetGatewayJoin(fakeGatewayJoin{routed: []string{"c-guess"}})
				require.NoError(t, containers.Create(t.Context(), &Container{ID: "c-guess", StackID: "svc-1", Name: "shop", Status: ServiceStatusPending}))
				for _, id := range []string{"d1", "d2"} {
					require.NoError(t, repo.Create(t.Context(), &Deploy{ID: id, StackID: "svc-1", Status: StatusPending}))
					ev := DeployStatusChangedEvent{ID: id, Status: string(StatusHealthy), Services: tt.observed}
					require.NoError(t, s.HandleStatusChanged(t.Context(), eventbus.Event{Payload: mustMarshal(t, ev)}))
				}
				kept, err := containers.Get(t.Context(), "c-guess")
				require.NoError(t, err)
				assert.Equal(t, tt.want, kept.Name)
				all, err := containers.ListByStack(t.Context(), "svc-1")
				require.NoError(t, err)
				assert.Len(t, all, len(tt.observed)*2-1, "no service is there twice")
			})
		}
	})

	t.Run("a failed deploy with no report leaves existing services untouched", func(t *testing.T) {
		repo := newFakeRepo()
		containers := newFakeContainerRepo()
		stacks := newFakeStackRepo()
		require.NoError(t, stacks.Create(context.Background(), &Stack{ID: "svc-1", Name: "api", Slug: "api"}))
		s := newTestServiceWith(repo, stacks, containers, newFakeProjects())
		require.NoError(t, repo.Create(context.Background(), &Deploy{ID: "d1", StackID: "svc-1", Status: StatusPending}))
		require.NoError(t, containers.Create(context.Background(), &Container{ID: "c-web", StackID: "svc-1", Name: "web", Status: ServiceStatusPending}))

		require.NoError(t, s.HandleStatusChanged(context.Background(), eventbus.Event{Payload: mustMarshal(t, DeployStatusChangedEvent{ID: "d1", Status: string(StatusFailed), Error: "boom"})}))

		svc, err := containers.Get(context.Background(), "c-web")
		require.NoError(t, err)
		assert.Equal(t, ServiceStatusPending, svc.Status, "no report means no reconcile; a failed deploy never touches services")
	})
}

func TestService_Reads(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)
	now := time.Date(2026, 8, 2, 12, 0, 0, 0, time.UTC)
	require.NoError(t, repo.Create(context.Background(), &Deploy{ID: "d1", Service: "api", Status: StatusHealthy, CreatedAt: now}))
	require.NoError(t, repo.Create(context.Background(), &Deploy{ID: "d2", Service: "worker", Status: StatusPending, CreatedAt: now}))

	t.Run("get requires id", func(t *testing.T) {
		_, err := s.Get(context.Background(), " ")
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})
	t.Run("get returns the record", func(t *testing.T) {
		got, err := s.Get(context.Background(), "d1")
		require.NoError(t, err)
		assert.Equal(t, "api", got.Service)
	})
	t.Run("get missing is not found", func(t *testing.T) {
		_, err := s.Get(context.Background(), "nope")
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrNotFound))
	})
	t.Run("list returns all", func(t *testing.T) {
		got, err := s.List(context.Background())
		require.NoError(t, err)
		assert.Len(t, got, 2)
	})
	t.Run("list by service requires service", func(t *testing.T) {
		_, err := s.ListByService(context.Background(), "")
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})
	t.Run("list by service scopes", func(t *testing.T) {
		got, err := s.ListByService(context.Background(), "api")
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, "d1", got[0].ID)
	})
	t.Run("list by stack id scopes", func(t *testing.T) {
		require.NoError(t, repo.Create(context.Background(), &Deploy{ID: "d3", StackID: "svc-1", Service: "api", Status: StatusHealthy, CreatedAt: now}))
		got, err := s.ListByStackID(context.Background(), "svc-1")
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, "d3", got[0].ID)
	})
	t.Run("list by status scopes", func(t *testing.T) {
		got, err := s.ListByStatus(context.Background(), StatusPending)
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, "d2", got[0].ID)
	})
	t.Run("list by unknown status is invalid", func(t *testing.T) {
		_, err := s.ListByStatus(context.Background(), Status("bogus"))
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})
}

func TestHandleLog(t *testing.T) {
	t.Run("splits the batch into one row per line and drops the trailing newline", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		require.NoError(t, repo.Create(context.Background(), &Deploy{ID: "d1", StackID: "s1", Status: StatusRunning}))
		ev := DeployLogEvent{ID: "d1", Phase: "checkout", Log: "clone org/app@main\nCloning into '/data/repo'...\n", TS: 1695379028112}
		require.NoError(t, s.HandleLog(context.Background(), eventbus.Event{Payload: mustMarshal(t, ev)}))

		lines, err := s.Log(context.Background(), "d1", 0)
		require.NoError(t, err)
		assert.Equal(t, []LogLine{
			{Seq: 1, TS: 1695379028112, Phase: "checkout", Text: "clone org/app@main"},
			{Seq: 2, TS: 1695379028112, Phase: "checkout", Text: "Cloning into '/data/repo'..."},
		}, lines)
		assert.Equal(t, []DeployUpdatedEvent{{ID: "d1", Status: "running", StackID: "s1"}}, repo.updatedEvents(), "the batch commits with its own deploy.updated row")
	})
	t.Run("a blank line inside the batch is kept, only the trailing one is dropped", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		require.NoError(t, repo.Create(context.Background(), &Deploy{ID: "d1", Status: StatusRunning}))
		ev := DeployLogEvent{ID: "d1", Phase: "build", Log: "a\n\nb", TS: 5}
		require.NoError(t, s.HandleLog(context.Background(), eventbus.Event{Payload: mustMarshal(t, ev)}))

		lines, err := s.Log(context.Background(), "d1", 0)
		require.NoError(t, err)
		require.Len(t, lines, 3)
		assert.Equal(t, "", lines[1].Text)
	})
	t.Run("an empty batch writes nothing", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		require.NoError(t, repo.Create(context.Background(), &Deploy{ID: "d1", Status: StatusRunning}))
		require.NoError(t, s.HandleLog(context.Background(), eventbus.Event{Payload: mustMarshal(t, DeployLogEvent{ID: "d1", Phase: "build", Log: "\n"})}))
		lines, err := s.Log(context.Background(), "d1", 0)
		require.NoError(t, err)
		assert.Empty(t, lines)
		assert.Empty(t, repo.updatedEvents())
	})
	t.Run("a read error before the append is returned for retry", func(t *testing.T) {
		repo := newFakeRepo()
		repo.getErr = errors.New("locked")
		s := newTestService(repo)
		err := s.HandleLog(context.Background(), eventbus.Event{Payload: mustMarshal(t, DeployLogEvent{ID: "d1", Phase: "build", Log: "x"})})
		require.ErrorContains(t, err, "locked")
		assert.False(t, errors.Is(err, apperrs.ErrFatal))
	})
	t.Run("malformed payload is fatal", func(t *testing.T) {
		s := newTestService(newFakeRepo())
		err := s.HandleLog(context.Background(), eventbus.Event{Payload: json.RawMessage(`{`)})
		assert.True(t, errors.Is(err, apperrs.ErrFatal))
	})
	t.Run("missing id is fatal", func(t *testing.T) {
		s := newTestService(newFakeRepo())
		err := s.HandleLog(context.Background(), eventbus.Event{Payload: mustMarshal(t, DeployLogEvent{Log: "x"})})
		assert.True(t, errors.Is(err, apperrs.ErrFatal))
	})
	t.Run("unknown deploy is fatal, not retried", func(t *testing.T) {
		s := newTestService(newFakeRepo())
		err := s.HandleLog(context.Background(), eventbus.Event{Payload: mustMarshal(t, DeployLogEvent{ID: "nope", Phase: "build", Log: "x"})})
		assert.True(t, errors.Is(err, apperrs.ErrFatal))
		assert.True(t, errors.Is(err, apperrs.ErrNotFound))
	})
	t.Run("a transient write error is returned for retry", func(t *testing.T) {
		repo := newFakeRepo()
		repo.appendErr = errors.New("locked")
		s := newTestService(repo)
		require.NoError(t, repo.Create(context.Background(), &Deploy{ID: "d1", Status: StatusRunning}))
		err := s.HandleLog(context.Background(), eventbus.Event{Payload: mustMarshal(t, DeployLogEvent{ID: "d1", Phase: "build", Log: "x"})})
		require.ErrorContains(t, err, "locked")
		assert.False(t, errors.Is(err, apperrs.ErrFatal))
	})
}

func TestLog(t *testing.T) {
	t.Run("unknown deploy is not found", func(t *testing.T) {
		s := newTestService(newFakeRepo())
		_, err := s.Log(context.Background(), "nope", 0)
		assert.True(t, errors.Is(err, apperrs.ErrNotFound))
	})
	t.Run("a deploy with no output yields an empty, non-nil slice", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		require.NoError(t, repo.Create(context.Background(), &Deploy{ID: "d1", Status: StatusPending}))
		lines, err := s.Log(context.Background(), "d1", 0)
		require.NoError(t, err)
		assert.NotNil(t, lines)
		assert.Empty(t, lines)
	})
}

func mustMarshal(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return b
}

func TestService_Cancel(t *testing.T) {
	t.Run("queued deploy publishes cancel_requested", func(t *testing.T) {
		repo := newFakeRepo()
		seedDeploy(t, repo, &Deploy{ID: "d1", Service: "api", Status: StatusPending, CreatedAt: time.Now(), UpdatedAt: time.Now()})
		s := newTestService(repo)

		require.NoError(t, s.Cancel(context.Background(), "d1"))
		b, err := json.Marshal(repo.of(TopicDeployCancelRequested).Payload)
		require.NoError(t, err)
		var ev DeployCancelRequestedEvent
		require.NoError(t, json.Unmarshal(b, &ev))
		assert.Equal(t, "d1", ev.ID)
	})

	t.Run("running deploy publishes cancel_requested", func(t *testing.T) {
		repo := newFakeRepo()
		seedDeploy(t, repo, &Deploy{ID: "d1", Service: "api", Status: StatusRunning, CreatedAt: time.Now(), UpdatedAt: time.Now()})
		s := newTestService(repo)

		require.NoError(t, s.Cancel(context.Background(), "d1"))
		assert.NotEmpty(t, repo.of(TopicDeployCancelRequested).Topic)
	})

	t.Run("terminal deploy is a conflict", func(t *testing.T) {
		for _, st := range []Status{StatusHealthy, StatusFailed} {
			repo := newFakeRepo()
			seedDeploy(t, repo, &Deploy{ID: "d1", Service: "api", Status: st, CreatedAt: time.Now(), UpdatedAt: time.Now()})
			s := newTestService(repo)

			err := s.Cancel(context.Background(), "d1")
			require.Error(t, err)
			assert.True(t, errors.Is(err, apperrs.ErrConflict))
		}
	})

	t.Run("missing deploy is not found", func(t *testing.T) {
		s := newTestService(newFakeRepo())
		err := s.Cancel(context.Background(), "nope")
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrNotFound))
	})

	t.Run("blank id is invalid", func(t *testing.T) {
		s := newTestService(newFakeRepo())
		err := s.Cancel(context.Background(), "  ")
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})

	t.Run("outbox enqueue failure propagates", func(t *testing.T) {
		repo := newFakeRepo()
		repo.cancelErr = assert.AnError
		seedDeploy(t, repo, &Deploy{ID: "d1", Service: "api", Status: StatusPending, CreatedAt: time.Now(), UpdatedAt: time.Now()})
		s := newTestService(repo)

		require.Error(t, s.Cancel(context.Background(), "d1"))
	})
}

// A deploy.requested payload says who started the deploy and when it was created, so a runner's queue can show both.
func TestDeploy_RequestedEvent_CarriesWhoStartedItAndWhen(t *testing.T) {
	tests := []struct {
		name        string
		triggeredBy string
	}{
		{"started by a person", "user-1"},
		{"started by nobody", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeRepo()
			s := newTestService(repo)
			req := validRequest()
			req.TriggeredBy = tt.triggeredBy

			d, err := s.Deploy(context.Background(), req)
			require.NoError(t, err)

			payload := deployRequestedPayload(t, repo.of(TopicDeployRequested))
			assert.Equal(t, tt.triggeredBy, payload.TriggeredBy)
			assert.True(t, payload.RequestedAt.Equal(d.CreatedAt), "requested_at is the deploy's creation time")
			assert.Equal(t, time.Date(2026, 8, 2, 12, 0, 0, 0, time.UTC), payload.RequestedAt.UTC())
		})
	}
}

func TestGuessedService(t *testing.T) {
	compose := &Stack{Slug: "shop", Strategy: StrategyCompose}
	guess := []*Container{{Name: "shop"}}
	seen := func(names ...string) DeployStatusChangedEvent {
		var p DeployStatusChangedEvent
		for i, n := range names {
			p.Services = append(p.Services, ObservedService{Name: n, ContainerName: fmt.Sprintf("shop-%s-%d", n, i+1)})
		}
		return p
	}
	partial := seen("db")
	partial.ServicesPartial = true
	for name, tt := range map[string]struct {
		stack      *Stack
		containers []*Container
		report     DeployStatusChangedEvent
		want       string
	}{
		"the one service":                    {compose, guess, seen("web"), "web"},
		"one service with two replicas":      {compose, guess, seen("web", "web"), "web"},
		"several services":                   {compose, guess, seen("api", "web"), ""},
		"a report with a container left out": {compose, guess, partial, ""},
		"no report":                          {compose, guess, seen(), ""},
		"a service the stack was made with":  {compose, []*Container{{Name: "web"}}, seen("worker"), ""},
		"a row that ran":                     {compose, []*Container{{Name: "shop", ContainerName: "shop-shop-1"}}, seen("web"), ""},
		"a run stack":                        {&Stack{Slug: "shop", Strategy: StrategyRun}, guess, seen("web"), ""},
	} {
		assert.Equal(t, tt.want, GuessedService(tt.stack, tt.containers, tt.report), name)
	}
}
