package main

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/dns"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/topology"
	"github.com/otal-labs/nexul/internal/workspace"
)

// topologyFixture adds a second workspace with its own stack to the permission fixture, a container for each stack,
// and the infra stack as a gateway routing a hostname to the default workspace's web container.
func topologyFixture(t *testing.T) permFixture {
	t.Helper()
	f := newPermFixture(t)
	ctx := t.Context()
	now := time.Now()
	require.NoError(t, f.store.Workspaces.Create(ctx, &tenancy.Workspace{ID: "workspace-other", Name: "Other", Slug: "other", CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, f.store.Projects.Create(ctx, &workspace.Project{ID: "project-other", Name: "Other", Prefix: "OTH", WorkspaceID: "workspace-other", CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, f.store.Stacks.Create(ctx, &deploy.Stack{ID: "stack-other", ProjectID: "project-other", Name: "api", Slug: "api", Machine: "m1", Strategy: deploy.StrategyRun, CreatedAt: now, UpdatedAt: now}))
	for id, stack := range map[string]string{"c-web": f.stack, "c-cf": f.infra, "c-other": "stack-other"} {
		require.NoError(t, f.store.Services.Create(ctx, &deploy.Container{ID: id, StackID: stack, Name: id, Status: deploy.ServiceStatusRunning}))
	}
	require.NoError(t, f.store.DNS.SaveGateway(ctx, dns.Gateway{ID: "gw-1", Kind: dns.GatewayTunnel, DockerNetwork: "net", Machine: "m1", ServiceID: f.infra, CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, f.store.DNS.SaveExposure(ctx, dns.Exposure{ID: "exp-1", GatewayID: "gw-1", Hostname: "web.example.com", ServiceID: "c-web", Port: 80, ZoneID: "z", Zone: "example.com", CreatedAt: now, UpdatedAt: now}))
	return f
}

func TestTopologyScope_AWorkspaceSeesItsServicesAndTheGatewaysRoutingToThem(t *testing.T) {
	t.Parallel()
	f := topologyFixture(t)
	scope := topologyScope{stacks: f.store.Stacks, services: f.store.Services, dns: f.store.DNS}

	own, err := scope.Services(t.Context(), "workspace-default")
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{f.stack: true, "c-web": true, f.infra: true, "c-cf": true}, own)

	other, err := scope.Services(t.Context(), "workspace-other")
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"stack-other": true, "c-other": true}, other, "the gateway routes nothing here")
}

// TestTopology_ACanvasNamesOnlyTheStacksItsReaderMayRead: holding topology:read, a reader gets the service nodes of
// the stacks they may read; a rule that denies stacks:read on one takes its node, its name and its address off their canvas.
func TestTopology_ACanvasNamesOnlyTheStacksItsReaderMayRead(t *testing.T) {
	t.Parallel()
	f := topologyFixture(t)
	topo := f.svc.topoSvc
	_, err := topo.AddServiceNode(t.Context(), topology.Node{ID: "c-web", Data: topology.NodeData{Name: "storefront web", Status: topology.ServiceRunning, Address: "10.0.0.7:80"}})
	require.NoError(t, err)
	names := func(user string) []string {
		c, err := topo.Get(as(user), wsDefault)
		require.NoError(t, err)
		out := []string{}
		for _, n := range c.Nodes {
			out = append(out, n.Data.Name)
		}
		return out
	}
	require.Equal(t, []string{"storefront web"}, names(uReader), "a stack they read")

	require.NoError(t, f.svc.accessSvc.SetRules(as(uOwner), uOwner, "stack", []string{f.stack}, access.Targets{UserIDs: []string{uReader}},
		[]permissions.Action{permissions.StacksRead}, access.StateDeny))
	assert.Empty(t, names(uReader), "its stacks:read denied to them")
	assert.Equal(t, []string{"storefront web"}, names(uOwner))
}

// TestTopologyLiveHandler_AFrameNamesItsWorkspaceAndCarriesNoCanvas: a registry change tells every workspace, a
// workspace's own change only it, and the frame holds no node, since each reader's canvas is their own.
func TestTopologyLiveHandler_AFrameNamesItsWorkspaceAndCarriesNoCanvas(t *testing.T) {
	t.Parallel()
	f := topologyFixture(t)
	var pushed []string
	publish := func(_ context.Context, topic string, payload any) error {
		assert.Equal(t, topicTopologyCanvas, topic)
		raw, err := json.Marshal(payload)
		require.NoError(t, err)
		pushed = append(pushed, string(raw))
		return nil
	}
	handle := topologyLiveHandler(f.store.Workspaces, publish)

	raw, err := json.Marshal(topology.UpdatedEvent{Environment: "default"})
	require.NoError(t, err)
	require.NoError(t, handle(t.Context(), eventbus.Event{Topic: topology.TopicUpdated, Payload: raw}))
	assert.ElementsMatch(t, []string{`{"workspace_id":"workspace-default"}`, `{"workspace_id":"workspace-other"}`}, pushed)

	pushed = nil
	raw, err = json.Marshal(topology.UpdatedEvent{Environment: "workspace-other", WorkspaceID: "workspace-other", Canvas: topology.Canvas{Nodes: []topology.Node{{ID: "net"}}}})
	require.NoError(t, err)
	require.NoError(t, handle(t.Context(), eventbus.Event{Topic: topology.TopicUpdated, Payload: raw}))
	assert.Equal(t, []string{`{"workspace_id":"workspace-other"}`}, pushed, "a workspace's own change reaches only it")

	assert.Error(t, handle(t.Context(), eventbus.Event{Topic: topology.TopicUpdated, Payload: []byte("{")}))
}

func TestLiveAudience_ATopologyFrameReachesItsWorkspacesReaders(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	a := liveAudience{access: f.svc.accessSvc}
	raw, err := json.Marshal(topologyFrame{WorkspaceID: "workspace-default"})
	require.NoError(t, err)
	for user, want := range map[string]bool{uOwner: true, uReader: true, uPlain: false, uOutsider: false} {
		assert.Equal(t, want, a.allows(as(user), topicTopologyCanvas, json.RawMessage(raw)), "as %s", user)
	}
	assert.False(t, a.allows(as(uOwner), topicTopologyCanvas, json.RawMessage(`{"nodes":[]}`)), "a frame naming no workspace reaches nobody")
}

func TestTopologyDeployStatusHandler_AComposeStackMadeWithoutItsServicesShowsWhatRuns(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ctx := t.Context()
	now := time.Now()
	require.NoError(t, f.store.Stacks.Create(ctx, &deploy.Stack{ID: "stack-shop", ProjectID: "project-general", Name: "shop", Slug: "shop", Machine: "m1", Strategy: deploy.StrategyCompose, CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, f.store.Services.Create(ctx, &deploy.Container{ID: "c-guess", StackID: "stack-shop", Name: "shop", Status: deploy.ServiceStatusPending}))
	_, err := f.svc.topoSvc.AddServiceNode(ctx, topology.Node{ID: "c-guess", Data: topology.NodeData{Name: "shop", Runtime: "docker", Status: topology.ServiceRunning}})
	require.NoError(t, err)
	require.NoError(t, f.store.Deploys.Create(ctx, &deploy.Deploy{ID: "deploy-shop", StackID: "stack-shop", Service: "shop", Status: deploy.StatusPending, CreatedAt: now, UpdatedAt: now}))

	raw, err := json.Marshal(deploy.DeployStatusChangedEvent{ID: "deploy-shop", Status: string(deploy.StatusHealthy), Services: []deploy.ObservedService{
		{Name: "api", ContainerName: "shop-api-1", Status: "healthy", Networks: []deploy.Network{{Name: "shop_default", Address: "172.30.0.2"}}},
		{Name: "web", ContainerName: "shop-web-1", Status: "running", Networks: []deploy.Network{{Name: "shop_default", Address: "172.30.0.3"}}},
	}})
	require.NoError(t, err)
	require.NoError(t, topologyDeployStatusHandler(f.svc.deploySvc, f.svc.topoSvc)(ctx, eventbus.Event{Topic: deploy.TopicDeployStatusChanged, Payload: raw}))

	canvas, err := f.svc.topoSvc.Get(ctx, "workspace-default")
	require.NoError(t, err)
	shown := map[string]topology.NodeData{}
	for _, n := range canvas.Nodes {
		shown[n.Data.Name] = n.Data
	}
	assert.NotContains(t, shown, "shop", "the stack-named guess never ran, so it leaves the canvas")
	require.Contains(t, shown, "shop/api")
	require.Contains(t, shown, "shop/web")
	assert.Equal(t, topology.ServiceHealthy, shown["shop/api"].Status)
	assert.Equal(t, "172.30.0.3", shown["shop/web"].Address)
}
