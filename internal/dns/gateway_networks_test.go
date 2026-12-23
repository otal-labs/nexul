package dns

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// Two deploys report at once and each read the gateway before the other joined it to its network. The one forgotten would
// be out of reach once the gateway's own container is replaced, which joins only what is recorded.
func TestJoinGatewayNetworks_TwoStacksAtOnce_KeepsBoth(t *testing.T) {
	s, repo, _, _, g := newExposureFixture(t)
	first, err := repo.GetGateway(t.Context(), g.ID)
	require.NoError(t, err)
	second, err := repo.GetGateway(t.Context(), g.ID)
	require.NoError(t, err)

	require.NoError(t, s.joinGatewayNetworks(t.Context(), first, &ExposureTarget{Networks: []string{"shop_default"}}))
	require.NoError(t, s.joinGatewayNetworks(t.Context(), second, &ExposureTarget{Networks: []string{"blog_default"}}))

	now, err := repo.GetGateway(t.Context(), g.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"net1", "shop_default", "blog_default"}, now.Networks)
}

func TestJoinGatewayNetworks_GatewayRemovedSinceItWasRead_StaysRemoved(t *testing.T) {
	s, repo, _, _, g := newExposureFixture(t)
	require.NoError(t, repo.DeleteGateway(t.Context(), g.ID))
	require.ErrorIs(t, s.joinGatewayNetworks(t.Context(), g, &ExposureTarget{Networks: []string{"shop_default"}}), apperrs.ErrNotFound)
	_, err := repo.GetGateway(t.Context(), g.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

// joiningProvisioner is a deploy of the gateway's stack that takes long enough for a site to be published meanwhile.
type joiningProvisioner struct {
	*fakeProvisioner
	during func()
}

func (p joiningProvisioner) Provision(ctx context.Context, in AgentSpec) (*AgentProvisioned, error) {
	p.during()
	return p.fakeProvisioner.Provision(ctx, in)
}

func TestProvisionInstanceProxy_ASitePublishedMeanwhile_KeepsItsNetwork(t *testing.T) {
	repo := newFakeRepo()
	repo.gateways["g1"] = &Gateway{ID: "g1", Kind: GatewayProxy, DockerNetwork: "nexul_default", Networks: []string{"nexul_default"}, Machine: "host1", ServiceID: "s-1", ServiceName: "traefik"}
	s := newInstanceProxyService(repo, &fakeProvisioner{})
	s.provisioner = joiningProvisioner{&fakeProvisioner{}, func() {
		g, err := repo.GetGateway(t.Context(), "g1")
		require.NoError(t, err)
		require.NoError(t, s.joinGatewayNetworks(t.Context(), g, &ExposureTarget{Networks: []string{"shop_default"}}))
	}}
	_, err := s.deployProxyGateway(t.Context(), InstanceProxyInput{Domain: testDomain})
	require.NoError(t, err)
	assert.Equal(t, []string{"nexul_default", "shop_default"}, repo.gateways["g1"].Networks)
}
