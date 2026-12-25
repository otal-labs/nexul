package dns

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Back again, the hostname would be public although somebody took it away.
func TestReconcileExposures_DeletedWhileItIsRouted_StaysDeleted(t *testing.T) {
	t.Parallel()
	s, repo, tunnels, _, _ := newAgentOnlyFixture(t)
	e, err := s.CreateExposure(t.Context(), whoamiExposure)
	require.NoError(t, err)
	deleted := make(chan error, 1)
	s.tunnel = tunnelsMeanwhile{tunnels, &meanwhile{func() { deleted <- errOf(s.DeleteExposure(t.Context(), e.ID)) }}}

	running := ExposureTarget{ContainerID: "c-whoami", Name: "whoami-app-1", StackID: "s-whoami", Machine: "host1", Networks: []string{"whoami-app_default"}}
	require.NoError(t, errOf(s.ReconcileExposures(t.Context(), []ExposureTarget{running})))
	require.NoError(t, <-deleted)

	exps, err := repo.ListExposures(t.Context())
	require.NoError(t, err)
	assert.Empty(t, exps)
	tunnels.mu.Lock()
	defer tunnels.mu.Unlock()
	assert.Len(t, tunnels.removeCalls, 1)
}
