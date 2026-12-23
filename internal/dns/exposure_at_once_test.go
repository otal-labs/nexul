package dns

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// meanwhile runs once, beside the first call that gets to it, which goes on when it is done or has had long enough to be if
// it waits for that call.
type meanwhile struct{ run func() }

func (m *meanwhile) pass() {
	run := m.run
	if run == nil {
		return
	}
	m.run = nil
	done := make(chan struct{})
	go func() { defer close(done); run() }()
	select {
	case <-done:
	case <-time.After(200 * time.Millisecond):
	}
}

type tunnelsMeanwhile struct {
	*fakeTunnelProvider
	*meanwhile
}

func (p tunnelsMeanwhile) RouteTunnelHostname(ctx context.Context, tunnelID string, route TunnelRoute) error {
	p.pass()
	return p.fakeTunnelProvider.RouteTunnelHostname(ctx, tunnelID, route)
}

func (p tunnelsMeanwhile) RemoveTunnelHostname(ctx context.Context, tunnelID, hostname string) error {
	p.pass()
	return p.fakeTunnelProvider.RemoveTunnelHostname(ctx, tunnelID, hostname)
}

type deploysMeanwhile struct {
	*fakeProvisioner
	*meanwhile
}

func (p deploysMeanwhile) Provision(ctx context.Context, in AgentSpec) (*AgentProvisioned, error) {
	p.pass()
	return p.fakeProvisioner.Provision(ctx, in)
}

// Nothing but the check before it keeps a hostname to one exposure, so two at once would both be listed and one of them
// would lie about where the hostname goes.
func TestCreateExposure_OneHostnameTwiceAtOnce_IsOneExposure(t *testing.T) {
	for name, tt := range map[string]struct {
		port int
		want error
	}{"a retry of the same": {80, nil}, "another port": {8080, apperrs.ErrConflict}} {
		t.Run(name, func(t *testing.T) {
			s, repo, tunnels, _, _ := newAgentOnlyFixture(t)
			second := make(chan error, 1)
			s.tunnel = tunnelsMeanwhile{tunnels, &meanwhile{func() {
				other := whoamiExposure
				other.Port = tt.port
				_, err := s.CreateExposure(t.Context(), other)
				second <- err
			}}}
			_, err := s.CreateExposure(t.Context(), whoamiExposure)
			require.NoError(t, err)
			require.ErrorIs(t, <-second, tt.want)
			exps, err := repo.ListExposures(t.Context())
			require.NoError(t, err)
			require.Len(t, exps, 1)
			assert.Equal(t, 80, exps[0].Port)
		})
	}
}

// A machine's first two sites each find it without a gateway; a second Traefik there could never take ports 80 and 443.
func TestCreateExposure_AMachinesFirstTwoAtOnce_ShareOneGateway(t *testing.T) {
	repo, containers, deploys := newFakeRepo(), newFakeContainerLookup(), &fakeProvisioner{}
	containers.add("shop", ExposureTarget{ContainerID: "c-shop", Name: "shop", StackID: "s-shop", Machine: "host1", Networks: []string{"shop_default"}, Running: true})
	containers.add("blog", ExposureTarget{ContainerID: "c-blog", Name: "blog", StackID: "s-blog", Machine: "host1", Networks: []string{"blog_default"}, Running: true})
	s := newGatewayService(repo, newFakeTunnelProvider(), deploys, containers)
	site := func(name string) error {
		_, err := s.CreateExposure(t.Context(), CreateExposureInput{Hostname: name + ".example.com", ServiceID: "c-" + name, Port: 80, ZoneID: "z1", Zone: "example.com", Kind: GatewayProxy})
		return err
	}
	second := make(chan error, 1)
	s.provisioner = deploysMeanwhile{deploys, &meanwhile{func() { second <- site("blog") }}}
	require.NoError(t, site("shop"))
	require.NoError(t, <-second)
	assert.Len(t, deploys.calls, 1)
	gateways, err := repo.ListGateways(t.Context())
	require.NoError(t, err)
	assert.Len(t, gateways, 1)
}

// A network has one gateway, which the second finds out before it deploys a container that nothing would ever remove.
func TestCreateGateway_OneNetworkTwiceAtOnce_DeploysOne(t *testing.T) {
	deploys := &fakeProvisioner{}
	s := newGatewayService(newFakeRepo(), newFakeTunnelProvider(), deploys, newFakeContainerLookup())
	create := func() error {
		_, err := s.CreateGateway(t.Context(), CreateGatewayInput{Kind: GatewayProxy, DockerNetwork: "edge", ZoneID: "z1", Zone: "example.com", ServerAddress: "203.0.113.10", Target: "host1"})
		return err
	}
	second := make(chan error, 1)
	s.provisioner = deploysMeanwhile{deploys, &meanwhile{func() { second <- create() }}}
	require.NoError(t, create())
	require.ErrorIs(t, <-second, apperrs.ErrConflict)
	assert.Len(t, deploys.calls, 1)
}

// Left behind, the hostname would lead to the next stack of that name, with nothing in Nexul that lists it.
func TestCreateExposure_ItsStackDeletedMeanwhile_LeavesNothing(t *testing.T) {
	t.Parallel()
	s, repo, tunnels, _, _ := newAgentOnlyFixture(t)
	containers := s.containers.(*fakeContainerLookup)
	s.tunnel = tunnelsMeanwhile{tunnels, &meanwhile{func() {
		containers.mu.Lock()
		defer containers.mu.Unlock()
		delete(containers.byID, "c-whoami")
		delete(containers.byStackID, "s-whoami")
	}}}
	_, err := s.CreateExposure(t.Context(), whoamiExposure)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	exps, err := repo.ListExposures(t.Context())
	require.NoError(t, err)
	assert.Empty(t, exps)
	routes, err := tunnels.ListTunnelHostnames(t.Context(), "t1")
	require.NoError(t, err)
	assert.Empty(t, routes)
	records, err := s.provider.ListRecords(t.Context(), "z1")
	require.NoError(t, err)
	assert.Empty(t, records)
}

// goneRepo saves nothing for a request that is over, as the database does.
type goneRepo struct{ *fakeRepo }

func (r goneRepo) SaveExposure(ctx context.Context, e Exposure, evts ...eventbus.OutboxEvent) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return r.fakeRepo.SaveExposure(ctx, e, evts...)
}

func TestCreateExposure_CallerGoneWhileTheProviderAnswers_IsSaved(t *testing.T) {
	t.Parallel()
	s, repo, tunnels, _, _ := newAgentOnlyFixture(t)
	s.repo = goneRepo{repo}
	ctx, leave := context.WithCancel(t.Context())
	s.tunnel = tunnelsMeanwhile{tunnels, &meanwhile{leave}}
	_, err := s.CreateExposure(ctx, whoamiExposure)
	require.NoError(t, err)
	exps, err := repo.ListExposures(t.Context())
	require.NoError(t, err)
	assert.Len(t, exps, 1, "the hostname is public now, so it is listed")
}

func TestDeleteExposuresForStack_OneAddedMeanwhile_GoesToo(t *testing.T) {
	t.Parallel()
	s, repo, tunnels, _, _ := newAgentOnlyFixture(t)
	first, err := s.CreateExposure(t.Context(), whoamiExposure)
	require.NoError(t, err)
	repo.stackExposures = map[string][]string{"s-whoami": {first.ID}}
	s.tunnel = tunnelsMeanwhile{tunnels, &meanwhile{func() {
		other := whoamiExposure
		other.Hostname = "late.example.com"
		late, err := s.CreateExposure(t.Context(), other)
		if assert.NoError(t, err) {
			repo.mu.Lock()
			defer repo.mu.Unlock()
			repo.stackExposures["s-whoami"] = []string{first.ID, late.ID}
		}
	}}}
	require.NoError(t, s.DeleteExposuresForStack(t.Context(), "s-whoami", []string{"whoami-app"}))
	exps, err := repo.ListExposures(t.Context())
	require.NoError(t, err)
	assert.Empty(t, exps)
}

func TestDeleteExposuresForStack_OneDeletedMeanwhile_IsReleased(t *testing.T) {
	t.Parallel()
	s, repo, tunnels, _, _ := newAgentOnlyFixture(t)
	first, err := s.CreateExposure(t.Context(), whoamiExposure)
	require.NoError(t, err)
	other := whoamiExposure
	other.Hostname = "other.example.com"
	second, err := s.CreateExposure(t.Context(), other)
	require.NoError(t, err)
	repo.stackExposures = map[string][]string{"s-whoami": {first.ID, second.ID}}
	s.tunnel = tunnelsMeanwhile{tunnels, &meanwhile{func() { assert.NoError(t, repo.DeleteExposure(t.Context(), second.ID)) }}}
	require.NoError(t, s.DeleteExposuresForStack(t.Context(), "s-whoami", []string{"whoami-app"}))
	exps, err := repo.ListExposures(t.Context())
	require.NoError(t, err)
	assert.Empty(t, exps)
}
