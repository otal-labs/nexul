package deploy

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

func TestService_HolderOf_SaysWhetherTheStackHasDeployedAndWhatRuns(t *testing.T) {
	repo, stacks, containers := newFakeRepo(), newFakeStackRepo(), newFakeContainerRepo()
	stacks.containers = containers
	s := NewService(repo, stacks, containers, nil)
	_, err := s.HolderOf(t.Context(), "api", "host1")
	require.ErrorIs(t, err, apperrs.ErrNotFound)

	require.NoError(t, stacks.Create(t.Context(), &Stack{ID: "s-1", Slug: "api", Machine: "host1", Strategy: StrategyCompose}))
	require.NoError(t, containers.Create(t.Context(), &Container{ID: "c-1", StackID: "s-1", Name: "web", ContainerName: "api"}))
	require.NoError(t, containers.Create(t.Context(), &Container{ID: "c-2", StackID: "s-1", Name: "never-ran"}))
	now := time.Now()
	for i, tt := range []struct {
		status   Status
		deployed bool
	}{{StatusPending, false}, {StatusFailed, true}, {StatusRunning, true}} {
		id := string(rune('a' + i))
		require.NoError(t, repo.Create(t.Context(), &Deploy{ID: id, StackID: "s-1", Status: tt.status, CreatedAt: now.Add(time.Duration(i) * time.Minute)}))
		h, err := s.HolderOf(t.Context(), "api", "host1")
		require.NoError(t, err)
		assert.Equal(t, id, h.LastDeploy)
		assert.Equal(t, tt.deployed, h.Deployed, tt.status)
		assert.Equal(t, StrategyCompose, h.Stack.Strategy)
		assert.Equal(t, []string{"api"}, h.Containers)
	}
}
