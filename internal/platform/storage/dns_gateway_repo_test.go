package storage

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/dns"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

func TestDNSRepo_GatewayRoundTrip(t *testing.T) {
	store := newTestStore(t)
	repo := store.DNS
	ctx := context.Background()

	_, err := repo.GetGateway(ctx, "g1")
	assert.True(t, errors.Is(err, apperrs.ErrNotFound), "no gateway before save")

	now := time.Date(2026, 8, 12, 12, 0, 0, 0, time.UTC)
	g := dns.Gateway{
		ID: "g1", Kind: dns.GatewayTunnel, DockerNetwork: "net1", Machine: "host1", Networks: []string{"net1", "net2"},
		ServiceID: "svc1", ServiceName: "cloudflared-prod", TunnelID: "t1",
		ZoneID: "z1", Zone: "example.com", CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, repo.SaveGateway(ctx, g))

	got, err := repo.GetGateway(ctx, "g1")
	require.NoError(t, err)
	assert.Equal(t, dns.GatewayTunnel, got.Kind)
	assert.Equal(t, "net1", got.DockerNetwork)
	assert.Equal(t, "host1", got.Machine)
	assert.ElementsMatch(t, []string{"net1", "net2"}, got.Networks)
	assert.Equal(t, "t1", got.TunnelID)

	byNet, err := repo.GetGatewayByNetwork(ctx, "net1")
	require.NoError(t, err)
	assert.Equal(t, "g1", byNet.ID)

	_, err = repo.GetGatewayByNetwork(ctx, "no-such-network")
	assert.True(t, errors.Is(err, apperrs.ErrNotFound))

	list, err := repo.ListGateways(ctx)
	require.NoError(t, err)
	assert.Len(t, list, 1)

	byMachine, err := repo.ListGatewaysByMachine(ctx, "host1")
	require.NoError(t, err)
	assert.Len(t, byMachine, 1)

	byMachine, err = repo.ListGatewaysByMachine(ctx, "no-such-machine")
	require.NoError(t, err)
	assert.Empty(t, byMachine)
}

func TestDNSRepo_GatewayNetworkIsUnique(t *testing.T) {
	store := newTestStore(t)
	repo := store.DNS
	ctx := context.Background()

	require.NoError(t, repo.SaveGateway(ctx, dns.Gateway{ID: "g1", Kind: dns.GatewayProxy, DockerNetwork: "net1"}))
	err := repo.SaveGateway(ctx, dns.Gateway{ID: "g2", Kind: dns.GatewayProxy, DockerNetwork: "net1"})
	require.Error(t, err, "the docker_network UNIQUE constraint backstops the use-case-level check")
}

func TestDNSRepo_GatewayDelete(t *testing.T) {
	store := newTestStore(t)
	repo := store.DNS
	ctx := context.Background()

	require.NoError(t, repo.SaveGateway(ctx, dns.Gateway{ID: "g1", Kind: dns.GatewayProxy, DockerNetwork: "net1"}))
	require.NoError(t, repo.DeleteGateway(ctx, "g1", eventbus.OutboxEvent{
		ID: "e1", Topic: dns.TopicGatewayChanged, Payload: dns.GatewayChangedEvent{GatewayID: "g1", Action: "deleted"},
	}))

	_, err := repo.GetGateway(ctx, "g1")
	assert.True(t, errors.Is(err, apperrs.ErrNotFound))

	err = repo.DeleteGateway(ctx, "g1")
	assert.True(t, errors.Is(err, apperrs.ErrNotFound), "deleting an absent gateway is an error")
}

func TestDNSRepo_ExposureRoundTrip(t *testing.T) {
	store := newTestStore(t)
	repo := store.DNS
	ctx := context.Background()
	require.NoError(t, repo.SaveGateway(ctx, dns.Gateway{ID: "g1", Kind: dns.GatewayTunnel, DockerNetwork: "net1"}))

	now := time.Date(2026, 8, 12, 12, 0, 0, 0, time.UTC)
	e := dns.Exposure{
		ID: "e1", GatewayID: "g1", Hostname: "app.example.com", Service: "app", ServiceID: "c-app", Port: 8080,
		ZoneID: "z1", Zone: "example.com", RecordID: "r1", CreatedAt: now, UpdatedAt: now,
		RecordAdopted: true, RecordBefore: &dns.RecordInput{Type: dns.RecordA, Name: "app.example.com", Content: "192.0.2.7", TTL: 300},
	}
	require.NoError(t, repo.SaveExposure(ctx, e))

	got, err := repo.GetExposure(ctx, "e1")
	require.NoError(t, err)
	assert.Equal(t, e, *got)

	byGateway, err := repo.ListExposuresByGateway(ctx, "g1")
	require.NoError(t, err)
	assert.Len(t, byGateway, 1)

	byServiceName, err := repo.ListExposuresByServiceName(ctx, "app")
	require.NoError(t, err)
	assert.Len(t, byServiceName, 1)

	byServiceName, err = repo.ListExposuresByServiceName(ctx, "unrelated")
	require.NoError(t, err)
	assert.Empty(t, byServiceName)

	byService, err := repo.ListExposuresByService(ctx, "c-app")
	require.NoError(t, err)
	assert.Len(t, byService, 1)

	byService, err = repo.ListExposuresByService(ctx, "c-unrelated")
	require.NoError(t, err)
	assert.Empty(t, byService)

	all, err := repo.ListExposures(ctx)
	require.NoError(t, err)
	assert.Len(t, all, 1)
}

// A stack's exposures are those of its containers and, among rows whose container is gone or was never named, those under
// its slug or name that no other stack has as good a claim to.
func TestDNSRepo_ListExposuresByStack_LeavesOutEveryOtherStacks(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	now := time.Now().UTC()
	for _, s := range []deploy.Stack{
		{ID: "mine", Name: "Shop API", Slug: "shop-api", Machine: "m1"},
		{ID: "same-name", Name: "Shop API", Slug: "shop-api", Machine: "m2"},
		{ID: "renamed", Name: "web", Slug: "old-web", Machine: "m1"},
		{ID: "web", Name: "web", Slug: "web", Machine: "m1"},
		{ID: "moved", Name: "Worker", Slug: "worker", Machine: "m2"},
		{ID: "twin", Name: "Twin", Slug: "twin-old", Machine: "m1"},
		{ID: "other-twin", Name: "Twin", Slug: "twin", Machine: "m1"},
	} {
		s.Strategy, s.CreatedAt, s.UpdatedAt = deploy.StrategyRun, now, now
		require.NoError(t, store.Stacks.Create(ctx, &s))
		require.NoError(t, store.Services.Create(ctx, &deploy.Container{ID: "ctr-" + s.ID, StackID: s.ID, Name: s.Slug}))
	}
	for _, m := range []string{"m1", "m2"} {
		require.NoError(t, store.DNS.SaveGateway(ctx, dns.Gateway{ID: "gw-" + m, Kind: dns.GatewayProxy, DockerNetwork: "edge-" + m, Machine: m}))
	}
	for i, e := range []dns.Exposure{
		{ID: "container", GatewayID: "gw-m1", ServiceID: "ctr-mine", Service: "anything"},
		{ID: "by-name", GatewayID: "gw-m1", Service: "Shop API"},
		{ID: "by-slug-container-gone", GatewayID: "gw-m1", ServiceID: "ctr-gone", Service: "shop-api"},
		{ID: "other-machine", GatewayID: "gw-m2", Service: "shop-api"},
		{ID: "other-stacks-container", GatewayID: "gw-m1", ServiceID: "ctr-web", Service: "shop-api"},
		{ID: "web-by-name", GatewayID: "gw-m1", Service: "web"},
		{ID: "left-on-the-old-machine", GatewayID: "gw-m1", Service: "worker"},
		{ID: "name-of-two", GatewayID: "gw-m1", Service: "Twin"},
		{ID: "of-a-dropped-placeholder", GatewayID: "gw-m2", ServiceID: "ctr-gone", Service: "worker-worker-1"},
		{ID: "of-its-dropped-placeholder", GatewayID: "gw-m1", ServiceID: "ctr-gone", Service: "shop-api-shop-api-1"},
	} {
		e.Hostname, e.CreatedAt = e.ID+".example.com", now.Add(time.Duration(i)*time.Second)
		require.NoError(t, store.DNS.SaveExposure(ctx, e))
	}

	together, err := store.DNS.ListExposuresByStacks(ctx, []string{"mine", "same-name", "renamed", "web", "moved", "twin"})
	require.NoError(t, err)
	for stack, want := range map[string][]string{
		"mine":      {"container", "by-name", "by-slug-container-gone", "of-its-dropped-placeholder"},
		"same-name": {"other-machine"},
		"renamed":   nil,
		"web":       {"other-stacks-container", "web-by-name"},
		"moved":     {"left-on-the-old-machine", "of-a-dropped-placeholder"},
		"twin":      nil,
	} {
		exps, err := store.DNS.ListExposuresByStack(ctx, stack)
		require.NoError(t, err)
		assert.Equal(t, exps, together[stack], "%s, asked with others", stack)
		var got []string
		for _, e := range exps {
			got = append(got, e.ID)
		}
		assert.Equal(t, want, got, stack)
	}
}

func TestDNSRepo_ExposureDelete(t *testing.T) {
	store := newTestStore(t)
	repo := store.DNS
	ctx := context.Background()
	require.NoError(t, repo.SaveGateway(ctx, dns.Gateway{ID: "g1", Kind: dns.GatewayTunnel, DockerNetwork: "net1"}))
	require.NoError(t, repo.SaveExposure(ctx, dns.Exposure{ID: "e1", GatewayID: "g1", Hostname: "app.example.com", Service: "app", Port: 8080}))

	require.NoError(t, repo.DeleteExposure(ctx, "e1", eventbus.OutboxEvent{
		ID: "ev1", Topic: dns.TopicExposureChanged, Payload: dns.ExposureChangedEvent{ExposureID: "e1", Action: "deleted"},
	}))

	_, err := repo.GetExposure(ctx, "e1")
	assert.True(t, errors.Is(err, apperrs.ErrNotFound))
}
