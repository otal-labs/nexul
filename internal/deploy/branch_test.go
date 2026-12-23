package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// fakeGatewayLookup is an in-memory deploy.GatewayLookup for use-case tests.
type fakeGatewayLookup struct {
	networks map[string]bool
	// tunnels is that every gateway is a tunnel.
	tunnels bool
}

func (f fakeGatewayLookup) NetworkHasGateway(_ context.Context, network string) (bool, error) {
	return f.networks[network], nil
}

func (f fakeGatewayLookup) NetworkHasProxy(_ context.Context, network string) (bool, error) {
	return f.networks[network] && !f.tunnels, nil
}

// fakeGatewayJoin is an in-memory deploy.GatewayJoin for use-case tests.
type fakeGatewayJoin struct {
	containers map[string]string
	routed     []string
	err        error
}

func (f fakeGatewayJoin) RoutedContainerIDs(context.Context) ([]string, error) {
	return f.routed, f.err
}

func (f fakeGatewayJoin) GatewayForStackNetwork(_ context.Context, _, network string) (string, bool, error) {
	if f.err != nil {
		return "", false, f.err
	}
	container, ok := f.containers[network]
	return container, ok, nil
}

// fakeExposureManager is an in-memory deploy.ExposureManager for use-case tests, keyed by stack id.
type fakeExposureManager struct {
	mu          sync.Mutex
	exposures   map[string][]HostnameRoute
	networks    map[string]string
	tunnels     map[string][]string
	ensureCalls int
	removeCalls int
	removes     []string
}

func newFakeExposureManager() *fakeExposureManager {
	return &fakeExposureManager{exposures: map[string][]HostnameRoute{}, networks: map[string]string{}}
}

func (f *fakeExposureManager) EnsureExposures(_ context.Context, stack *Stack, network string, want []HostnameRoute) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ensureCalls++
	f.exposures[stack.ID], f.networks[stack.ID] = want, network
	return nil
}

func (f *fakeExposureManager) HostnamesOf(_ context.Context, stackID string) ([]HostnameRoute, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.exposures[stackID], nil
}

func (f *fakeExposureManager) TunnelHostnames(_ context.Context, stackIDs, _ []string) ([]string, error) {
	var out []string
	for _, id := range stackIDs {
		out = append(out, f.tunnels[id]...)
	}
	return out, nil
}

func (*fakeExposureManager) GatewayMachines(context.Context, []string) ([]string, error) {
	return nil, nil
}

func (f *fakeExposureManager) RemoveExposures(_ context.Context, stack *Stack, _ []*Container) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removeCalls++
	f.removes = append(f.removes, stack.ID)
	delete(f.exposures, stack.ID)
	return nil
}

func (f *fakeExposureManager) get(stackID string) (HostnameRoute, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.exposures[stackID]) == 0 {
		return HostnameRoute{}, false
	}
	return f.exposures[stackID][0], true
}

// validRunStack is a run-strategy, repo-driven base stack — the shape a
// branch deploy rule needs (a docker network to join and a build source to
// build the pushed ref from).
func validRunStack() Stack {
	return Stack{
		ID:            "svc-1",
		ProjectID:     "proj-1",
		Name:          "api",
		Slug:          "api",
		Machine:       "10.0.0.1:22",
		Strategy:      StrategyRun,
		DockerNetwork: "app-net",
		Env:           map[string]string{"PORT": "8080"},
		BuildSource:   &BuildSource{RepoOwner: "acme", RepoName: "api", Dockerfile: "Dockerfile"},
		Managed:       true,
	}
}

// newBranchTestService wires a deploy.Service with a project store that
// accepts proj-1, for branch deploy rule tests.
func newBranchTestService() (*Service, *fakeStackRepo, *fakeRepo) {
	deploys := newFakeRepo()
	stacks := newFakeStackRepo()
	containers := newFakeContainerRepo()
	projects := newFakeProjects()
	projects.exists["proj-1"] = true
	projects.repos["proj-1"] = []string{"acme/api"}
	stacks.containers = containers
	s := NewService(deploys, stacks, containers, projects)
	s.now = func() time.Time { return time.Date(2026, 8, 27, 12, 0, 0, 0, time.UTC) }
	return s, stacks, deploys
}

func pushEvent(t *testing.T, p PushTrigger) eventbus.Event {
	t.Helper()
	b, err := json.Marshal(p)
	require.NoError(t, err)
	return eventbus.Event{Topic: "git.push", Payload: b}
}

func branchDeletedEvent(t *testing.T, p BranchDeletedTrigger) eventbus.Event {
	t.Helper()
	b, err := json.Marshal(p)
	require.NoError(t, err)
	return eventbus.Event{Topic: "git.branch_deleted", Payload: b}
}

func TestHandlePush_ExactRuleInPlace(t *testing.T) {
	s, stacks, deploys := newBranchTestService()
	base := validRunStack()
	base.BranchDeployRules = []BranchDeployRule{{Pattern: "main", DockerNetwork: "app-net"}}
	require.NoError(t, stacks.Create(context.Background(), &base))

	err := s.HandlePush(context.Background(), pushEvent(t, PushTrigger{Owner: "acme", Repo: "api", Branch: "main", SHA: "sha1"}))
	require.NoError(t, err)

	// No derived clone: the base stack itself is redeployed.
	svcs, err := stacks.ListByProject(context.Background(), "proj-1")
	require.NoError(t, err)
	assert.Len(t, svcs, 1)

	payload := deployRequestedPayload(t, deploys.of(TopicDeployRequested))
	assert.Equal(t, "api", payload.Service)
	assert.Equal(t, "sha1", payload.Ref)
	assert.Equal(t, "build", payload.Kind)
}

func TestHandlePush_WildcardRule_CreatesDerivedClone(t *testing.T) {
	s, stacks, deploys := newBranchTestService()
	base := validRunStack()
	base.BranchDeployRules = []BranchDeployRule{{Pattern: "feature/*", DockerNetwork: "app-net"}}
	require.NoError(t, stacks.Create(context.Background(), &base))

	err := s.HandlePush(context.Background(), pushEvent(t, PushTrigger{Owner: "acme", Repo: "api", Branch: "feature/discord-integration", SHA: "sha1"}))
	require.NoError(t, err)

	derived, err := stacks.GetBySlugAndMachine(context.Background(), "api-feature-discord-integration", base.Machine)
	require.NoError(t, err)
	assert.Equal(t, base.ID, derived.DerivedFrom)
	assert.Equal(t, "feature/discord-integration", derived.Branch)
	assert.Equal(t, base.Env, derived.Env)
	assert.Equal(t, "app-net", derived.DockerNetwork)

	payload := deployRequestedPayload(t, deploys.of(TopicDeployRequested))
	assert.Equal(t, "api-feature-discord-integration", payload.Service)
	assert.Equal(t, "sha1", payload.Ref)

	// The base stack list stays clean; the clone lists under it.
	top, err := s.ListStacks(context.Background(), "proj-1")
	require.NoError(t, err)
	assert.Len(t, top, 1)
	assert.Equal(t, "api", top[0].Name)

	branches, err := s.ListBranchDeployments(context.Background(), base.ID)
	require.NoError(t, err)
	require.Len(t, branches, 1)
	assert.Equal(t, derived.ID, branches[0].ID)
}

func TestHandlePush_RuleOverrides_ApplyToCloneOnly(t *testing.T) {
	ctx := t.Context()
	s, stacks, deploys := newBranchTestService()
	base := validRunStack()
	base.Env = map[string]string{"PORT": "8080", "DATABASE_URL": "postgres://prod"}
	base.BranchDeployRules = []BranchDeployRule{{Pattern: "feature/*", DockerNetwork: "qa-net", Overrides: map[string]string{"DATABASE_URL": "postgres://qa"}}}
	require.NoError(t, stacks.Create(ctx, &base))

	require.NoError(t, s.HandlePush(ctx, pushEvent(t, PushTrigger{Owner: "acme", Repo: "api", Branch: "feature/x", SHA: "sha1"})))

	derived, err := stacks.GetBySlugAndMachine(ctx, "api-feature-x", base.Machine)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"PORT": "8080", "DATABASE_URL": "postgres://qa"}, derived.Env)
	stored, err := stacks.GetByID(ctx, base.ID)
	require.NoError(t, err)
	assert.Equal(t, "postgres://prod", stored.Env["DATABASE_URL"], "the base keeps its own value")
	assert.Equal(t, map[string]string{"PORT": "", "DATABASE_URL": ""}, deployRequestedPayload(t, deploys.of(TopicDeployRequested)).Env,
		"the bus event carries override keys, never their values")

	stored.BranchDeployRules[0].Overrides = nil
	_, err = s.UpdateStack(ctx, *stored)
	require.NoError(t, err)
	require.NoError(t, s.HandlePush(ctx, pushEvent(t, PushTrigger{Owner: "acme", Repo: "api", Branch: "feature/x", SHA: "sha2"})))

	derived, err = stacks.GetBySlugAndMachine(ctx, "api-feature-x", base.Machine)
	require.NoError(t, err)
	assert.Equal(t, "postgres://prod", derived.Env["DATABASE_URL"], "removing the override restores the base value on the next deploy")
}

func TestHandlePush_WildcardRule_RepeatedPushUpdatesNotDuplicates(t *testing.T) {
	s, stacks, deploys := newBranchTestService()
	base := validRunStack()
	base.BranchDeployRules = []BranchDeployRule{{Pattern: "feature/*", DockerNetwork: "app-net"}}
	require.NoError(t, stacks.Create(context.Background(), &base))

	ev := pushEvent(t, PushTrigger{Owner: "acme", Repo: "api", Branch: "feature/x", SHA: "sha1"})
	require.NoError(t, s.HandlePush(context.Background(), ev))
	// The first deploy is still pending/running, so the second push
	// must not error — it collapses onto the in-flight deploy.
	err := s.HandlePush(context.Background(), pushEvent(t, PushTrigger{Owner: "acme", Repo: "api", Branch: "feature/x", SHA: "sha2"}))
	require.NoError(t, err)

	branches, err := s.ListBranchDeployments(context.Background(), base.ID)
	require.NoError(t, err)
	assert.Len(t, branches, 1, "a repeated push updates the existing clone, not a second one")
	_ = deploys
}

func TestHandlePush_NoMatchingRule_IsNoop(t *testing.T) {
	s, stacks, _ := newBranchTestService()
	base := validRunStack()
	base.BranchDeployRules = []BranchDeployRule{{Pattern: "main", DockerNetwork: "app-net"}}
	require.NoError(t, stacks.Create(context.Background(), &base))

	err := s.HandlePush(context.Background(), pushEvent(t, PushTrigger{Owner: "acme", Repo: "api", Branch: "chore/unrelated", SHA: "sha1"}))
	require.NoError(t, err)

	branches, err := s.ListBranchDeployments(context.Background(), base.ID)
	require.NoError(t, err)
	assert.Empty(t, branches)
}

func TestHandlePush_ImageOnlyStack_RedeploysLastHealthyImage(t *testing.T) {
	s, stacks, deploys := newBranchTestService()
	base := validRunStack()
	// A BuildSource with a repo pointer but no Dockerfile/compose path is
	// "image-only" (ticket 07 Answer): still watched by pushes for matching,
	// but nothing to build from.
	base.BuildSource.Dockerfile = ""
	base.BranchDeployRules = []BranchDeployRule{{Pattern: "main", DockerNetwork: "app-net"}}
	require.NoError(t, stacks.Create(context.Background(), &base))
	require.NoError(t, deploys.Create(context.Background(), &Deploy{
		ID: "d1", StackID: base.ID, Service: base.Name, Image: "ghcr.io/acme/api:v1", Status: StatusHealthy, CreatedAt: time.Now(),
	}))

	err := s.HandlePush(context.Background(), pushEvent(t, PushTrigger{Owner: "acme", Repo: "api", Branch: "main", SHA: "sha1"}))
	require.NoError(t, err)

	payload := deployRequestedPayload(t, deploys.of(TopicDeployRequested))
	assert.Equal(t, "ghcr.io/acme/api:v1", payload.Image)
	assert.Empty(t, payload.Ref)
}

// TestHandlePush_DuringADeploy_TheNewestCommitIsDeployedAfterIt: a push that came while the one before it was building used to be
// dropped, and the older commit ran until somebody pushed again.
func TestHandlePush_DuringADeploy_TheNewestCommitIsDeployedAfterIt(t *testing.T) {
	for _, end := range []Status{StatusHealthy, StatusFailed} {
		t.Run(string(end), func(t *testing.T) {
			s, stacks, deploys := newBranchTestService()
			base := validRunStack()
			base.BranchDeployRules = []BranchDeployRule{{Pattern: "main", DockerNetwork: "app-net"}}
			require.NoError(t, stacks.Create(t.Context(), &base))
			push := func(sha string) {
				require.NoError(t, s.HandlePush(t.Context(), pushEvent(t, PushTrigger{Owner: "acme", Repo: "api", Branch: "main", SHA: sha})))
			}
			finish := func(d *Deploy, status Status) {
				require.NoError(t, s.HandleStatusChanged(t.Context(), busEvent(t, "deploy.status_changed", DeployStatusChangedEvent{ID: d.ID, Status: string(status)})))
			}
			refs := func() (out []string, newest *Deploy) {
				all, err := deploys.ListByStackID(t.Context(), base.ID)
				require.NoError(t, err)
				for _, d := range all {
					out = append(out, d.Ref)
					if d.Status == StatusPending {
						newest = d
					}
				}
				return out, newest
			}

			push("sha1")
			push("sha2")
			push("sha3")
			push("sha1")
			got, first := refs()
			require.Equal(t, []string{"sha1"}, got, "one deploy of a stack at a time")

			finish(first, end)
			got, second := refs()
			require.ElementsMatch(t, []string{"sha1", "sha3"}, got, "the newest, and not one that was sent twice")

			finish(first, end)
			finish(second, StatusHealthy)
			got, _ = refs()
			assert.Len(t, got, 2, "nothing waits any more")
		})
	}
}

// TestHandlePush_AComposeStackThatNamesItsFileOnTheStack_Builds: a compose stack has no image to fall back on, so without a
// build its copy would get a hostname and never run.
func TestHandlePush_AComposeStackThatNamesItsFileOnTheStack_Builds(t *testing.T) {
	s, stacks, deploys := newBranchTestService()
	base := validRunStack()
	base.Strategy, base.DockerNetwork, base.ComposePath = StrategyCompose, "", "compose.yml"
	base.BuildSource.Dockerfile = ""
	base.BranchDeployRules = []BranchDeployRule{{Pattern: "feature/*", DockerNetwork: "app-net"}}
	require.NoError(t, stacks.Create(t.Context(), &base))

	require.NoError(t, s.HandlePush(t.Context(), pushEvent(t, PushTrigger{Owner: "acme", Repo: "api", Branch: "feature/x", SHA: "sha1"})))

	payload := deployRequestedPayload(t, deploys.of(TopicDeployRequested))
	assert.Equal(t, "sha1", payload.Ref)
	assert.Equal(t, "compose.yml", payload.ComposePath)
}

func TestHandlePush_HostnameTemplate_EnsuresExposure(t *testing.T) {
	s, stacks, _ := newBranchTestService()
	exposures := newFakeExposureManager()
	s.SetExposureManager(exposures)
	base := validRunStack()
	base.BranchDeployRules = []BranchDeployRule{{Pattern: "feature/*", DockerNetwork: "app-net", HostnameTemplate: "{branch}.example.com", Port: 8080}}
	require.NoError(t, stacks.Create(context.Background(), &base))

	require.NoError(t, s.HandlePush(context.Background(), pushEvent(t, PushTrigger{Owner: "acme", Repo: "api", Branch: "feature/x", SHA: "sha1"})))

	branch, err := stacks.GetBySlugAndMachine(context.Background(), "api-feature-x", base.Machine)
	require.NoError(t, err)
	got, ok := exposures.get(branch.ID)
	require.True(t, ok)
	assert.Equal(t, "x.example.com", got.Hostname)
	assert.Equal(t, 8080, got.Port)
	assert.Equal(t, "app-net", exposures.networks[branch.ID])
	assert.Equal(t, 1, exposures.ensureCalls)

	// A second push to the same branch is idempotent: same hostname/port,
	// no duplicate exposure call beyond the no-op check.
	require.NoError(t, s.HandlePush(context.Background(), pushEvent(t, PushTrigger{Owner: "acme", Repo: "api", Branch: "feature/x", SHA: "sha2"})))
	_, ok = exposures.get(branch.ID)
	require.True(t, ok)
}

// shopStack is a compose stack whose first deploy reported a web and an api service; only the hostnames say which port is whose.
func shopStack(t *testing.T, s *Service, stacks *fakeStackRepo, rule BranchDeployRule) (Stack, map[string]string) {
	t.Helper()
	base := validRunStack()
	base.Name, base.Slug, base.Strategy, base.DockerNetwork = "shop", "shop", StrategyCompose, ""
	base.BuildSource = &BuildSource{RepoOwner: "acme", RepoName: "api", ComposePath: "compose.yml"}
	base.BranchDeployRules = []BranchDeployRule{rule}
	require.NoError(t, stacks.Create(t.Context(), &base))
	ids := map[string]string{}
	for _, name := range []string{"api", "db", "web"} {
		ids[name] = "base-" + name
		require.NoError(t, s.services.Create(t.Context(), &Container{ID: ids[name], StackID: base.ID, Name: name, Status: ServiceStatusHealthy}))
	}
	return base, ids
}

func routesByService(t *testing.T, s *Service, exposures *fakeExposureManager, stack *Stack) map[string]string {
	t.Helper()
	services, err := s.services.ListByStack(t.Context(), stack.ID)
	require.NoError(t, err)
	names := map[string]string{}
	for _, c := range services {
		names[c.ID] = c.Name
	}
	got := map[string]string{}
	for _, r := range exposures.exposures[stack.ID] {
		got[r.Hostname] = names[r.ContainerID] + ":" + strconv.Itoa(r.Port)
	}
	return got
}

func TestHandlePush_ACopyOfSeveralServices_RoutesEachHostnameToItsOwnService(t *testing.T) {
	long := strings.Repeat("a", 70)
	for name, tt := range map[string]struct {
		rule   BranchDeployRule
		branch string
		want   map[string]string
	}{
		"the rule's own hostname alone": {
			rule:   BranchDeployRule{Pattern: "feature/*", DockerNetwork: "edge", HostnameTemplate: "{branch}.example.com", Port: 3000},
			branch: "feature/x", want: map[string]string{"x.example.com": "web:3000"},
		},
		"one for every exposed service": {
			rule:   BranchDeployRule{Pattern: "feature/*", DockerNetwork: "edge", HostnameTemplate: "{branch}.example.com", Port: 3000, ExposeAll: true},
			branch: "feature/x", want: map[string]string{"x.example.com": "web:3000", "x-api.example.com": "api:8080", "x-api-9090.example.com": "api:9090"},
		},
		"a hostname that names no branch": {
			rule:   BranchDeployRule{Pattern: "qa", NameSuffix: "qa", DockerNetwork: "edge", HostnameTemplate: "qa.example.com", Port: 8080, ExposeAll: true},
			branch: "qa", want: map[string]string{"qa.example.com": "api:8080", "qa-web.example.com": "web:3000", "qa-9090.example.com": "api:9090"},
		},
		"a branch as long as a label": {
			rule:   BranchDeployRule{Pattern: "feature/*", DockerNetwork: "edge", HostnameTemplate: "{branch}.example.com", Port: 3000, ExposeAll: true},
			branch: "feature/" + long, want: map[string]string{long[:63] + ".example.com": "web:3000", long[:59] + "-api.example.com": "api:8080", long[:54] + "-api-9090.example.com": "api:9090"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, stacks, _ := newBranchTestService()
			exposures := newFakeExposureManager()
			s.SetExposureManager(exposures)
			base, ids := shopStack(t, s, stacks, tt.rule)
			exposures.exposures[base.ID] = []HostnameRoute{
				{Hostname: "shop.example.com", ContainerID: ids["web"], Port: 3000},
				{Hostname: "api.example.com", ContainerID: ids["api"], Port: 8080},
				{Hostname: "www.example.com", ContainerID: ids["web"], Port: 3000},
				{Hostname: "metrics.example.com", ContainerID: ids["api"], Port: 9090},
				{Hostname: "gone.example.com", ContainerID: "a-container-that-is-gone", Port: 1},
			}

			for _, sha := range []string{"sha1", "sha2"} {
				require.NoError(t, s.HandlePush(t.Context(), pushEvent(t, PushTrigger{Owner: "acme", Repo: "api", Branch: tt.branch, SHA: sha})))
			}

			copies, err := s.ListBranchDeployments(t.Context(), base.ID)
			require.NoError(t, err)
			require.Len(t, copies, 1)
			assert.Equal(t, tt.want, routesByService(t, s, exposures, copies[0]))
		})
	}
}

// Without a hostname on the base to say whose port it is, a service that lists the port is it; when none or two do, the
// push says so once instead of guessing, and is not tried again, which would deploy again.
func TestHandlePush_APortNobodyClaims_IsRefusedOnce(t *testing.T) {
	rule := BranchDeployRule{Pattern: "feature/*", DockerNetwork: "edge", HostnameTemplate: "{branch}.example.com", Port: 3000}
	for name, tt := range map[string]struct {
		ports map[string][]string
		want  map[string]string
	}{
		"one lists it":   {ports: map[string][]string{"web": {"8080:3000"}, "api": {"3000:9000"}}, want: map[string]string{"x.example.com": "web:3000"}},
		"none lists it":  {},
		"two of them do": {ports: map[string][]string{"web": {"3000"}, "api": {"3000"}}},
	} {
		t.Run(name, func(t *testing.T) {
			s, stacks, _ := newBranchTestService()
			exposures := newFakeExposureManager()
			s.SetExposureManager(exposures)
			base, ids := shopStack(t, s, stacks, rule)
			for service, ports := range tt.ports {
				require.NoError(t, s.services.Upsert(t.Context(), &Container{ID: ids[service], StackID: base.ID, Name: service, Declared: Declared{Ports: ports}, Status: ServiceStatusHealthy}))
			}
			err := s.HandlePush(t.Context(), pushEvent(t, PushTrigger{Owner: "acme", Repo: "api", Branch: "feature/x", SHA: "sha1"}))
			if tt.want == nil {
				require.ErrorIs(t, err, apperrs.ErrFatal)
				assert.ErrorContains(t, err, "listens on port 3000")
				return
			}
			require.NoError(t, err)
			copies, err := s.ListBranchDeployments(t.Context(), base.ID)
			require.NoError(t, err)
			assert.Equal(t, tt.want, routesByService(t, s, exposures, copies[0]))
		})
	}
}

// A copy starts what the compose file has: a service someone stopped by hand on the base is still in it, one that a deploy
// reported gone is not.
func TestHandlePush_ACopyStartsAServiceStoppedByHand(t *testing.T) {
	s, stacks, _ := newBranchTestService()
	base, ids := shopStack(t, s, stacks, BranchDeployRule{Pattern: "feature/*", DockerNetwork: "edge"})
	require.NoError(t, s.services.Upsert(t.Context(), &Container{ID: ids["web"], StackID: base.ID, Name: "web", Status: ServiceStatusStopped, StoppedAt: time.Now()}))
	require.NoError(t, s.services.Upsert(t.Context(), &Container{ID: ids["db"], StackID: base.ID, Name: "db", Status: ServiceStatusStopped}))
	require.NoError(t, s.HandlePush(t.Context(), pushEvent(t, PushTrigger{Owner: "acme", Repo: "api", Branch: "feature/x", SHA: "sha1"})))

	copies, err := s.ListBranchDeployments(t.Context(), base.ID)
	require.NoError(t, err)
	services, err := s.services.ListByStack(t.Context(), copies[0].ID)
	require.NoError(t, err)
	var names []string
	for _, c := range services {
		names = append(names, c.Name)
	}
	assert.ElementsMatch(t, []string{"api", "web"}, names)
}

// A person who gave the copy its hostname by hand knew the service; the push leaves it and does not fail over the port.
func TestHandlePush_AHostnameTheCopyAlreadyHasAnswersForItsPort(t *testing.T) {
	s, stacks, _ := newBranchTestService()
	exposures := newFakeExposureManager()
	s.SetExposureManager(exposures)
	base, _ := shopStack(t, s, stacks, BranchDeployRule{Pattern: "feature/*", DockerNetwork: "edge", HostnameTemplate: "{branch}.example.com", Port: 3000})
	push := pushEvent(t, PushTrigger{Owner: "acme", Repo: "api", Branch: "feature/x", SHA: "sha1"})
	require.ErrorIs(t, s.HandlePush(t.Context(), push), apperrs.ErrFatal, "nobody can say whose port it is")
	copies, err := s.ListBranchDeployments(t.Context(), base.ID)
	require.NoError(t, err)
	services, err := s.services.ListByStack(t.Context(), copies[0].ID)
	require.NoError(t, err)
	for _, c := range services {
		if c.Name == "web" {
			exposures.exposures[copies[0].ID] = []HostnameRoute{{Hostname: "x.example.com", ContainerID: c.ID, Port: 8000}}
		}
	}

	require.NoError(t, s.HandlePush(t.Context(), push))
	assert.Equal(t, map[string]string{"x.example.com": "web:8000"}, routesByService(t, s, exposures, copies[0]))
}

// Two services can come down to one hostname; the first keeps it on every push, and the push names the clash once.
func TestHandlePush_TwoServicesThatComeDownToOneHostname_TheFirstKeepsIt(t *testing.T) {
	s, stacks, _ := newBranchTestService()
	exposures := newFakeExposureManager()
	s.SetExposureManager(exposures)
	base, ids := shopStack(t, s, stacks, BranchDeployRule{Pattern: "feature/*", DockerNetwork: "edge", HostnameTemplate: "{branch}.example.com", Port: 3000, ExposeAll: true})
	routes := []HostnameRoute{{Hostname: "shop.example.com", ContainerID: ids["web"], Port: 3000}}
	for i, name := range []string{"admin_ui", "admin-ui", "admin.ui"} {
		require.NoError(t, s.services.Create(t.Context(), &Container{ID: name, StackID: base.ID, Name: name, Status: ServiceStatusHealthy}))
		routes = append(routes, HostnameRoute{Hostname: name + ".example.com", ContainerID: name, Port: 9000 + i})
	}
	exposures.exposures[base.ID] = routes
	for _, sha := range []string{"sha1", "sha2"} {
		err := s.HandlePush(t.Context(), pushEvent(t, PushTrigger{Owner: "acme", Repo: "api", Branch: "feature/x", SHA: sha}))
		require.ErrorIs(t, err, apperrs.ErrFatal)
		assert.Equal(t, 1, strings.Count(err.Error(), "x-admin-ui.example.com"))
		copies, lerr := s.ListBranchDeployments(t.Context(), base.ID)
		require.NoError(t, lerr)
		assert.Equal(t, map[string]string{"x.example.com": "web:3000", "x-admin-ui.example.com": "admin_ui:9000"}, routesByService(t, s, exposures, copies[0]))
		assert.Len(t, exposures.exposures[copies[0].ID], 2)
	}
}

func TestHandleBranchDeleted_TearsDownDerivedClone(t *testing.T) {
	s, stacks, _ := newBranchTestService()
	exposures := newFakeExposureManager()
	s.SetExposureManager(exposures)
	base := validRunStack()
	base.BranchDeployRules = []BranchDeployRule{{Pattern: "feature/*", DockerNetwork: "app-net", HostnameTemplate: "{branch}.example.com", Port: 8080}}
	require.NoError(t, stacks.Create(context.Background(), &base))
	require.NoError(t, s.HandlePush(context.Background(), pushEvent(t, PushTrigger{Owner: "acme", Repo: "api", Branch: "feature/x", SHA: "sha1"})))
	branch, err := stacks.GetBySlugAndMachine(context.Background(), "api-feature-x", base.Machine)
	require.NoError(t, err)

	err = s.HandleBranchDeleted(context.Background(), branchDeletedEvent(t, BranchDeletedTrigger{Owner: "acme", Repo: "api", Branch: "feature/x"}))
	require.NoError(t, err)

	_, err = stacks.GetBySlugAndMachine(context.Background(), "api-feature-x", base.Machine)
	assert.ErrorIs(t, err, apperrs.ErrNotFound)
	_, ok := exposures.get(branch.ID)
	assert.False(t, ok, "teardown removes the exposure")
	assert.Equal(t, 1, exposures.removeCalls)
}

// A copy is listed and torn down only through its stack, so one that stayed would run on where nobody finds it.
func TestDeleteStack_TakesItsBranchCopiesAlong(t *testing.T) {
	t.Parallel()
	s, stacks, _ := newBranchTestService()
	exposures := newFakeExposureManager()
	s.SetExposureManager(exposures)
	base, other := validRunStack(), validRunStack()
	base.BranchDeployRules = []BranchDeployRule{{Pattern: "feature/*", DockerNetwork: "app-net", HostnameTemplate: "{branch}.example.com", Port: 8080}}
	other.ID, other.Name, other.Slug = "svc-other", "other", "other"
	require.NoError(t, stacks.Create(t.Context(), &base))
	require.NoError(t, stacks.Create(t.Context(), &other))
	push := pushEvent(t, PushTrigger{Owner: "acme", Repo: "api", Branch: "feature/x", SHA: "sha1"})
	require.NoError(t, s.HandlePush(t.Context(), push))
	branch, err := stacks.GetBySlugAndMachine(t.Context(), "api-feature-x", base.Machine)
	require.NoError(t, err)

	require.NoError(t, s.DeleteStack(t.Context(), base.ID))

	_, err = stacks.GetByID(t.Context(), branch.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	assert.Equal(t, []string{branch.ID, base.ID}, exposures.removes)
	_, err = stacks.GetByID(t.Context(), other.ID)
	require.NoError(t, err)
}

// removingExposures is a git host's push that arrives while the provider takes its time over the deleted stack's hostnames.
type removingExposures struct {
	*fakeExposureManager
	meanwhile func()
}

func (r removingExposures) RemoveExposures(ctx context.Context, stack *Stack, containers []*Container) error {
	r.meanwhile()
	return r.fakeExposureManager.RemoveExposures(ctx, stack, containers)
}

func TestDeleteStack_APushMeanwhile_LeavesNoCopy(t *testing.T) {
	t.Parallel()
	s, stacks, _ := newBranchTestService()
	base := validRunStack()
	base.BranchDeployRules = []BranchDeployRule{{Pattern: "feature/*", DockerNetwork: "app-net"}}
	require.NoError(t, stacks.Create(t.Context(), &base))
	event := pushEvent(t, PushTrigger{Owner: "acme", Repo: "api", Branch: "feature/x", SHA: "sha1"})
	pushed := make(chan error, 1)
	s.SetExposureManager(removingExposures{newFakeExposureManager(), func() {
		done := make(chan struct{})
		go func() { defer close(done); pushed <- s.HandlePush(t.Context(), event) }()
		select {
		case <-done:
		case <-time.After(200 * time.Millisecond):
		}
	}})

	require.NoError(t, s.DeleteStack(t.Context(), base.ID))
	require.NoError(t, <-pushed)

	copies, err := stacks.ListByDerivedFrom(t.Context(), base.ID)
	require.NoError(t, err)
	assert.Empty(t, copies)
}

func TestHandleBranchDeleted_ExactInPlaceRule_LeavesBaseStackAlone(t *testing.T) {
	s, stacks, _ := newBranchTestService()
	base := validRunStack()
	base.BranchDeployRules = []BranchDeployRule{{Pattern: "main", DockerNetwork: "app-net"}}
	require.NoError(t, stacks.Create(context.Background(), &base))

	err := s.HandleBranchDeleted(context.Background(), branchDeletedEvent(t, BranchDeletedTrigger{Owner: "acme", Repo: "api", Branch: "main"}))
	require.NoError(t, err)

	_, err = stacks.GetByID(context.Background(), base.ID)
	require.NoError(t, err, "an exact in-place rule's base stack is never torn down by a branch delete")
}

func TestHandleBranchDeleted_NothingToTearDown_IsNoop(t *testing.T) {
	s, stacks, _ := newBranchTestService()
	base := validRunStack()
	require.NoError(t, stacks.Create(context.Background(), &base))

	err := s.HandleBranchDeleted(context.Background(), branchDeletedEvent(t, BranchDeletedTrigger{Owner: "acme", Repo: "api", Branch: "feature/never-deployed"}))
	require.NoError(t, err)
}

// Two branches can come down to one slug, and a stack made by hand can have a copy's name; a deleted branch takes only the
// copy made for it, by that name or by the one it had before its base was renamed.
func TestHandleBranchDeleted_RemovesOnlyTheBranchsOwnCopy(t *testing.T) {
	for name, tt := range map[string]struct {
		change  func(base, copied *Stack)
		deleted string
		gone    bool
	}{
		"its own copy":                               {change: func(_, _ *Stack) {}, deleted: "feature/a.b", gone: true},
		"its own copy, its base renamed since":       {change: func(base, _ *Stack) { base.Name = "backend" }, deleted: "feature/a.b", gone: true},
		"the copy of a branch with the same slug":    {change: func(_, _ *Stack) {}, deleted: "feature/a-b"},
		"a stack made by hand under the copy's name": {change: func(_, c *Stack) { c.DerivedFrom, c.Branch = "", "" }, deleted: "feature/a.b"},
		"another stack's copy of the same branch":    {change: func(_, c *Stack) { c.DerivedFrom = "svc-other" }, deleted: "feature/a.b"},
	} {
		t.Run(name, func(t *testing.T) {
			s, stacks, _ := newBranchTestService()
			base := validRunStack()
			base.BranchDeployRules = []BranchDeployRule{{Pattern: "feature/*", DockerNetwork: "app-net"}}
			require.NoError(t, stacks.Create(t.Context(), &base))
			require.NoError(t, s.HandlePush(t.Context(), pushEvent(t, PushTrigger{Owner: "acme", Repo: "api", Branch: "feature/a.b", SHA: "sha1"})))
			copied, err := stacks.GetBySlugAndMachine(t.Context(), "api-feature-a-b", base.Machine)
			require.NoError(t, err)
			tt.change(&base, copied)
			require.NoError(t, stacks.Update(t.Context(), &base))
			require.NoError(t, stacks.Update(t.Context(), copied))

			require.NoError(t, s.HandleBranchDeleted(t.Context(), branchDeletedEvent(t, BranchDeletedTrigger{Owner: "acme", Repo: "api", Branch: tt.deleted})))

			_, err = stacks.GetByID(t.Context(), copied.ID)
			if tt.gone {
				require.ErrorIs(t, err, apperrs.ErrNotFound)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestCheckBranchDeployRules_HostnameTemplateRequiresGateway(t *testing.T) {
	s, _, _ := newBranchTestService()
	s.SetGatewayLookup(fakeGatewayLookup{networks: map[string]bool{"app-net": true}})

	stack := validRunStack()
	stack.ID = ""
	stack.BranchDeployRules = []BranchDeployRule{{Pattern: "feature/*", DockerNetwork: "no-gateway-net", HostnameTemplate: "{branch}.example.com", Port: 8080}}
	_, err := s.CreateStack(context.Background(), stack, nil)
	require.Error(t, err)
	assert.ErrorIs(t, err, apperrs.ErrInvalid)

	stack.BranchDeployRules[0].DockerNetwork = "app-net"
	_, err = s.CreateStack(context.Background(), stack, nil)
	require.NoError(t, err)
}

// TestUpdateStack_ALoginNeedsAGatewayThatCanAsk: a tunnel sends visitors straight to the container.
func TestUpdateStack_ALoginNeedsAGatewayThatCanAsk(t *testing.T) {
	for _, tunnels := range []bool{true, false} {
		s, stacks, _ := newBranchTestService()
		s.SetGatewayLookup(fakeGatewayLookup{networks: map[string]bool{"web": true}, tunnels: tunnels})
		s.SetPreviewLogin(nil, []byte("k"), nil)
		base := Stack{
			ID: "base", ProjectID: "proj-1", Name: "api", Slug: "api", Machine: "host1", Strategy: StrategyRun, DockerNetwork: "web", Managed: true,
			BuildSource: &BuildSource{RepoOwner: "acme", RepoName: "api"},
		}
		requireStack(t, stacks, base)
		base.BranchDeployRules = []BranchDeployRule{{Pattern: "feature/*", DockerNetwork: "web", HostnameTemplate: "{branch}.example.com", Port: 80, RequireLogin: true}}
		_, err := s.UpdateStack(t.Context(), base)
		if !tunnels {
			require.NoError(t, err)
			continue
		}
		require.ErrorIs(t, err, apperrs.ErrInvalid)
		assert.ErrorContains(t, err, "a tunnel sends visitors straight to the app")
	}
}

func TestUpdateStack_ALoginIsRefusedWhileATunnelServesACopy(t *testing.T) {
	s, stacks, _ := newBranchTestService()
	s.SetGatewayLookup(fakeGatewayLookup{networks: map[string]bool{"web": true}})
	s.SetPreviewLogin(nil, []byte("k"), nil)
	exposures := newFakeExposureManager()
	exposures.tunnels = map[string][]string{"copy": {"x.example.com", "y.example.com"}}
	s.SetExposureManager(exposures)
	base := Stack{
		ID: "base", ProjectID: "proj-1", Name: "api", Slug: "api", Machine: "host1", Strategy: StrategyRun, DockerNetwork: "web", Managed: true,
		BuildSource: &BuildSource{RepoOwner: "acme", RepoName: "api"},
	}
	requireStack(t, stacks, base)
	copied := base
	copied.ID, copied.Name, copied.Slug, copied.DerivedFrom, copied.Branch = "copy", "api-x", "api-x", "base", "feature/x"
	requireStack(t, stacks, copied)
	base.BranchDeployRules = []BranchDeployRule{{Pattern: "feature/*", DockerNetwork: "web", HostnameTemplate: "{branch}.example.com", Port: 80, RequireLogin: true}}
	_, err := s.UpdateStack(t.Context(), base)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.ErrorContains(t, err, "x.example.com, y.example.com")
	saved, err := stacks.GetByID(t.Context(), "base")
	require.NoError(t, err)
	assert.Empty(t, saved.BranchDeployRules, "a rule that would say closed is not saved")

	exposures.tunnels = nil
	_, err = s.UpdateStack(t.Context(), base)
	require.NoError(t, err)
}

// exposingMeanwhile has something happen while the provider is asked for a copy's hostname.
type exposingMeanwhile struct {
	*fakeExposureManager
	meanwhile func() error
}

func (e exposingMeanwhile) EnsureExposures(context.Context, *Stack, string, []HostnameRoute) error {
	return e.meanwhile()
}

// The bus hands an event over again after an error, and that push would make the copy a second time.
func TestHandlePush_ItsBranchDeletedMeanwhile_IsDone(t *testing.T) {
	t.Parallel()
	s, stacks, _ := newBranchTestService()
	base := validRunStack()
	base.BranchDeployRules = []BranchDeployRule{{Pattern: "feature/*", DockerNetwork: "app-net", HostnameTemplate: "{branch}.example.com", Port: 8080}}
	require.NoError(t, stacks.Create(t.Context(), &base))
	refused := errors.New("the provider did not answer")
	deleted := branchDeletedEvent(t, BranchDeletedTrigger{Owner: "acme", Repo: "api", Branch: "feature/x"})
	var deletes bool
	s.SetExposureManager(exposingMeanwhile{newFakeExposureManager(), func() error {
		if deletes {
			assert.NoError(t, s.HandleBranchDeleted(t.Context(), deleted))
		}
		return refused
	}})
	push := pushEvent(t, PushTrigger{Owner: "acme", Repo: "api", Branch: "feature/x", SHA: "sha1"})
	require.ErrorIs(t, s.HandlePush(t.Context(), push), refused, "tried again while the copy is there")

	deletes = true
	require.NoError(t, s.HandlePush(t.Context(), push))
	copies, err := stacks.ListByDerivedFrom(t.Context(), base.ID)
	require.NoError(t, err)
	assert.Empty(t, copies)
}
