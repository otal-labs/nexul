package deploy

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// deployToGate holds Deploy to on the machines listed by id and answers every other machine as not found.
type deployToGate struct {
	allowGate
	deployable map[string]bool
}

func (g deployToGate) RequireMachine(_ context.Context, id string, _ permissions.Action) error {
	if g.deployable[id] {
		return nil
	}
	return fmt.Errorf("%w: machine %s", apperrs.ErrNotFound, id)
}

// TestImport_TakesDeployToOnTheMachineBeforeReadingIt: importing from a machine the caller can't deploy to is refused
// before the machine is discovered or a stack is written.
func TestImport_TakesDeployToOnTheMachineBeforeReadingIt(t *testing.T) {
	s, stacks, _ := newImportTestService([]DiscoveredContainer{{Name: "redis", Image: "redis:7", Status: "running"}})
	s.SetGate(deployToGate{deployable: map[string]bool{"m-1": true}})
	s.SetMachineLookup(fakeMachineLookup{names: map[string]string{"m-1": "prod", "m-2": "staging"}})

	_, err := s.Import(context.Background(), "m-2", ImportRequest{ProjectID: "proj-1", Standalone: []string{"redis"}})
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	_, err = stacks.GetBySlugAndMachine(context.Background(), "redis", "staging")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "nothing was imported")

	_, err = s.Import(context.Background(), "m-1", ImportRequest{ProjectID: "proj-1", Standalone: []string{"redis"}})
	require.NoError(t, err)
}

// TestDeployTargets_ListsOnlyTheMachinesTheCallerMayDeployTo: the picker's choices are the machines Deploy to answers yes
// for, and a machine the caller can't see is left out rather than failing the list.
func TestDeployTargets_ListsOnlyTheMachinesTheCallerMayDeployTo(t *testing.T) {
	s, _, _ := newImportTestService(nil)
	s.SetGate(deployToGate{deployable: map[string]bool{"m-1": true}})
	s.SetMachineLookup(fakeMachineLookup{names: map[string]string{"m-1": "prod", "m-2": "staging"}})

	got, err := s.DeployTargets(context.Background())

	require.NoError(t, err)
	assert.Equal(t, []MachineRef{{ID: "m-1", Name: "prod"}}, got)
}

// namedGate holds Deploy to on the machines listed by name.
type namedGate struct {
	allowGate
	deployable map[string]bool
}

func (g namedGate) RequireMachineNamed(_ context.Context, name string, _ permissions.Action) error {
	if g.deployable[name] {
		return nil
	}
	return fmt.Errorf("%w: Deploy to on %s", apperrs.ErrForbidden, name)
}

func (g namedGate) RequireMachineOfStack(ctx context.Context, name string, action permissions.Action) error {
	return g.RequireMachineNamed(ctx, name, action)
}

// TestBuildMachine_TakesDeployToOnItAsOnTheMachineTheStackRunsOn: a build runs the repository's commands there, so naming the
// machine, and deploying a stack that names it, both ask; keeping one someone else chose does not.
func TestBuildMachine_TakesDeployToOnItAsOnTheMachineTheStackRunsOn(t *testing.T) {
	stacks, repo := newFakeStackRepo(), newFakeRepo()
	projects := newFakeProjects()
	projects.exists["proj-1"], projects.repos["proj-1"] = true, []string{"acme/api"}
	s := newTestServiceWith(repo, stacks, newFakeContainerRepo(), projects)
	gate := namedGate{deployable: map[string]bool{"small": true}}
	s.SetGate(gate)
	in := Stack{
		ProjectID: "proj-1", Name: "api", Machine: "small", BuildMachine: "big", Strategy: StrategyRun, DockerNetwork: "web",
		BuildSource: &BuildSource{RepoOwner: "acme", RepoName: "api", Dockerfile: "Dockerfile"},
	}
	_, err := s.CreateStack(t.Context(), in, nil)
	require.ErrorIs(t, err, apperrs.ErrForbidden)

	in.BuildMachine = " small "
	stack, err := s.CreateStack(t.Context(), in, nil)
	require.NoError(t, err)
	assert.Empty(t, stack.BuildMachine, "the machine it runs on is no other machine")
	stack.BuildMachine = "big"
	_, err = s.UpdateStack(t.Context(), *stack)
	require.ErrorIs(t, err, apperrs.ErrForbidden)

	gate.deployable["big"] = true
	stack, err = s.UpdateStack(t.Context(), *stack)
	require.NoError(t, err)
	delete(gate.deployable, "big")
	stack.Name = "api two"
	_, err = s.UpdateStack(t.Context(), *stack)
	require.NoError(t, err)
	_, err = s.Deploy(t.Context(), DeployRequest{StackID: stack.ID, Ref: "main"})
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	_, err = s.Deploy(t.Context(), DeployRequest{StackID: stack.ID, Image: "api:1"})
	require.NoError(t, err, "an image that is there already is built nowhere")

	stack.BuildSource = nil
	_, err = s.UpdateStack(t.Context(), *stack)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
}

func TestBuildMachine_ABranchCopyBuildsWhereItsStackDoes(t *testing.T) {
	s, stacks, _ := newBranchTestService()
	base := Stack{
		ID: "base", ProjectID: "proj-1", Name: "api", Slug: "api", Machine: "small", BuildMachine: "big", Strategy: StrategyRun, DockerNetwork: "web", Managed: true,
		BuildSource:       &BuildSource{RepoOwner: "acme", RepoName: "api", Dockerfile: "Dockerfile"},
		BranchDeployRules: []BranchDeployRule{{Pattern: "feature/*", DockerNetwork: "web"}},
	}
	requireStack(t, stacks, base)
	require.NoError(t, s.HandlePush(t.Context(), pushEvent(t, PushTrigger{Owner: "acme", Repo: "api", Branch: "feature/x", SHA: "abc"})))
	copied, err := stacks.GetBySlugAndMachine(t.Context(), "api-feature-x", "small")
	require.NoError(t, err)
	assert.Equal(t, "big", copied.BuildMachine)
}
