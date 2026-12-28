package dns

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// newExposureFixture wires a gateway service plus a tunnel gateway on host1/net1 and a container lookup with
// "app"/"api" (host1, net1) and "other" (host2, net2), mirroring what a create-exposure caller needs already
// set up.
func newExposureFixture(t *testing.T) (*Service, *fakeRepo, *fakeTunnelProvider, *fakeContainerLookup, *Gateway) {
	t.Helper()
	repo := newFakeRepo()
	enc, err := encryptTunnelTokenForTest([]byte("0123456789abcdef0123456789abcdef"), "the-tunnel-secret")
	require.NoError(t, err)
	require.NoError(t, repo.SaveTunnel(context.Background(), Tunnel{ID: "t1", Name: "prod", Token: enc}))
	tunnel := newFakeTunnelProvider()
	containers := newFakeContainerLookup()
	containers.add("app", ExposureTarget{ContainerID: "c-app", Name: "app", StackID: "s-app", Machine: "host1", Networks: []string{"net1"}, Running: true})
	containers.add("api", ExposureTarget{ContainerID: "c-api", Name: "api", StackID: "s-api", Machine: "host1", Networks: []string{"net1"}, Running: true})
	containers.add("other", ExposureTarget{ContainerID: "c-other", Name: "other", StackID: "s-other", Machine: "host2", Networks: []string{"net2"}, Running: true})
	s := newGatewayService(repo, tunnel, &fakeProvisioner{}, containers)
	g, err := s.CreateGateway(context.Background(), CreateGatewayInput{
		Kind: GatewayTunnel, DockerNetwork: "net1", ZoneID: "z1", Zone: "example.com",
		TunnelID: "t1", Target: "host1",
	})
	require.NoError(t, err)
	return s, repo, tunnel, containers, g
}

func TestService_CreateExposure_Tunnel(t *testing.T) {
	s, repo, tunnel, _, g := newExposureFixture(t)

	e, err := s.CreateExposure(context.Background(), CreateExposureInput{
		GatewayID: g.ID, Hostname: "app.example.com", ServiceID: "c-app", Port: 8080, ZoneID: "z1", Zone: "example.com",
	})
	require.NoError(t, err)
	assert.Equal(t, "app.example.com", e.Hostname)
	assert.Equal(t, "c-app", e.ServiceID)
	assert.Equal(t, "app", e.Service, "the legacy name column carries the resolved container name")
	assert.NotEmpty(t, e.RecordID)

	require.Len(t, tunnel.routeCalls, 1)
	assert.Equal(t, "t1", tunnel.routeCalls[0].TunnelID)
	assert.Equal(t, "app.example.com", tunnel.routeCalls[0].Hostname)
	assert.Equal(t, "http://app:8080", tunnel.routeCalls[0].Service, "origin helper builds http://<container-name>:<port>")
	assert.Contains(t, repo.topics(), TopicExposureChanged)
}

func TestService_CreateExposure_LegacyServiceNameFallback(t *testing.T) {
	s, _, tunnel, _, g := newExposureFixture(t)

	e, err := s.CreateExposure(context.Background(), CreateExposureInput{
		GatewayID: g.ID, Hostname: "app.example.com", Service: "app", Port: 8080, ZoneID: "z1", Zone: "example.com",
	})
	require.NoError(t, err)
	assert.Equal(t, "c-app", e.ServiceID, "the deprecated name resolves through the stack to its single container")
	require.Len(t, tunnel.routeCalls, 1)
}

// TestService_CreateExposure_TwoHostnamesOnOneTunnelSurvive is the
// gateway-level regression for the read-modify-write fix: two exposures on
// the same tunnel gateway must both route distinct hostnames, not clobber
// each other's local records or the tunnel's ingress rule.
func TestService_CreateExposure_TwoHostnamesOnOneTunnelSurvive(t *testing.T) {
	s, _, tunnel, _, g := newExposureFixture(t)

	_, err := s.CreateExposure(context.Background(), CreateExposureInput{GatewayID: g.ID, Hostname: "app.example.com", ServiceID: "c-app", Port: 8080, ZoneID: "z1", Zone: "example.com"})
	require.NoError(t, err)
	_, err = s.CreateExposure(context.Background(), CreateExposureInput{GatewayID: g.ID, Hostname: "api.example.com", ServiceID: "c-api", Port: 9090, ZoneID: "z1", Zone: "example.com"})
	require.NoError(t, err)

	exps, err := s.ListExposures(context.Background())
	require.NoError(t, err)
	require.Len(t, exps, 2, "both exposures persist locally")

	require.Len(t, tunnel.routeCalls, 2)
	assert.Equal(t, "app.example.com", tunnel.routeCalls[0].Hostname)
	assert.Equal(t, "api.example.com", tunnel.routeCalls[1].Hostname)
}

func TestService_CreateExposure_MachineMismatchIsInvalid(t *testing.T) {
	s, _, _, _, g := newExposureFixture(t)

	_, err := s.CreateExposure(context.Background(), CreateExposureInput{
		GatewayID: g.ID, Hostname: "other.example.com", ServiceID: "c-other", Port: 8080, ZoneID: "z1", Zone: "example.com",
	})
	require.Error(t, err)
	assert.True(t, errors.Is(err, apperrs.ErrInvalid))
}

func TestService_CreateExposure_Proxy(t *testing.T) {
	repo := newFakeRepo()
	containers := newFakeContainerLookup()
	containers.add("web", ExposureTarget{ContainerID: "c-web", Name: "web", StackID: "s-web", Machine: "host1", Networks: []string{"net1"}, Running: true})
	s := newGatewayService(repo, newFakeTunnelProvider(), &fakeProvisioner{}, containers)
	g, err := s.CreateGateway(context.Background(), CreateGatewayInput{
		Kind: GatewayProxy, DockerNetwork: "net1", ZoneID: "z1", Zone: "example.com",
		ServerAddress: "203.0.113.10", Target: "host1",
	})
	require.NoError(t, err)

	e, err := s.CreateExposure(context.Background(), CreateExposureInput{
		GatewayID: g.ID, Hostname: "web.example.com", ServiceID: "c-web", Port: 3000, ZoneID: "z1", Zone: "example.com",
	})
	require.NoError(t, err)
	assert.NotEmpty(t, e.RecordID)
}

// TestService_CreateExposure_ReusesGatewayOnMachine covers the wizard's reach-step default: no gateway_id
// reuses the machine's existing gateway, preferring one already on the target's network.
func TestService_CreateExposure_ReusesGatewayOnMachine(t *testing.T) {
	s, _, tunnel, _, g := newExposureFixture(t)

	e, err := s.CreateExposure(context.Background(), CreateExposureInput{
		Hostname: "app.example.com", ServiceID: "c-app", Port: 8080, ZoneID: "z1", Zone: "example.com",
	})
	require.NoError(t, err)
	assert.Equal(t, g.ID, e.GatewayID, "the only gateway on host1 already sits on net1")
	require.Len(t, tunnel.routeCalls, 1)
}

// TestService_CreateExposure_ProvisionsGatewayWhenNoneExists covers the wizard's other branch: no gateway on
// the target's machine at all, so one is provisioned — proxy, since no Cloudflare token is configured.
func TestService_CreateExposure_ProvisionsGatewayWhenNoneExists(t *testing.T) {
	repo := newFakeRepo()
	containers := newFakeContainerLookup()
	containers.add("web", ExposureTarget{ContainerID: "c-web", Name: "web", StackID: "s-web", Machine: "host9", Networks: []string{"net9"}, Running: false})
	prov, provider := &fakeProvisioner{}, newFakeProvider()
	cfg := Config{
		Repo: repo, Provider: provider, TunnelProvider: newFakeTunnelProvider(), Provisioner: prov,
		Containers: containers, EncryptionKey: []byte("0123456789abcdef0123456789abcdef"),
		Settings: &fakeSettings{instanceURL: "https://deploy.example.com"},
		// No Cloudflare token configured: a proxy gateway is auto-provisioned, not a tunnel.
		Tokens: &fakeTokenProvider{err: apperrs.ErrNotFound},
		Now:    func() time.Time { return time.Date(2026, 8, 12, 12, 0, 0, 0, time.UTC) },
	}
	s := NewService(cfg)

	e, err := s.CreateExposure(context.Background(), CreateExposureInput{
		Hostname: "web.example.com", ServiceID: "c-web", Port: 3000, ZoneID: "z1", Zone: "example.com",
	})
	require.NoError(t, err)
	require.NotEmpty(t, e.GatewayID)

	g, err := s.GetGateway(context.Background(), e.GatewayID)
	require.NoError(t, err)
	assert.Equal(t, GatewayProxy, g.Kind, "no tunnel is configured, so the default falls back to proxy")
	assert.Equal(t, "net9", g.DockerNetwork, "provisioned on the target's own network")
	assert.Equal(t, "host9", g.Machine)
	assert.Equal(t, "deploy.example.com", g.ServerAddress, "defaults to the instance's own host")
	assert.Equal(t, RecordCNAME, provider.records["z1"][0].Type, "Cloudflare refuses a hostname in an A record")
}

// TestCreateExposure_OnAProxySetUpBeforeItsDomainResolves: the DNS page sets the proxy up first and makes the domain's
// record after, and the gateway kept no address, so every hostname exposed on that machine failed.
func TestCreateExposure_OnAProxySetUpBeforeItsDomainResolves(t *testing.T) {
	containers, provider := newFakeContainerLookup(), newFakeProvider()
	containers.add("web", ExposureTarget{ContainerID: "c-web", Name: "web", StackID: "s-web", Machine: "host1", Networks: []string{"net1"}, Running: true})
	s := NewService(Config{
		Repo: newFakeRepo(), Provider: provider, Provisioner: &fakeProvisioner{}, Containers: containers, EncryptionKey: testKey(),
		Settings: &fakeSettings{instanceURL: "https://deploy.example.com"}, Tokens: &fakeTokenProvider{token: "at"},
		InstanceOrigin: testOrigin, Resolver: fakeResolver{},
	})
	_, err := s.ProvisionReverseProxy(t.Context(), AgentSpec{Target: "host1", DockerNetwork: "net1"})
	require.NoError(t, err)

	_, err = s.CreateExposure(t.Context(), CreateExposureInput{Hostname: "web.example.com", ServiceID: "c-web", Port: 3000, ZoneID: "z1", Zone: "example.com"})

	require.NoError(t, err)
	require.Len(t, provider.records["z1"], 1)
	assert.Equal(t, "deploy.example.com", provider.records["z1"][0].Content)
}

// A proxy gateway publishes the machine's own address, so it is never the answer to "is Cloudflare connected?" failing.
func TestCreateExposure_WhenTheCloudflareTokenCannotBeRead_SetsUpNoProxy(t *testing.T) {
	containers, prov := newFakeContainerLookup(), &fakeProvisioner{}
	containers.add("web", ExposureTarget{ContainerID: "c-web", Name: "web", StackID: "s-web", Machine: "host9", Networks: []string{"net9"}})
	s := NewService(Config{
		Repo: newFakeRepo(), Provider: newFakeProvider(), TunnelProvider: newFakeTunnelProvider(), Provisioner: prov, Containers: containers,
		EncryptionKey: testKey(), Settings: &fakeSettings{instanceURL: "https://deploy.example.com"}, Tokens: &fakeTokenProvider{err: errBoom},
	})
	_, err := s.CreateExposure(t.Context(), CreateExposureInput{Hostname: "web.example.com", ServiceID: "c-web", Port: 3000, ZoneID: "z1", Zone: "example.com"})
	require.ErrorContains(t, err, errBoom.Error())
	assert.Empty(t, prov.calls)
}

// TestService_CreateExposure_JoinsGatewayNetworks covers the network-union + immediate-runner-join step: a
// target on a network the gateway hasn't joined yet gets unioned in, and — since it's running — the runner
// seam is asked to join it right away.
func TestService_CreateExposure_JoinsGatewayNetworks(t *testing.T) {
	repo := newFakeRepo()
	containers := newFakeContainerLookup()
	containers.add("app", ExposureTarget{ContainerID: "c-app", Name: "app", StackID: "s-app", Machine: "host1", Networks: []string{"net1", "net2"}, Running: true})
	joiner := &fakeRunnerJoiner{}
	s := newGatewayServiceWithJoiner(repo, newFakeTunnelProvider(), &fakeProvisioner{}, containers, joiner)
	g, err := s.CreateGateway(context.Background(), CreateGatewayInput{
		Kind: GatewayProxy, DockerNetwork: "net1", ZoneID: "z1", Zone: "example.com",
		ServerAddress: "1.2.3.4", Target: "host1",
	})
	require.NoError(t, err)
	// The fixture's container lookup keys the gateway's own backing container by its stack id.
	containers.byStackID[g.ServiceID] = &ExposureTarget{ContainerID: "gwc1", Name: "gateway-container", StackID: g.ServiceID, Machine: "host1"}

	_, err = s.CreateExposure(context.Background(), CreateExposureInput{
		GatewayID: g.ID, Hostname: "app.example.com", ServiceID: "c-app", Port: 8080, ZoneID: "z1", Zone: "example.com",
	})
	require.NoError(t, err)

	updated, err := s.GetGateway(context.Background(), g.ID)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"net1", "net2"}, updated.Networks, "net2 is unioned in alongside the home network")

	require.Len(t, joiner.calls, 1)
	assert.Equal(t, "host1", joiner.calls[0].Machine)
	assert.Equal(t, "gateway-container", joiner.calls[0].GatewayContainer)
	assert.Equal(t, []string{"net1", "net2"}, joiner.calls[0].Networks, "every target network is sent; a repeat join is a no-op on the runner")
}

// newAgentOnlyFixture is a fresh instance as first-run setup leaves it: tunnel t1 whose cloudflared agent
// (stack s-cfd) already runs on host1's nexul_default, no gateway rows, and a compose container "whoami" on
// host1 that has not been observed yet, so its name is still the stack slug.
func newAgentOnlyFixture(t *testing.T) (*Service, *fakeRepo, *fakeTunnelProvider, *fakeProvisioner, *fakeRunnerJoiner) {
	t.Helper()
	repo := newFakeRepo()
	enc, err := encryptTunnelTokenForTest(testKey(), "the-tunnel-secret")
	require.NoError(t, err)
	require.NoError(t, repo.SaveTunnel(t.Context(), Tunnel{ID: "t1", Name: "prod", Token: enc, AgentServiceID: "s-cfd"}))
	containers := newFakeContainerLookup()
	containers.add("cloudflared-prod", ExposureTarget{ContainerID: "c-cfd", Name: "cloudflared-prod", StackID: "s-cfd", Machine: "host1", Networks: []string{"nexul_default"}, Running: true})
	containers.add("whoami-app", ExposureTarget{ContainerID: "c-whoami", Name: "whoami-app", StackID: "s-whoami", Machine: "host1", Networks: []string{"whoami-app_default"}})
	tunnel, prov, joiner := newFakeTunnelProvider(), &fakeProvisioner{}, &fakeRunnerJoiner{}
	return newGatewayServiceWithJoiner(repo, tunnel, prov, containers, joiner), repo, tunnel, prov, joiner
}

var whoamiExposure = CreateExposureInput{Hostname: "whoami.example.com", ServiceID: "c-whoami", Port: 80, ZoneID: "z1", Zone: "example.com"}

// TestService_CreateExposure_UsesTheTunnelsRunningAgent is the regression for the first-click 502: with no
// gateway row, exposing a service provisioned "cloudflared-<tunnel>" again, which redeployed the instance's
// own tunnel agent onto the target's network and dropped the request riding through it.
func TestService_CreateExposure_UsesTheTunnelsRunningAgent(t *testing.T) {
	s, _, tunnel, prov, _ := newAgentOnlyFixture(t)

	e, err := s.CreateExposure(t.Context(), whoamiExposure)
	require.NoError(t, err)

	assert.Empty(t, prov.calls, "the running agent is never redeployed")
	g, err := s.GetGateway(t.Context(), e.GatewayID)
	require.NoError(t, err)
	assert.Equal(t, "s-cfd", g.ServiceID, "the gateway is the agent the tunnel already runs")
	assert.Equal(t, "nexul_default", g.DockerNetwork, "it stays homed where it runs")
	assert.ElementsMatch(t, []string{"nexul_default", "whoami-app_default"}, g.Networks)
	require.Len(t, tunnel.routeCalls, 1)
}

// It used to take the tunnel's route to Nexul over, which cut everybody off, whoever could have put it back included.
func TestService_CreateExposure_TheInstancesOwnAddress_IsRefused(t *testing.T) {
	t.Parallel()
	s, repo, tunnel, _, _ := newAgentOnlyFixture(t)
	in := whoamiExposure
	in.Hostname = "Deploy.example.com."
	_, err := s.CreateExposure(t.Context(), in)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Empty(t, tunnel.routeCalls)
	assert.Empty(t, repo.gateways)
}

// TestService_CreateExposure_RetryConverges covers a retry after an attempt died between the DNS record and
// the saved row: the leftover record is reused, a repeat returns the saved exposure, and the hostname stays
// one row pointing at one record.
func TestService_CreateExposure_RetryConverges(t *testing.T) {
	s, _, _, _, _ := newAgentOnlyFixture(t)
	dnsp := s.provider.(*fakeProvider)
	dnsp.records["z1"] = []Record{{ID: "left-over", ZoneID: "z1", Type: RecordCNAME, Name: "whoami.example.com", Content: "t1.cfargotunnel.com", TTL: 1, Proxied: true}}

	first, err := s.CreateExposure(t.Context(), whoamiExposure)
	require.NoError(t, err)
	again, err := s.CreateExposure(t.Context(), whoamiExposure)
	require.NoError(t, err)

	assert.Equal(t, "left-over", first.RecordID, "the record the interrupted attempt created is reused")
	assert.Equal(t, first.ID, again.ID, "a repeat returns the saved exposure")
	exps, err := s.ListExposures(t.Context())
	require.NoError(t, err)
	assert.Len(t, exps, 1)
	assert.Len(t, dnsp.records["z1"], 1)

	other := whoamiExposure
	other.Port = 8080
	_, err = s.CreateExposure(t.Context(), other)
	require.ErrorIs(t, err, apperrs.ErrConflict, "a hostname already routed elsewhere is refused, not duplicated")
}

// TestService_ReconcileExposures_ReroutesToTheRunningContainer is the regression for the origin 502: an
// exposure made before the compose container ran routed to the stack slug, which no container answers to;
// once the deploy reports it running, the route moves to its real name and the gateway joins its network.
func TestService_ReconcileExposures_ReroutesToTheRunningContainer(t *testing.T) {
	s, repo, tunnel, _, joiner := newAgentOnlyFixture(t)
	e, err := s.CreateExposure(t.Context(), whoamiExposure)
	require.NoError(t, err)
	require.Equal(t, "http://whoami-app:80", tunnel.routeCalls[0].Service)
	require.Empty(t, joiner.calls, "nothing to join while the container is not running")

	running := ExposureTarget{ContainerID: "c-whoami", Name: "whoami-app-whoami-1", StackID: "s-whoami", Machine: "host1", Networks: []string{"whoami-app_default"}, Running: true}
	require.NoError(t, errOf(s.ReconcileExposures(t.Context(), []ExposureTarget{running})))

	require.Len(t, tunnel.routeCalls, 2)
	assert.Equal(t, "http://whoami-app-whoami-1:80", tunnel.routeCalls[1].Service)
	saved, err := repo.GetExposure(t.Context(), e.ID)
	require.NoError(t, err)
	assert.Equal(t, "whoami-app-whoami-1", saved.Service)
	require.Len(t, joiner.calls, 1)
	assert.Equal(t, joinCall{Machine: "host1", GatewayContainer: "cloudflared-prod", Networks: []string{"whoami-app_default"}}, joiner.calls[0])

	require.NoError(t, errOf(s.ReconcileExposures(t.Context(), []ExposureTarget{running})))
	assert.Len(t, tunnel.routeCalls, 2, "a route already on the running name is left alone")
}

func TestService_ReconcileExposures_LeavesARouteSomebodyLedElsewhereAndSaysWhere(t *testing.T) {
	s, repo, tunnel, _, _ := newAgentOnlyFixture(t)
	e, err := s.CreateExposure(t.Context(), whoamiExposure)
	require.NoError(t, err)
	tunnel.routeCalls[0].Service = "http://theirs:3000"

	running := ExposureTarget{ContainerID: "c-whoami", Name: "whoami-app-whoami-1", StackID: "s-whoami", Machine: "host1", Running: true}
	left, err := s.ReconcileExposures(t.Context(), []ExposureTarget{running})
	require.NoError(t, err)
	require.Len(t, left, 1)
	assert.Contains(t, left[0], "whoami.example.com still goes to http://theirs:3000")
	assert.Len(t, tunnel.routeCalls, 1)
	saved, err := repo.GetExposure(t.Context(), e.ID)
	require.NoError(t, err)
	assert.Equal(t, "whoami-app-whoami-1", saved.Service, "the row still follows its own container")
}

func TestService_ExposuresForService(t *testing.T) {
	s, _, _, _, g := newExposureFixture(t)
	_, err := s.CreateExposure(context.Background(), CreateExposureInput{GatewayID: g.ID, Hostname: "app.example.com", ServiceID: "c-app", Port: 8080, ZoneID: "z1", Zone: "example.com"})
	require.NoError(t, err)

	summaries, err := s.ExposuresForService(context.Background(), "app")
	require.NoError(t, err)
	require.Len(t, summaries, 1)
	assert.Equal(t, "app.example.com", summaries[0].Hostname)
	assert.Equal(t, 8080, summaries[0].Port)

	none, err := s.ExposuresForService(context.Background(), "unrelated")
	require.NoError(t, err)
	assert.Empty(t, none)
}

func TestService_DeleteExposure_Tunnel(t *testing.T) {
	s, repo, tunnel, _, g := newExposureFixture(t)
	e, err := s.CreateExposure(context.Background(), CreateExposureInput{GatewayID: g.ID, Hostname: "app.example.com", ServiceID: "c-app", Port: 8080, ZoneID: "z1", Zone: "example.com"})
	require.NoError(t, err)

	require.NoError(t, errOf(s.DeleteExposure(context.Background(), e.ID)))
	require.Len(t, tunnel.removeCalls, 1)
	assert.Equal(t, "app.example.com", tunnel.removeCalls[0].Hostname)
	_, err = repo.GetExposure(context.Background(), e.ID)
	assert.True(t, errors.Is(err, apperrs.ErrNotFound))
}

// TestService_DeleteExposure_OneOfTwoKeepsTheOther is the delete-side
// regression: removing one exposure's ingress rule must not disturb a
// sibling exposure routed on the same tunnel.
func TestService_DeleteExposure_OneOfTwoKeepsTheOther(t *testing.T) {
	s, repo, tunnel, _, g := newExposureFixture(t)
	e1, err := s.CreateExposure(context.Background(), CreateExposureInput{GatewayID: g.ID, Hostname: "app.example.com", ServiceID: "c-app", Port: 8080, ZoneID: "z1", Zone: "example.com"})
	require.NoError(t, err)
	_, err = s.CreateExposure(context.Background(), CreateExposureInput{GatewayID: g.ID, Hostname: "api.example.com", ServiceID: "c-api", Port: 9090, ZoneID: "z1", Zone: "example.com"})
	require.NoError(t, err)

	require.NoError(t, errOf(s.DeleteExposure(context.Background(), e1.ID)))
	require.Len(t, tunnel.removeCalls, 1)
	assert.Equal(t, "app.example.com", tunnel.removeCalls[0].Hostname)

	exps, err := s.ListExposures(context.Background())
	require.NoError(t, err)
	require.Len(t, exps, 1)
	assert.Equal(t, "api.example.com", exps[0].Hostname, "the sibling exposure survives")
	_ = repo
}

// Deleting a stack releases each of its hostnames once, tunnel route and DNS record both, and no other stack's.
func TestService_DeleteExposuresForStack(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	provider := newFakeProvider()
	tunnel := newFakeTunnelProvider()
	enc, err := encryptTunnelTokenForTest([]byte("0123456789abcdef0123456789abcdef"), "the-tunnel-secret")
	require.NoError(t, err)
	require.NoError(t, repo.SaveTunnel(ctx, Tunnel{ID: "t1", Name: "prod", Token: enc}))
	require.NoError(t, repo.SaveGateway(ctx, Gateway{ID: "gw1", Kind: GatewayTunnel, TunnelID: "t1", ZoneID: "z1", Zone: "example.com", Machine: "host1"}))
	require.NoError(t, repo.SaveGateway(ctx, Gateway{ID: "gw2", Kind: GatewayTunnel, TunnelID: "t1", ZoneID: "z1", Zone: "example.com", Machine: "host2"}))
	s := NewService(Config{
		Repo: repo, Provider: provider, TunnelProvider: tunnel,
		EncryptionKey: []byte("0123456789abcdef0123456789abcdef"),
		Settings:      &fakeSettings{instanceURL: "https://deploy.example.com"},
		Tokens:        &fakeTokenProvider{token: "at"},
		Now:           func() time.Time { return time.Date(2026, 8, 12, 12, 0, 0, 0, time.UTC) },
	})

	seed := func(id, gatewayID, hostname, serviceID, service string, port int) *Exposure {
		rec, err := provider.CreateRecord(ctx, "z1", RecordInput{Type: RecordCNAME, Name: hostname, Content: "t1.cfargotunnel.com", TTL: 1, Proxied: true})
		require.NoError(t, err)
		e := Exposure{ID: id, GatewayID: gatewayID, Hostname: hostname, ServiceID: serviceID, Service: service, Port: port, ZoneID: "z1", Zone: "example.com", RecordID: rec.ID}
		require.NoError(t, repo.SaveExposure(ctx, e))
		return &e
	}

	seed("exp-1", "gw1", "stack.example.com", "", "stack", 8080)
	seed("exp-2", "gw1", "worker.example.com", "c1", "worker", 9090)
	unrelated := seed("exp-unrelated", "gw2", "sidecar.example.com", "c-other", "sidecar", 1234)
	repo.stackExposures = map[string][]string{"stack-1": {"exp-1", "exp-2"}}

	require.NoError(t, s.DeleteExposuresForStack(ctx, "stack-1", nil))

	exps, err := s.ListExposures(ctx)
	require.NoError(t, err)
	require.Len(t, exps, 1, "only the unrelated exposure survives")
	assert.Equal(t, unrelated.ID, exps[0].ID)

	require.Len(t, tunnel.removeCalls, 2)
	var removedHostnames []string
	for _, c := range tunnel.removeCalls {
		removedHostnames = append(removedHostnames, c.Hostname)
	}
	assert.ElementsMatch(t, []string{"stack.example.com", "worker.example.com"}, removedHostnames)

	remaining, err := provider.ListRecords(ctx, "z1")
	require.NoError(t, err)
	require.Len(t, remaining, 1, "only the unrelated exposure's DNS record remains")
	assert.Equal(t, unrelated.RecordID, remaining[0].ID)
}

func TestService_CreateExposure_WithTrialsOffAsksInVainAndBehavesAsWithoutTrials(t *testing.T) {
	s, repo, _, _, g := newExposureFixture(t)

	e, err := s.CreateExposure(context.Background(), CreateExposureInput{
		GatewayID: g.ID, Hostname: "app.example.com", ServiceID: "c-app", Port: 8080, ZoneID: "z1", Zone: "example.com", Trial: true,
	})
	require.NoError(t, err)
	assert.Nil(t, e.Trial, "an instance with trials off puts no exposure on trial, whatever the adapter asked")
	assert.NotContains(t, repo.topics(), TopicTrialChanged)
	_, err = repo.GetExposure(context.Background(), e.ID)
	require.NoError(t, err)
}

// heldTunnel holds the first route call part-way, as a slow provider does, and counts every call.
type heldTunnel struct {
	*fakeTunnelProvider
	entered, release chan struct{}
	calls            atomic.Int32
}

func (h *heldTunnel) RouteTunnelHostname(ctx context.Context, tunnelID string, route TunnelRoute) error {
	if h.calls.Add(1) == 1 {
		close(h.entered)
		<-h.release
	}
	return h.fakeTunnelProvider.RouteTunnelHostname(ctx, tunnelID, route)
}

func TestService_CreateExposure_OneCreateIsAtTheProviderAtATimeWhileTrialsAreOn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, repo, tunnel, _, g := newExposureFixture(t)
		repo.trialsOn = true
		held := &heldTunnel{fakeTunnelProvider: tunnel, entered: make(chan struct{}), release: make(chan struct{})}
		s.tunnel = held
		in := CreateExposureInput{GatewayID: g.ID, Hostname: "app.example.com", ServiceID: "c-app", Port: 8080, ZoneID: "z1", Zone: "example.com"}
		results := make(chan error, 2)
		create := func() {
			_, err := s.CreateExposure(context.Background(), in)
			results <- err
		}
		go create()
		<-held.entered
		go create()
		synctest.Wait()
		assert.EqualValues(t, 1, held.calls.Load(), "a second create for the hostname waits; it does not re-point the route under the first")

		close(held.release)
		require.NoError(t, <-results)
		require.NoError(t, <-results)
		exps, err := repo.ListExposures(context.Background())
		require.NoError(t, err)
		assert.Len(t, exps, 1, "and once the first is saved it returns that exposure")
		assert.EqualValues(t, 1, held.calls.Load())
	})
}

// With trials off and none open there is no revert to race, so exposure work runs as on a server without the feature.
func TestService_Exposures_WithTrialsOff_NeitherWaitOnEachOtherNorReadTrials(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, repo, tunnel, _, g := newExposureFixture(t)
		held := &heldTunnel{fakeTunnelProvider: tunnel, entered: make(chan struct{}), release: make(chan struct{})}
		s.tunnel = held
		results := make(chan error, 2)
		create := func(hostname string) {
			_, err := s.CreateExposure(context.Background(), CreateExposureInput{
				GatewayID: g.ID, Hostname: hostname, ServiceID: "c-app", Port: 8080, ZoneID: "z1", Zone: "example.com", Trial: true,
			})
			results <- err
		}
		go create("app.example.com")
		<-held.entered
		go create("api.example.com")
		synctest.Wait()
		assert.EqualValues(t, 2, held.calls.Load(), "the second create reaches the provider while the first is still there")

		close(held.release)
		require.NoError(t, <-results)
		require.NoError(t, <-results)
		exps, err := repo.ListExposures(context.Background())
		require.NoError(t, err)
		require.Len(t, exps, 2)
		require.NoError(t, errOf(s.DeleteExposure(context.Background(), exps[0].ID)))
		assert.Zero(t, repo.trialReads.Load(), "neither the switch nor the open trials are read")
	})
}

// vanishingRepo deletes each exposure right after listing it, as a revert finishing between the list and the re-route.
type vanishingRepo struct{ *fakeRepo }

func (r vanishingRepo) ListExposuresByService(ctx context.Context, serviceID string) ([]*Exposure, error) {
	exps, err := r.fakeRepo.ListExposuresByService(ctx, serviceID)
	for _, e := range exps {
		_ = r.DeleteExposure(ctx, e.ID) //nolint:errcheck // the in-memory fake never fails
	}
	return exps, err
}

func TestService_ReconcileExposures_AnExposureRemovedSinceTheListIsNotSavedBack(t *testing.T) {
	s, repo, tunnel, _, g := newExposureFixture(t)
	e, err := s.CreateExposure(context.Background(), CreateExposureInput{
		GatewayID: g.ID, Hostname: "app.example.com", ServiceID: "c-app", Port: 8080, ZoneID: "z1", Zone: "example.com",
	})
	require.NoError(t, err)
	s.repo = vanishingRepo{repo}

	renamed := ExposureTarget{ContainerID: "c-app", Name: "app-1", StackID: "s-app", Machine: "host1", Networks: []string{"net1"}, Running: true}
	require.NoError(t, errOf(s.ReconcileExposures(context.Background(), []ExposureTarget{renamed})))
	_, err = repo.GetExposure(context.Background(), e.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a re-route must not bring back an exposure that was removed meanwhile")
	routes, err := tunnel.ListTunnelHostnames(context.Background(), "t1")
	require.NoError(t, err)
	for _, r := range routes {
		assert.NotContains(t, r.Service, "app-1", "nor point its hostname at the container again")
	}
}

// A stack's hostname that someone has routed to anything but the stack's own containers at the provider keeps its route and
// its record.
func TestService_DeleteExposuresForStack_TakesDownOnlyWhatStillLeadsToTheStack(t *testing.T) {
	for name, tt := range map[string]struct {
		routed  string
		listErr error
		down    bool // the record goes, and the route when there is still one
		err     error
	}{
		"to the row's service":                      {routed: "http://whoami-app:80", down: true},
		"to the row's service on another port":      {routed: "http://whoami-app:3000", down: true},
		"to a container of the stack":               {routed: "http://whoami-app-web-1:80", down: true},
		"to a container of the stack, another port": {routed: "https://whoami-app-web-1", down: true},
		"to another stack":                          {routed: "http://other-web-1:3000"},
		"to something that is no container":         {routed: "http_status:404"},
		"nowhere any more":                          {down: true},
		"through a tunnel that is gone":             {listErr: apperrs.ErrNotFound, down: true},
		"through a provider that is down":           {listErr: errors.New("503"), err: apperrs.ErrRetryable},
	} {
		t.Run(name, func(t *testing.T) {
			s, repo, tunnel, _, _ := newAgentOnlyFixture(t)
			e, err := s.CreateExposure(t.Context(), whoamiExposure)
			require.NoError(t, err)
			repo.stackExposures = map[string][]string{"s-whoami": {e.ID}}
			tunnel.routeCalls[0].Service, tunnel.listErr, tunnel.removeErr = tt.routed, tt.listErr, tt.listErr
			if tt.routed == "" {
				tunnel.routeCalls = nil
			}

			err = s.DeleteExposuresForStack(t.Context(), "s-whoami", []string{"whoami-app-web-1"})

			records := s.provider.(*fakeProvider).records["z1"]
			_, gone := repo.GetExposure(t.Context(), e.ID)
			if tt.err != nil {
				require.Error(t, err)
				require.NoError(t, gone, "nothing is half done, so the next delete can finish")
				assert.Empty(t, tunnel.removeCalls)
				assert.Len(t, records, 1)
				return
			}
			require.NoError(t, err)
			require.ErrorIs(t, gone, apperrs.ErrNotFound, "the row goes either way")
			assert.Equal(t, tt.down, len(records) == 0)
			assert.Equal(t, tt.down, len(tunnel.removeCalls) == 1)
		})
	}
}

func TestService_RepairExposure(t *testing.T) {
	gone := func(c *fakeContainerLookup) { delete(c.byID, "c-whoami") }
	for name, tt := range map[string]struct {
		change  func(c *fakeContainerLookup)
		service string
		err     error
	}{
		"its container runs":                           {change: func(*fakeContainerLookup) {}, service: "whoami-app"},
		"a row from before containers were recorded":   {change: func(*fakeContainerLookup) {}, service: "whoami-app-web-1"},
		"its container is gone":                        {change: gone, service: "whoami-app-web-1"},
		"its container is a placeholder":               {change: func(c *fakeContainerLookup) { c.byID["c-whoami"].Placeholder = true }, service: "whoami-app-web-1"},
		"gone, and the stack moved to another machine": {change: func(c *fakeContainerLookup) { gone(c); c.byID["c-web"].Machine = "host2" }, service: "whoami-app", err: apperrs.ErrInvalid},
		"gone, and nobody knows for what":              {change: func(c *fakeContainerLookup) { gone(c); delete(c.byID, "c-web") }, service: "whoami-app", err: apperrs.ErrNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			s, repo, tunnel, _, _ := newAgentOnlyFixture(t)
			containers := s.containers.(*fakeContainerLookup)
			e, err := s.CreateExposure(t.Context(), whoamiExposure)
			require.NoError(t, err)
			containers.byID["c-web"] = &ExposureTarget{ContainerID: "c-web", Name: "whoami-app-web-1", StackID: "s-whoami", Machine: "host1", Running: true}
			tt.change(containers)
			if name == "a row from before containers were recorded" {
				e.ServiceID = ""
				require.NoError(t, repo.SaveExposure(t.Context(), *e))
			}

			require.ErrorIs(t, s.RepairExposure(t.Context(), e, "c-web"), tt.err)

			saved, err := repo.GetExposure(t.Context(), e.ID)
			require.NoError(t, err)
			assert.Equal(t, tt.service, saved.Service)
			assert.Equal(t, "http://"+tt.service+":80", tunnel.routeCalls[len(tunnel.routeCalls)-1].Service)
		})
	}
}
