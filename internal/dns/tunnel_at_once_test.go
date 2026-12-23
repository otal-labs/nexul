package dns

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// slowTunnels is Cloudflare taking its time over a route, long enough for during.
type slowTunnels struct {
	*fakeTunnelProvider
	during func()
}

func (p slowTunnels) RouteTunnelHostname(ctx context.Context, tunnelID string, route TunnelRoute) error {
	p.during()
	return p.fakeTunnelProvider.RouteTunnelHostname(ctx, tunnelID, route)
}

// slowDeploys is a deploy of the tunnel's agent that takes long enough for during.
type slowDeploys struct {
	*fakeProvisioner
	during func()
}

func (p slowDeploys) Provision(ctx context.Context, in AgentSpec) (*AgentProvisioned, error) {
	p.during()
	return p.fakeProvisioner.Provision(ctx, in)
}

var shopRoute = RouteTunnelInput{TunnelID: "tunnel-1", Hostname: "shop.example.com", Service: "http://shop:80", ZoneID: "z1", Zone: "example.com"}

func newSlowTunnel(t *testing.T) (*Service, *fakeRepo, *fakeTunnelProvider, *Tunnel) {
	t.Helper()
	repo, tunnels := newFakeRepo(), newFakeTunnelProvider()
	s := newTunnelService(repo, tunnels, &fakeProvisioner{})
	tunnel, err := s.CreateTunnel(t.Context(), CreateTunnelInput{Name: "prod"})
	require.NoError(t, err)
	return s, repo, tunnels, tunnel
}

// Cloudflare has ended the token a rotation replaced, so saving it back would leave the next cloudflared unable to connect.
func TestRouteTunnelHostname_TokenReplacedMeanwhile_KeepsTheNewOne(t *testing.T) {
	for name, routeErr := range map[string]error{"routed": nil, "refused": errBoom} {
		t.Run(name, func(t *testing.T) {
			s, repo, tunnels, was := newSlowTunnel(t)
			tunnels.routeErr = routeErr
			s.tunnel = slowTunnels{tunnels, func() {
				_, err := s.RotateTunnelCredentials(t.Context(), was.ID)
				require.NoError(t, err)
			}}
			_, err := s.RouteTunnelHostname(t.Context(), shopRoute)
			assert.Equal(t, routeErr == nil, err == nil)
			now, err := repo.GetTunnel(t.Context(), was.ID)
			require.NoError(t, err)
			assert.NotEqual(t, was.Token, now.Token)
			assert.Equal(t, routeErr == nil, now.Hostname == "shop.example.com")
		})
	}
}

func TestProvisionTunnelAgent_HostnameRoutedMeanwhile_IsKept(t *testing.T) {
	s, repo, _, was := newSlowTunnel(t)
	s.provisioner = slowDeploys{&fakeProvisioner{}, func() {
		_, err := s.RouteTunnelHostname(t.Context(), shopRoute)
		require.NoError(t, err)
	}}
	_, err := s.ProvisionTunnelAgent(t.Context(), was.ID, AgentSpec{Target: "host1"})
	require.NoError(t, err)
	now, err := repo.GetTunnel(t.Context(), was.ID)
	require.NoError(t, err)
	assert.Equal(t, []any{"shop.example.com", true}, []any{now.Hostname, now.AgentServiceID != ""})
	assert.NotEmpty(t, now.RecordID, "without it, deleting the tunnel leaves its DNS record behind")
}

func TestRouteTunnelHostname_TunnelDeletedMeanwhile_StaysDeleted(t *testing.T) {
	s, repo, tunnels, was := newSlowTunnel(t)
	s.tunnel = slowTunnels{tunnels, func() { require.NoError(t, s.DeleteTunnel(t.Context(), was.ID)) }}
	_, err := s.RouteTunnelHostname(t.Context(), shopRoute)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	_, err = repo.GetTunnel(t.Context(), was.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}
