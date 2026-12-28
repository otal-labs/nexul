package deploy

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

func railpackStack(b *RailpackBuild) Stack {
	return Stack{
		ProjectID: "proj-1", Name: "api", Machine: "small", Strategy: StrategyRun, DockerNetwork: "web",
		BuildSource: &BuildSource{RepoOwner: "acme", RepoName: "api", Branch: "main", Railpack: b},
	}
}

func newRailpackService(t *testing.T) (*Service, *fakeStackRepo, *fakeRepo) {
	t.Helper()
	stacks, repo, projects := newFakeStackRepo(), newFakeRepo(), newFakeProjects()
	projects.exists["proj-1"], projects.repos["proj-1"] = true, []string{"acme/api"}
	return newTestServiceWith(repo, stacks, newFakeContainerRepo(), projects), stacks, repo
}

func TestRailpackBuild_RefusesWhatABuildCannotBeGiven(t *testing.T) {
	t.Parallel()
	s, _, _ := newRailpackService(t)
	for want, b := range map[string]RailpackBuild{
		"the language must be one of":           {Language: "cobol"},
		"the start command must be one line":    {StartCommand: "node a.js\nRUN rm"},
		"the build command must be one line":    {BuildCommand: strings.Repeat("a", maxRailpackCommand+1)},
		"the port must be between":              {Port: 70000},
		`"A,src=/etc/shadow" is not a variable`: {Variables: []string{"A,src=/etc/shadow"}},
		"one of Railpack's own settings":        {Variables: []string{"RAILPACK_START_CMD"}},
	} {
		_, err := s.CreateStack(t.Context(), railpackStack(&b), nil)
		require.ErrorIs(t, err, apperrs.ErrInvalid)
		assert.ErrorContains(t, err, want)
	}
}

// TestUpdateStack_KeepsHowItBuildsUntilAFileTakesOver: a page opened before Nexul knew of Railpack saves the build source without
// it, and must not leave the stack with nothing to build.
func TestUpdateStack_KeepsHowItBuildsUntilAFileTakesOver(t *testing.T) {
	t.Parallel()
	s, _, _ := newRailpackService(t)
	stack, err := s.CreateStack(t.Context(), railpackStack(&RailpackBuild{StartCommand: " node a.js ", Variables: []string{"B", "A", "B"}}), nil)
	require.NoError(t, err)
	want := &RailpackBuild{StartCommand: "node a.js", Port: DefaultRailpackPort, Variables: []string{"A", "B"}}
	require.Equal(t, want, stack.BuildSource.Railpack)

	stack.BuildSource = &BuildSource{RepoOwner: "acme", RepoName: "api", Branch: "dev"}
	stack, err = s.UpdateStack(t.Context(), *stack)
	require.NoError(t, err)
	require.Equal(t, want, stack.BuildSource.Railpack)

	stack.BuildSource.Dockerfile = "Dockerfile"
	stack, err = s.UpdateStack(t.Context(), *stack)
	require.NoError(t, err)
	assert.Nil(t, stack.BuildSource.Railpack)
}

// A start command kept from the repository the stack built before would start the new one's code with it.
func TestKeepingRailpack_EndsWithWhatItWasFor(t *testing.T) {
	was := &BuildSource{RepoOwner: "acme", RepoName: "api", Railpack: &RailpackBuild{StartCommand: "node a.js"}}
	for name, tt := range map[string]struct {
		now      BuildSource
		strategy Strategy
		kept     bool
	}{
		"the same repository, written another way": {BuildSource{RepoOwner: "Acme", RepoName: "API"}, StrategyRun, true},
		"another repository":                       {BuildSource{RepoOwner: "acme", RepoName: "shop"}, StrategyRun, false},
		"a fork of it":                             {BuildSource{RepoOwner: "alice", RepoName: "api"}, StrategyRun, false},
		"a compose stack":                          {BuildSource{RepoOwner: "acme", RepoName: "api"}, StrategyCompose, false},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tt.kept, tt.now.keepingRailpack(was, tt.strategy).Railpack != nil)
		})
	}
}

// TestRailpack_ABranchCopyAndARollbackBuildTheSameWay: both go through the ordinary build deploy, which says how it builds.
func TestRailpack_ABranchCopyAndARollbackBuildTheSameWay(t *testing.T) {
	t.Parallel()
	s, stacks, _ := newBranchTestService()
	base := railpackStack(&RailpackBuild{StartCommand: "node a.js", Port: 4000})
	base.ID, base.Slug, base.Managed = "base", "api", true
	base.BranchDeployRules = []BranchDeployRule{{Pattern: "feature/*", DockerNetwork: "web"}}
	requireStack(t, stacks, base)
	require.NoError(t, s.HandlePush(t.Context(), pushEvent(t, PushTrigger{Owner: "acme", Repo: "api", Branch: "feature/x", SHA: "abc"})))
	copied, err := stacks.GetBySlugAndMachine(t.Context(), "api-feature-x", "small")
	require.NoError(t, err)
	assert.Equal(t, base.BuildSource.Railpack, copied.BuildSource.Railpack)

	ev := DeployRequest{StackID: "base", Ref: strings.Repeat("a", 40)}.toEvent(&Deploy{ID: "d"}, &base, "", nil)
	assert.Equal(t, "build", ev.Kind)
	assert.Equal(t, base.BuildSource.Railpack, ev.Railpack)
}

// TestStackFromCreate_ARailpackCandidate: passed on unchanged it stores no command, so what Railpack found is found anew each
// time, and only what an update sets is kept.
func TestStackFromCreate_ARailpackCandidate(t *testing.T) {
	t.Parallel()
	start := "node a.js"
	in := stackCreateIn{
		Candidate:   &candidateIn{Kind: "railpack", Services: []candidateServiceIn{{Name: "api", Ports: []int{3000}}}, Plan: map[string]any{"build_command": "npm run build"}},
		BuildSource: &buildSourceIn{RepoOwner: "acme", RepoName: "api"},
	}
	stack, declared, err := stackFromCreate(in)
	require.NoError(t, err)
	assert.Equal(t, StrategyRun, stack.Strategy)
	assert.Equal(t, &RailpackBuild{}, stack.BuildSource.Railpack)
	assert.Equal(t, []string{"3000"}, declared["api"].Ports)

	patched := patchStack(stack, stackUpdateIn{BuildSource: &buildSourcePatchIn{Railpack: &railpackIn{StartCommand: &start}}})
	assert.Equal(t, &RailpackBuild{StartCommand: start}, patched.BuildSource.Railpack)

	in.BuildSource = nil
	in.Name = "api"
	_, _, err = stackFromCreate(in)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
}
