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
	s.tunnel = slowTunnels{tunnels, func() { require.NoError(t, errOf(s.DeleteTunnel(t.Context(), was.ID))) }}
	_, err := s.RouteTunnelHostname(t.Context(), shopRoute)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	_, err = repo.GetTunnel(t.Context(), was.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

// leftTunnels saves no tunnel for a request that is over, as the database does.
type leftTunnels struct{ *fakeRepo }

func (r leftTunnels) SaveTunnel(ctx context.Context, t Tunnel, evts ...eventbus.OutboxEvent) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return r.fakeRepo.SaveTunnel(ctx, t, evts...)
}

// leavingTunnels is a caller who leaves while the provider does what they asked for.
type leavingTunnels struct {
	*fakeTunnelProvider
	leave func()
}

func (p leavingTunnels) CreateTunnel(ctx context.Context, name string) (*Tunnel, error) {
	p.leave()
	return p.fakeTunnelProvider.CreateTunnel(ctx, name)
}

func (p leavingTunnels) RotateTunnelCredentials(ctx context.Context, tunnelID string) (string, error) {
	p.leave()
	return p.fakeTunnelProvider.RotateTunnelCredentials(ctx, tunnelID)
}

func (p leavingTunnels) RouteTunnelHostname(ctx context.Context, tunnelID string, route TunnelRoute) error {
	p.leave()
	return p.fakeTunnelProvider.RouteTunnelHostname(ctx, tunnelID, route)
}

// The provider has done it by then: a token nobody stored leaves the next cloudflared unable to connect, and a tunnel or a
// record nobody stored stays there for good.
func TestTunnel_CallerGoneWhileTheProviderAnswers_IsStored(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		change func(*Service, context.Context, string) error
		stored func(t *testing.T, was *Tunnel, now []*Tunnel)
	}{
		"created": {
			func(s *Service, ctx context.Context, _ string) error {
				_, err := s.CreateTunnel(ctx, CreateTunnelInput{Name: "staging"})
				return err
			},
			func(t *testing.T, _ *Tunnel, now []*Tunnel) { t.Helper(); assert.Len(t, now, 2) },
		},
		"its credentials replaced": {
			func(s *Service, ctx context.Context, id string) error {
				_, err := s.RotateTunnelCredentials(ctx, id)
				return err
			},
			func(t *testing.T, was *Tunnel, now []*Tunnel) {
				t.Helper()
				assert.NotEqual(t, was.Token, now[0].Token)
			},
		},
		"routed": {
			func(s *Service, ctx context.Context, _ string) error {
				_, err := s.RouteTunnelHostname(ctx, shopRoute)
				return err
			},
			func(t *testing.T, _ *Tunnel, now []*Tunnel) { t.Helper(); assert.NotEmpty(t, now[0].RecordID) },
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, repo, tunnels, was := newSlowTunnel(t)
			ctx, leave := context.WithCancel(t.Context())
			s.repo, s.tunnel = leftTunnels{repo}, leavingTunnels{tunnels, leave}
			require.NoError(t, tt.change(s, ctx, was.ID))
			now, err := repo.ListTunnels(t.Context())
			require.NoError(t, err)
			tt.stored(t, was, now)
		})
	}
}

// atOnce has a second call go on beside the first one at the provider, until it is done or waits for the first.
type atOnce struct {
	*fakeTunnelProvider
	second func()
	token  int
}

func (p *atOnce) beside() {
	second := p.second
	if second == nil {
		return
	}
	p.second = nil
	done := make(chan struct{})
	go func() { defer close(done); second() }()
	select {
	case <-done:
	case <-time.After(200 * time.Millisecond):
	}
}

func (p *atOnce) CreateTunnel(ctx context.Context, name string) (*Tunnel, error) {
	p.beside()
	return p.fakeTunnelProvider.CreateTunnel(ctx, name)
}

// RotateTunnelCredentials has ended every token but the last one it gave.
func (p *atOnce) RotateTunnelCredentials(context.Context, string) (string, error) {
	p.token++
	token := "token-" + itoa(p.token)
	p.beside()
	return token, nil
}

func TestRotateTunnelCredentials_TwoAtOnce_KeepsTheLastToken(t *testing.T) {
	t.Parallel()
	s, repo, tunnels, was := newSlowTunnel(t)
	second := make(chan error, 1)
	provider := &atOnce{fakeTunnelProvider: tunnels}
	provider.second = func() {
		_, err := s.RotateTunnelCredentials(t.Context(), was.ID)
		second <- err
	}
	s.tunnel = provider
	_, err := s.RotateTunnelCredentials(t.Context(), was.ID)
	require.NoError(t, err)
	require.NoError(t, <-second)
	now, err := repo.GetTunnel(t.Context(), was.ID)
	require.NoError(t, err)
	kept, err := s.decryptTunnelToken(now.Token)
	require.NoError(t, err)
	assert.Equal(t, "token-2", kept)
}

func TestCreateTunnel_OneNameTwiceAtOnce_IsOneTunnel(t *testing.T) {
	t.Parallel()
	s, _, tunnels, _ := newSlowTunnel(t)
	second := make(chan error, 1)
	create := func() error {
		_, err := s.CreateTunnel(t.Context(), CreateTunnelInput{Name: "staging"})
		return err
	}
	s.tunnel = &atOnce{fakeTunnelProvider: tunnels, second: func() { second <- create() }}
	require.NoError(t, create())
	require.NoError(t, <-second)
	made, err := tunnels.ListTunnels(t.Context())
	require.NoError(t, err)
	assert.Len(t, made, 2, "prod and one staging")
}
