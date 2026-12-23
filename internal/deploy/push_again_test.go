package deploy

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// refusingExposures is a DNS provider that is away for the first tries.
type refusingExposures struct {
	*fakeExposureManager
	refuse int
}

func (r *refusingExposures) EnsureExposures(ctx context.Context, stack *Stack, network string, want []HostnameRoute) error {
	if r.refuse > 0 {
		r.refuse--
		return errors.New("the provider did not answer")
	}
	return r.fakeExposureManager.EnsureExposures(ctx, stack, network, want)
}

// The bus delivers a push again until its hostname is there, which can take longer than its deploy.
func TestHandlePush_DeliveredAgainAfterItsDeployEnded_DeploysOnce(t *testing.T) {
	t.Parallel()
	s, stacks, deploys := newBranchTestService()
	exposures := &refusingExposures{newFakeExposureManager(), 1}
	s.SetExposureManager(exposures)
	base := validRunStack()
	base.BranchDeployRules = []BranchDeployRule{{Pattern: "main", DockerNetwork: "app-net", HostnameTemplate: "app.example.com", Port: 8080}}
	require.NoError(t, stacks.Create(t.Context(), &base))
	require.NoError(t, s.services.Upsert(t.Context(), &Container{ID: "c-api", StackID: base.ID, Name: "api"}))
	push := pushEvent(t, PushTrigger{Owner: "acme", Repo: "api", Branch: "main", SHA: "sha1"})
	push.Timestamp = s.now().Add(300 * time.Millisecond)
	made := func() []*Deploy {
		ds, err := deploys.ListByStackID(t.Context(), base.ID)
		require.NoError(t, err)
		return ds
	}
	require.Error(t, s.HandlePush(t.Context(), push))
	require.Len(t, made(), 1)
	require.NoError(t, deploys.UpdateStatus(t.Context(), made()[0].ID, StatusHealthy))

	require.NoError(t, s.HandlePush(t.Context(), push))
	assert.Len(t, made(), 1, "the same push")
	assert.Equal(t, 1, exposures.ensureCalls, "and its hostname is there now")

	push.Timestamp = push.Timestamp.Add(time.Hour)
	require.NoError(t, s.HandlePush(t.Context(), push))
	assert.Len(t, made(), 2, "somebody had the host send it again")
}

// Two pushes can be published in the second the first of them is deployed, while the DNS provider holds that one up.
func TestHandlePush_ForcedBackToAnEarlierCommitAtOnce_EndsOnThatCommit(t *testing.T) {
	t.Parallel()
	for name, firstEnds := range map[string]bool{"the one between waits": false, "the one between is deployed": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, stacks, deploys := newBranchTestService()
			now := s.now()
			s.now = func() time.Time { now = now.Add(time.Millisecond); return now }
			base := validRunStack()
			base.BranchDeployRules = []BranchDeployRule{{Pattern: "main", DockerNetwork: "app-net"}}
			require.NoError(t, stacks.Create(t.Context(), &base))
			published := now
			newest := func() *Deploy {
				d, err := s.newestDeploy(t.Context(), base.ID)
				require.NoError(t, err)
				return d
			}
			for _, p := range [][2]string{{"sha0", "sha1"}, {"sha1", "sha2"}, {"sha2", "sha1"}} {
				push := pushEvent(t, PushTrigger{Owner: "acme", Repo: "api", Branch: "main", Before: p[0], SHA: p[1]})
				push.Timestamp = published
				require.NoError(t, s.HandlePush(t.Context(), push))
				if firstEnds {
					require.NoError(t, deploys.UpdateStatus(t.Context(), newest().ID, StatusHealthy))
				}
			}
			assert.Equal(t, "sha1", newest().Ref)
			_, err := deploys.WaitingPush(t.Context(), base.ID)
			require.ErrorIs(t, err, apperrs.ErrNotFound, "nothing that would be deployed after it")
		})
	}
}
