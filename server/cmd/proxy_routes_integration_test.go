package main

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/dns"
	"github.com/otal-labs/nexul/internal/platform/config"
	"github.com/otal-labs/nexul/internal/platform/eventbus/inprocess"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/runner"
)

type routesPushed struct {
	mu    sync.Mutex
	calls []string
	last  string
}

func (p *routesPushed) JoinNetworks(context.Context, string, string, []string) error { return nil }

func (p *routesPushed) SetRoutes(_ context.Context, machine, container, routes string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls, p.last = append(p.calls, machine+"/"+container), routes
	return nil
}

func (p *routesPushed) got() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.calls...)
}

// TestProxyRoutes_ARunnerConnectingGetsItsMachinesProxyRoutes: the connect event names a machine by id, and the proxy
// gateways on it, only, are sent their routes again.
func TestProxyRoutes_ARunnerConnectingGetsItsMachinesProxyRoutes(t *testing.T) {
	t.Parallel()
	db := migrated.DB(t)
	store := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	bus := inprocess.New(inprocess.Options{Logger: logger, DedupeStore: store.ProcessedEvents, DeadLetterStore: store.DeadLetters})
	t.Cleanup(func() { _ = bus.Close() }) //nolint:errcheck // a close error says nothing about what the test checks
	cfg := &config.Config{DBPath: filepath.Join(t.TempDir(), "nexul.db"), HTTPAddr: "127.0.0.1:0", AuthSecret: "0123456789abcdef0123456789abcdef"}
	svc := wireCoreServices(cfg, store, []byte("0123456789abcdef0123456789abcdef"), bus, logger)
	pushed := &routesPushed{}
	svc.dnsSvc.SetRunnerJoin(pushed)
	wireDomainEventSubscriptions(context.Background(), bus, svc)
	f := seedPermFixture(t, db, svc, store)
	ctx := context.Background()
	now := time.Now().UTC()
	require.NoError(t, store.Machines.Create(ctx, &runner.Machine{ID: "machine-1", Name: "m1", FirstSeen: now, LastSeen: now}))
	require.NoError(t, store.Machines.Create(ctx, &runner.Machine{ID: "machine-2", Name: "m2", FirstSeen: now, LastSeen: now}))
	require.NoError(t, store.Services.Create(ctx, &deploy.Container{ID: "c-gw", StackID: f.stack, Name: "gw", ContainerName: "traefik-1"}))
	require.NoError(t, store.DNS.SaveGateway(ctx, dns.Gateway{ID: "gw-1", Kind: dns.GatewayProxy, DockerNetwork: "net1", Machine: "m1", ServiceID: f.stack, CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, store.DNS.SaveGateway(ctx, dns.Gateway{ID: "gw-2", Kind: dns.GatewayProxy, DockerNetwork: "net2", Machine: "m2", ServiceID: f.stack, CreatedAt: now, UpdatedAt: now}))

	require.NoError(t, bus.Publish(ctx, runner.TopicRunnerConnected, runner.RunnerConnectedEvent{RunnerID: "r-1", MachineID: "machine-1"}))

	require.Eventually(t, func() bool { return len(pushed.got()) > 0 }, loopWait, 10*time.Millisecond)
	assert.Equal(t, []string{"m1/traefik-1"}, pushed.got(), "only the connecting runner's machine")
}

// TestCopyRoutes_TheGatewayHearsOfEveryChangeWhoeverMadeIt: the gateway's own stack is the instance's, which someone who may change a
// project's stack need not be able to see.
func TestCopyRoutes_TheGatewayHearsOfEveryChangeWhoeverMadeIt(t *testing.T) {
	t.Parallel()
	f := machinesFixture(t)
	ctx := context.Background()
	now := time.Now().UTC()
	pushed := &routesPushed{}
	f.svc.dnsSvc.SetRunnerJoin(pushed)
	wireCopyRoutes(f.svc, f.store, stackSleeper{}, "0123456789abcdef0123456789abcdef")
	own := identitytest.OwnDevice(signedIn(uOwner))
	_, err := f.svc.authSvc.UpdateInstanceURL(own, uOwner, "https://nexul.example.com")
	require.NoError(t, err)

	_, err = f.db.ExecContext(ctx, `UPDATE roles SET permissions = '["stacks:read","stacks:write"]' WHERE id = 'role-nodns'`)
	require.NoError(t, err)
	_, err = f.db.ExecContext(ctx, `INSERT INTO project_repos (project_id, owner, name, full_name, added_at) VALUES (?, 'acme', 'shop', 'acme/shop', 1)`, pGeneral)
	require.NoError(t, err)
	rule := deploy.BranchDeployRule{Pattern: "feature/*", DockerNetwork: "edge", HostnameTemplate: "{branch}.example.com", Port: 80}
	for _, st := range []deploy.Stack{
		{ID: "st-proxy", Name: "proxy", Slug: "proxy"},
		{ID: "st-base", ProjectID: pGeneral, Name: "shop", Slug: "shop", BuildSource: &deploy.BuildSource{RepoOwner: "acme", RepoName: "shop"}, BranchDeployRules: []deploy.BranchDeployRule{rule}},
		{ID: "st-copy", ProjectID: pGeneral, Name: "shop-x", Slug: "shop-x", DerivedFrom: "st-base", Branch: "feature/x"},
	} {
		st.Machine, st.Strategy, st.DockerNetwork, st.Managed, st.CreatedAt, st.UpdatedAt = "m1", deploy.StrategyRun, "edge", true, now, now
		require.NoError(t, f.store.Stacks.Create(ctx, &st))
		require.NoError(t, f.store.Services.Create(ctx, &deploy.Container{ID: "c-" + st.ID, StackID: st.ID, Name: st.Slug, ContainerName: st.Slug}))
	}
	require.NoError(t, f.store.DNS.SaveGateway(ctx, dns.Gateway{ID: "gw-1", Kind: dns.GatewayProxy, DockerNetwork: "edge", Machine: "m1", ServiceID: "st-proxy", CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, f.store.DNS.SaveExposure(ctx, dns.Exposure{ID: "e1", GatewayID: "gw-1", Hostname: "x.example.com", ServiceID: "c-st-copy", Service: "shop-x", Port: 80, CreatedAt: now, UpdatedAt: now}))

	editor := as(uNoDNS)
	base, err := f.svc.deploySvc.GetStack(editor, "st-base")
	require.NoError(t, err)
	base.BranchDeployRules[0].RequireLogin = true
	_, err = f.svc.deploySvc.UpdateStack(editor, *base)
	require.NoError(t, err)
	assert.Contains(t, pushed.last, "https://nexul.example.com/pub/preview-login/c-st-copy/x.example.com")

	_, err = f.svc.authSvc.UpdateInstanceURL(own, uOwner, "https://nexul.example.org")
	require.NoError(t, err)
	assert.Contains(t, pushed.last, "https://nexul.example.org/pub/preview-login/", "the address the gateways ask at moved")
}
