package dns

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// A hostname that has a record of its own is somebody's live site, and Cloudflare refuses a second one. A route left in the
// tunnel would be listed nowhere, and lead there the day the record is pointed at the tunnel.
func TestCreateExposure_ItsRecordRefused_LeavesTheTunnelAsItWas(t *testing.T) {
	t.Parallel()
	s, repo, tunnels, _, _ := newAgentOnlyFixture(t)
	dnsp := s.provider.(*fakeProvider)
	dnsp.createErr = apperrs.ErrConflict
	_, err := s.CreateExposure(t.Context(), whoamiExposure)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	routes, err := tunnels.ListTunnelHostnames(t.Context(), "t1")
	require.NoError(t, err)
	assert.Empty(t, routes)
	exps, err := repo.ListExposures(t.Context())
	require.NoError(t, err)
	assert.Empty(t, exps)
}

// The other way round, the record made for a route Cloudflare then refused goes, and one that was there before stays.
func TestCreateExposure_ItsRouteRefused_LeavesTheRecordsAsTheyWere(t *testing.T) {
	t.Parallel()
	for name, before := range map[string][]Record{
		"made for it":  nil,
		"there before": {{ID: "r0", ZoneID: "z1", Type: RecordCNAME, Name: "whoami.example.com", Content: "t1.cfargotunnel.com"}},
	} {
		t.Run(name, func(t *testing.T) {
			s, _, tunnels, _, _ := newAgentOnlyFixture(t)
			dnsp := s.provider.(*fakeProvider)
			dnsp.records["z1"] = before
			tunnels.routeErr = apperrs.Retryable(errBoom)
			_, err := s.CreateExposure(t.Context(), whoamiExposure)
			require.ErrorIs(t, err, errBoom)
			assert.ElementsMatch(t, before, dnsp.records["z1"])
			routes, err := tunnels.ListTunnelHostnames(t.Context(), "t1")
			require.NoError(t, err)
			assert.Empty(t, routes, "set all the same, with its answer lost")
		})
	}
}

// fullRepo can't save an exposure.
type fullRepo struct{ *fakeRepo }

func (fullRepo) SaveExposure(context.Context, Exposure, ...eventbus.OutboxEvent) error {
	return errBoom
}

func TestCreateExposure_NotSaved_LeavesTheTunnelAndTheRecordsAsTheyWere(t *testing.T) {
	t.Parallel()
	theirs := routeCall{TunnelID: "t1", Hostname: "whoami.example.com", Service: "http://theirs:3000"}
	for name, before := range map[string][]routeCall{"no route before": nil, "somebody's route before": {theirs}} {
		t.Run(name, func(t *testing.T) {
			s, repo, tunnels, _, _ := newAgentOnlyFixture(t)
			tunnels.routeCalls = before
			had, err := tunnels.ListTunnelHostnames(t.Context(), "t1")
			require.NoError(t, err)
			s.repo = fullRepo{repo}
			_, err = s.CreateExposure(t.Context(), whoamiExposure)
			require.ErrorIs(t, err, errBoom)
			has, err := tunnels.ListTunnelHostnames(t.Context(), "t1")
			require.NoError(t, err)
			assert.Equal(t, had, has)
			assert.Empty(t, s.provider.(*fakeProvider).records["z1"])
		})
	}
}
