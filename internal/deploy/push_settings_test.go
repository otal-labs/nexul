package deploy

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// watchedStacks says when a push has read the copy it is about to refresh.
type watchedStacks struct {
	*fakeStackRepo
	read chan struct{}
}

func (w watchedStacks) GetBySlugAndMachine(ctx context.Context, slug, machine string) (*Stack, error) {
	stack, err := w.fakeStackRepo.GetBySlugAndMachine(ctx, slug, machine)
	select {
	case w.read <- struct{}{}:
	default:
	}
	return stack, err
}

func TestHandlePush_SomebodySavesTheCopyMeanwhile_KeepsTheirChange(t *testing.T) {
	t.Parallel()
	s, stacks, _ := newBranchTestService()
	base := validRunStack()
	base.BranchDeployRules = []BranchDeployRule{{Pattern: "feature/*", DockerNetwork: "app-net"}}
	require.NoError(t, stacks.Create(t.Context(), &base))
	push := func(sha string) error {
		return s.HandlePush(t.Context(), pushEvent(t, PushTrigger{Owner: "acme", Repo: "api", Branch: "feature/x", SHA: sha}))
	}
	require.NoError(t, push("sha1"))
	branch, err := stacks.GetBySlugAndMachine(t.Context(), "api-feature-x", base.Machine)
	require.NoError(t, err)

	watched := watchedStacks{stacks, make(chan struct{}, 1)}
	s.stacks = watched
	pushed := make(chan error, 1)
	_, err = s.ChangeStack(t.Context(), branch.ID, func(cur Stack) (Stack, error) {
		go func() { pushed <- push("sha2") }()
		<-watched.read
		cur.CrashTickets = true
		return cur, nil
	})
	require.NoError(t, err)
	require.NoError(t, <-pushed)

	now, err := stacks.GetByID(t.Context(), branch.ID)
	require.NoError(t, err)
	assert.True(t, now.CrashTickets)
}
