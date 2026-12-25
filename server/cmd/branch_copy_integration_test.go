package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/dns"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/runner"
)

// A copy starts every service of the compose file, so its hostnames must reach the ones that run, stay put on the next
// push, survive one of them being taken, and go with the branch.
func TestBranchCopy_EveryExposedServiceIsReachedAndReleased(t *testing.T) {
	t.Parallel()
	f := twoStacksNamedAPI(t)
	ctx := t.Context()
	dnsSvc := dns.NewService(dns.Config{Repo: f.store.DNS, Provider: plainRecords{}, Containers: dnsContainerLookupAdapter{deploy: f.svc.deploySvc}})
	deploySvc := deploy.NewService(f.store.Deploys, f.store.Stacks, f.store.Services, nil)
	deploySvc.SetExposureManager(deployExposureAdapter{dns: dnsSvc})
	deploySvc.SetGatewayJoin(deployGatewayJoinAdapter{dns: dnsSvc})
	base, err := deploySvc.CreateStack(ctx, deploy.Stack{
		ProjectID: pGeneral, Name: "shop", Machine: "m1", Strategy: deploy.StrategyCompose, ComposePath: "compose.yml",
		BuildSource: &deploy.BuildSource{RepoOwner: "acme", RepoName: "shop", ComposePath: "compose.yml"},
		BranchDeployRules: []deploy.BranchDeployRule{{
			Pattern: "feature/*", DockerNetwork: "edge-m1", HostnameTemplate: "{branch}.example.com", Port: 3000, ExposeAll: true,
		}},
	}, map[string]deploy.Declared{"web": {}, "api": {}, "db": {}})
	require.NoError(t, err)
	expose := func(stackID, service, hostname string, port int) {
		services, err := deploySvc.ListServices(ctx, stackID)
		require.NoError(t, err)
		for _, c := range services {
			if c.Name != service {
				continue
			}
			_, err := dnsSvc.CreateExposure(ctx, dns.CreateExposureInput{GatewayID: "gw-m1", Hostname: hostname, ServiceID: c.ID, Port: port, ZoneID: "z1", Zone: "example.com"})
			require.NoError(t, err)
		}
	}
	expose(base.ID, "web", "shop.example.com", 3000)
	expose(base.ID, "api", "shop-api.example.com", 8080)
	push := func(branch, sha string) error {
		payload, err := json.Marshal(deploy.PushTrigger{Owner: "acme", Repo: "shop", Branch: branch, SHA: sha})
		require.NoError(t, err)
		return deploySvc.HandlePush(ctx, eventbus.Event{ID: "ev-" + sha, Payload: payload})
	}
	copyOf := func(branch string) *deploy.Stack {
		copies, err := deploySvc.ListBranchDeployments(ctx, base.ID)
		require.NoError(t, err)
		for _, c := range copies {
			if c.Branch == branch {
				return c
			}
		}
		return nil
	}
	routes := func(stack *deploy.Stack) map[string]string {
		exposures, err := dnsSvc.StackExposures(ctx, stack.ID)
		require.NoError(t, err)
		got := map[string]string{}
		for _, e := range exposures {
			got[e.Hostname] = e.Service
		}
		return got
	}

	require.NoError(t, push("feature/x", "sha1"))
	x := copyOf("feature/x")
	want := map[string]string{"x.example.com": "shop-feature-x-web-1", "x-api.example.com": "shop-feature-x-api-1"}
	assert.Equal(t, want, routes(x))

	deploys, err := f.store.Deploys.ListByStackID(ctx, x.ID)
	require.NoError(t, err)
	report := runner.DeployStatusChangedEvent{ID: deploys[0].ID, Status: runner.DeployStatusHealthy}
	for _, name := range []string{"web", "api", "db"} {
		report.Services = append(report.Services, runner.ObservedService{Name: name, ContainerName: "shop-feature-x-" + name + "-1", Status: "running"})
	}
	payload, err := json.Marshal(report)
	require.NoError(t, err)
	require.NoError(t, exposureReconcileHandler(deploySvc, dnsSvc)(ctx, eventbus.Event{ID: "ev-up", Payload: payload}))
	require.NoError(t, deploySvc.HandleStatusChanged(ctx, eventbus.Event{ID: "ev-up", Payload: payload}))
	require.NoError(t, push("feature/x", "sha2"))
	assert.Equal(t, want, routes(copyOf("feature/x")), "the next push changes no route")

	require.NoError(t, f.store.DNS.SaveExposure(ctx, dns.Exposure{ID: "exp-taken", GatewayID: "gw-m2", Hostname: "y.example.com", ServiceID: "ctr-stack-alice", Service: "api", Port: 80, CreatedAt: time.Now(), UpdatedAt: time.Now()}))
	require.ErrorContains(t, push("feature/y", "sha3"), "y.example.com already routes to")
	assert.Equal(t, map[string]string{"y-api.example.com": "shop-feature-y-api-1"}, routes(copyOf("feature/y")), "a refused hostname leaves the others")

	payload, err = json.Marshal(deploy.BranchDeletedTrigger{Owner: "acme", Repo: "shop", Branch: "feature/x"})
	require.NoError(t, err)
	require.NoError(t, deploySvc.HandleBranchDeleted(ctx, eventbus.Event{ID: "ev-gone", Payload: payload}))
	left, err := dnsSvc.ListExposures(ctx)
	require.NoError(t, err)
	for _, e := range left {
		assert.NotContains(t, want, e.Hostname)
	}
	assert.Len(t, routes(base), 2, "the stack keeps its own")
}

// A rule with no copy of its own puts its hostname on the stack itself, beside the ones people gave it: those are live sites.
func TestBranchRule_InPlaceItsHostnameTakesNobodyElses(t *testing.T) {
	t.Parallel()
	f := twoStacksNamedAPI(t)
	ctx := t.Context()
	dnsSvc := dns.NewService(dns.Config{Repo: f.store.DNS, Provider: plainRecords{}, Containers: dnsContainerLookupAdapter{deploy: f.svc.deploySvc}})
	deploySvc := deploy.NewService(f.store.Deploys, f.store.Stacks, f.store.Services, nil)
	deploySvc.SetExposureManager(deployExposureAdapter{dns: dnsSvc})
	stack, err := deploySvc.CreateStack(ctx, deploy.Stack{
		ProjectID: pGeneral, Name: "shop", Machine: "m1", Strategy: deploy.StrategyRun, DockerNetwork: "edge-m1",
		BuildSource:       &deploy.BuildSource{RepoOwner: "acme", RepoName: "shop"},
		BranchDeployRules: []deploy.BranchDeployRule{{Pattern: "main", DockerNetwork: "edge-m1", HostnameTemplate: "{branch}.example.com", Port: 3000}},
	}, nil)
	require.NoError(t, err)
	services, err := deploySvc.ListServices(ctx, stack.ID)
	require.NoError(t, err)
	_, err = dnsSvc.CreateExposure(ctx, dns.CreateExposureInput{GatewayID: "gw-m1", Hostname: "shop.example.com", ServiceID: services[0].ID, Port: 3000, ZoneID: "z1", Zone: "example.com"})
	require.NoError(t, err)

	payload, err := json.Marshal(deploy.PushTrigger{Owner: "acme", Repo: "shop", Branch: "main", SHA: "sha1"})
	require.NoError(t, err)
	require.NoError(t, deploySvc.HandlePush(ctx, eventbus.Event{ID: "ev-1", Payload: payload}))

	exposures, err := dnsSvc.StackExposures(ctx, stack.ID)
	require.NoError(t, err)
	var got []string
	for _, e := range exposures {
		got = append(got, e.Hostname)
	}
	assert.ElementsMatch(t, []string{"shop.example.com", "main.example.com"}, got)
}

// A copy made before a copy knew its services has its hostname on a container that never ran; the next push mends it.
func TestBranchCopy_AnOlderCopysDeadHostnameIsMendedByTheNextPush(t *testing.T) {
	t.Parallel()
	f := twoStacksNamedAPI(t)
	ctx := t.Context()
	dnsSvc := dns.NewService(dns.Config{Repo: f.store.DNS, Provider: plainRecords{}, Containers: dnsContainerLookupAdapter{deploy: f.svc.deploySvc}})
	now := time.Now().UTC()
	stack := &deploy.Stack{ID: "stack-copy", Name: "shop-feature-x", Slug: "shop-feature-x", Machine: "m1", Strategy: deploy.StrategyCompose, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, f.store.Stacks.Create(ctx, stack))
	for id, name := range map[string]string{"c-guess": "shop-feature-x", "c-web": "web", "c-api": "api"} {
		require.NoError(t, f.store.Services.Create(ctx, &deploy.Container{ID: id, StackID: stack.ID, Name: name, Status: deploy.ServiceStatusRunning}))
	}
	require.NoError(t, f.store.DNS.SaveExposure(ctx, dns.Exposure{ID: "exp-x", GatewayID: "gw-m1", Hostname: "x.example.com", ServiceID: "c-guess", Service: "shop-feature-x-shop-feature-x-1", Port: 3000, CreatedAt: now, UpdatedAt: now}))

	require.NoError(t, deployExposureAdapter{dns: dnsSvc}.EnsureExposures(ctx, stack, "edge-m1", []deploy.HostnameRoute{{Hostname: "x.example.com", ContainerID: "c-web", Port: 3000}}))

	e, err := f.store.DNS.GetExposure(ctx, "exp-x")
	require.NoError(t, err)
	assert.Equal(t, []string{"c-web", "shop-feature-x-web-1"}, []string{e.ServiceID, e.Service})
}
