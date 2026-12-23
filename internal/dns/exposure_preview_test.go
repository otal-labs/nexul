package dns

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// usedHostnames is a store where these hostnames answer already and these gateways are on trial.
type usedHostnames struct {
	*fakeRepo
	used   []string
	closed []string
	err    error
}

func (u usedHostnames) ListHostnamesInUse(context.Context, []string) ([]string, error) {
	return u.used, u.err
}

func (u usedHostnames) ListClosedGatewayIDs(context.Context) ([]string, error) {
	return u.closed, nil
}

func exposeOn(serviceID, hostname string) CreateExposureInput {
	return CreateExposureInput{Hostname: hostname, ServiceID: serviceID, Port: 8080, ZoneID: "z1", Zone: "example.com"}
}

func TestPreviewExposures_RefusesOneInputWithoutTheOthers(t *testing.T) {
	t.Parallel()
	s, repo, tunnel, _, _ := newExposureFixture(t)
	s.repo = usedHostnames{fakeRepo: repo, used: []string{"taken.example.com"}}
	s.provider.(*fakeProvider).records["z1"] = []Record{
		{Type: RecordA, Name: "site.example.com", Content: "203.0.113.9"},
		{Type: "TXT", Name: "app.example.com", Content: "v=spf1"},
		{Type: RecordCNAME, Name: "again.example.com", Content: "T1.cfargotunnel.com"},
		{Type: RecordCNAME, Name: "*.example.com", Content: "elsewhere.example.org"},
	}
	require.NoError(t, tunnel.RouteTunnelHostname(t.Context(), "t1", TunnelRoute{Hostname: "live.example.com", Service: "http://old:80"}))
	require.NoError(t, tunnel.RouteTunnelHostname(t.Context(), "t1", TunnelRoute{Hostname: "again.example.com", Service: "http://app:8080"}))
	require.NoError(t, tunnel.RouteTunnelHostname(t.Context(), "t1", TunnelRoute{Hostname: "*.dev.example.com", Service: "http://old:80"}))
	calls := len(tunnel.routeCalls)

	tests := []struct {
		name     string
		in       CreateExposureInput
		want     error
		replaces string
	}{
		{"free", exposeOn("c-app", " App.example.com. "), nil, "*.example.com"},
		{"what an apply that stopped half way left", exposeOn("c-app", "again.example.com"), nil, "*.example.com"},
		{"under a route's wildcard", exposeOn("c-app", "x.dev.example.com"), nil, "*.example.com"},
		{"the zone's own name", exposeOn("c-app", "example.com"), nil, ""},
		{"in use here", exposeOn("c-app", "TAKEN.example.com"), apperrs.ErrConflict, ""},
		{"the instance's own", exposeOn("c-app", "deploy.example.com"), apperrs.ErrConflict, ""},
		{"routed to something else on the tunnel", exposeOn("c-app", "live.example.com"), apperrs.ErrConflict, ""},
		{"a record of someone's site", exposeOn("c-app", "site.example.com"), apperrs.ErrConflict, ""},
		{"outside its zone", exposeOn("c-app", "app.example.org"), apperrs.ErrInvalid, ""},
		{"no hostname", exposeOn("c-app", " "), apperrs.ErrInvalid, ""},
		{"a container that is gone", exposeOn("c-gone", "gone.example.com"), apperrs.ErrNotFound, ""},
	}
	ins := make([]CreateExposureInput, len(tests))
	for i, tt := range tests {
		ins[i] = tt.in
	}
	got, err := s.PreviewExposures(t.Context(), ins)
	require.NoError(t, err)
	require.Len(t, got, len(tests))
	for i, tt := range tests {
		require.ErrorIs(t, got[i].Refused, tt.want, tt.name)
		assert.False(t, got[i].Unread, tt.name)
		assert.Equal(t, tt.replaces, got[i].Replaces, tt.name)
		assert.Nil(t, got[i].Gateway, tt.name)
	}
	assert.Len(t, tunnel.routeCalls, calls, "a preview routes nothing")
	assert.Empty(t, repo.exposures)
}

func TestPreviewExposures_WhatTheProviderWillNotSayIsRefusedAsUnread(t *testing.T) {
	t.Parallel()
	down := errors.New("cloudflare: 503")
	for name, breakIt := range map[string]func(*Service, *fakeTunnelProvider){
		"the tunnel's routes": func(_ *Service, p *fakeTunnelProvider) { p.listErr = down },
		"the zone's records":  func(s *Service, _ *fakeTunnelProvider) { s.provider.(*fakeProvider).listErr = down },
	} {
		s, _, tunnel, _, _ := newExposureFixture(t)
		breakIt(s, tunnel)
		got, err := s.PreviewExposures(t.Context(), []CreateExposureInput{exposeOn("c-app", "app.example.com"), exposeOn("c-api", "deploy.example.com")})
		require.NoError(t, err, name)
		require.ErrorIs(t, got[0].Refused, apperrs.ErrConflict, name)
		assert.True(t, got[0].Unread, name)
		assert.NotContains(t, got[0].Refused.Error(), "503", name)
		assert.False(t, got[1].Unread, "refused whatever the provider says")

		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err = s.PreviewExposures(ctx, []CreateExposureInput{exposeOn("c-app", "app.example.com")})
		require.ErrorIs(t, err, context.Canceled, "a caller who left is told nothing about the hostname")
	}
}

func TestPreviewExposures_NamesTheGatewayItWouldDeployOnce(t *testing.T) {
	t.Parallel()
	for _, trials := range []bool{false, true} {
		s, repo, _, _, _ := newExposureFixture(t)
		repo.trialsOn = trials
		got, err := s.PreviewExposures(t.Context(), []CreateExposureInput{
			exposeOn("c-other", "one.example.com"), exposeOn("c-other", "two.example.com"), exposeOn("c-app", "app.example.com"),
		})
		require.NoError(t, err)
		for _, p := range got {
			require.NoError(t, p.Refused)
		}
		require.NotNil(t, got[0].Gateway)
		assert.Equal(t, "cloudflared-prod", got[0].Gateway.Name)
		assert.Equal(t, "host2", got[0].Gateway.Target)
		assert.Nil(t, got[1].Gateway, "the second lands on the first's")
		assert.Equal(t, trials, got[1].Waits, "and waits for it while it is on trial")
		assert.False(t, got[2].Waits, "another machine's gateway is there already")
		assert.Len(t, repo.gateways, 1, "a preview deploys nothing")
	}
}

func TestPreviewExposures_AGatewayOnTrialTakesNoOther(t *testing.T) {
	t.Parallel()
	s, repo, _, _, g := newExposureFixture(t)
	s.repo = usedHostnames{fakeRepo: repo, closed: []string{g.ID}}
	got, err := s.PreviewExposures(t.Context(), []CreateExposureInput{exposeOn("c-app", "app.example.com")})
	require.NoError(t, err)
	require.ErrorIs(t, got[0].Refused, apperrs.ErrConflict, "a second gateway can't have the first one's network")
}

func TestPreviewExposures_UsesTheTunnelsRunningAgent(t *testing.T) {
	t.Parallel()
	s, repo, _, _, _ := newAgentOnlyFixture(t)
	got, err := s.PreviewExposures(t.Context(), []CreateExposureInput{whoamiExposure})
	require.NoError(t, err)
	require.NoError(t, got[0].Refused)
	assert.Nil(t, got[0].Gateway, "nothing new is deployed")
	assert.Empty(t, repo.gateways)
}

func TestPreviewExposureOn_AContainerNotThereYet(t *testing.T) {
	t.Parallel()
	s, repo, _, _, _ := newExposureFixture(t)
	repo.gateways["g-proxy"] = &Gateway{ID: "g-proxy", Kind: GatewayProxy, DockerNetwork: "web", Machine: "host3", ServerAddress: "203.0.113.7"}
	s.provider.(*fakeProvider).records["z1"] = []Record{
		{Type: RecordA, Name: "same.example.com", Content: "203.0.113.7"}, {Type: RecordA, Name: "site.example.com", Content: "203.0.113.9"},
	}
	on := ExposureTarget{Name: "shop", Machine: "host3"}
	for hostname, want := range map[string]error{"same.example.com": nil, "new.example.com": nil, "site.example.com": apperrs.ErrConflict, "shop.example.org": apperrs.ErrInvalid} {
		in := exposeOn("", hostname)
		got, err := s.PreviewExposureOn(t.Context(), in, on)
		require.NoError(t, err)
		require.ErrorIs(t, got.Refused, want, hostname)
	}
}

func TestPreviewExposures_AFailureOfOursIsNoAnswer(t *testing.T) {
	t.Parallel()
	s, repo, _, containers, _ := newExposureFixture(t)
	in := exposeOn("c-app", "app.example.com")
	down := errors.New("disk I/O error")

	containers.err = down
	_, err := s.PreviewExposures(t.Context(), []CreateExposureInput{in})
	require.ErrorIs(t, err, down)
	containers.err = nil

	s.repo = usedHostnames{fakeRepo: repo, err: down}
	_, err = s.PreviewExposures(t.Context(), []CreateExposureInput{in})
	require.ErrorIs(t, err, down)
	_, err = s.PreviewExposureOn(t.Context(), in, ExposureTarget{Machine: "host1"})
	require.ErrorIs(t, err, down)

	s.repo = repo
	repo.gatewayErr = down
	_, err = s.PreviewExposureOn(t.Context(), in, ExposureTarget{Machine: "host1"})
	require.ErrorIs(t, err, down)
}

// noDNSWrite refuses changing DNS.
type noDNSWrite struct{ Gate }

func (noDNSWrite) RequireAnywhere(context.Context, permissions.Action) error {
	return apperrs.ErrForbidden
}

func TestPreviewExposures_TakesTheRightToChangeDNS(t *testing.T) {
	t.Parallel()
	s, _, _, _, _ := newExposureFixture(t)
	s.SetGate(noDNSWrite{})
	_, err := s.PreviewExposures(t.Context(), []CreateExposureInput{exposeOn("c-app", "app.example.com")})
	require.ErrorIs(t, err, apperrs.ErrForbidden)
}
