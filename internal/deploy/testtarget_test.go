package deploy

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTargetStack(rules ...BranchDeployRule) *Stack {
	return &Stack{
		ID: "s1", ProjectID: "p1", Name: "web", Slug: "web", Strategy: StrategyRun, DockerNetwork: "prod_net",
		BuildSource:       &BuildSource{RepoOwner: "acme", RepoName: "app", Branch: "main", Dockerfile: "Dockerfile"},
		BranchDeployRules: rules,
	}
}

// firstCandidate is the address the rules put first, before asking whether the copy holds it.
func firstCandidate(stacks []*Stack, branches []BranchRef) TestTarget {
	for _, c := range targetCandidates(stacks, branches) {
		return c.TestTarget
	}
	return TestTarget{}
}

func TestTestTarget(t *testing.T) {
	prod := BranchDeployRule{Pattern: "main", DockerNetwork: "prod_net", HostnameTemplate: "app.example.com", Port: 80}
	preview := BranchDeployRule{Pattern: "feature/*", DockerNetwork: "qa_net", HostnameTemplate: "{branch}.example.com", Port: 80}
	previewOnProd := BranchDeployRule{Pattern: "feature/*", DockerNetwork: "prod_net", HostnameTemplate: "{branch}.example.com", Port: 80}
	previewOverridden := BranchDeployRule{Pattern: "feature/*", DockerNetwork: "prod_net", HostnameTemplate: "{branch}.example.com", Port: 80, Overrides: map[string]string{"DATABASE_URL": "qa"}}
	previewNoHost := BranchDeployRule{Pattern: "feature/*", DockerNetwork: "qa_net"}
	shared := BranchDeployRule{Pattern: "dev", DockerNetwork: "qa_net", NameSuffix: "dev", HostnameTemplate: "qa.example.com", Port: 80}
	sharedOnProd := BranchDeployRule{Pattern: "staging", DockerNetwork: "prod_net", NameSuffix: "staging", HostnameTemplate: "staging.example.com", Port: 80}
	inPlace := BranchDeployRule{Pattern: "hotfix", DockerNetwork: "qa_net", HostnameTemplate: "hotfix.example.com", Port: 80}
	defaultClone := BranchDeployRule{Pattern: "main", DockerNetwork: "qa_net", NameSuffix: "copy", HostnameTemplate: "copy.example.com", Port: 80}
	feature := []BranchRef{{Owner: "Acme", Repo: "APP", Branch: "feature/dot.test"}}

	tests := []struct {
		name     string
		stack    *Stack
		branches []BranchRef
		want     TestTarget
	}{
		{"preview on its own network", newTargetStack(prod, preview), feature, TestTarget{URL: "https://dot-test.example.com", Kind: TestTargetPreview, Branch: "feature/dot.test"}},
		{"preview on production's network with overrides", newTargetStack(previewOverridden), feature, TestTarget{URL: "https://dot-test.example.com", Kind: TestTargetPreview, Branch: "feature/dot.test"}},
		{"preview sharing production's network falls back to shared", newTargetStack(previewOnProd, shared), feature, TestTarget{URL: "https://qa.example.com", Kind: TestTargetShared, Branch: "dev"}},
		{"preview without a hostname falls back to shared", newTargetStack(previewNoHost, shared), feature, TestTarget{URL: "https://qa.example.com", Kind: TestTargetShared, Branch: "dev"}},
		{"branch from another repository gets the shared environment", newTargetStack(preview, shared), []BranchRef{{Owner: "acme", Repo: "other", Branch: "feature/x"}}, TestTarget{URL: "https://qa.example.com", Kind: TestTargetShared, Branch: "dev"}},
		{"no linked branch gets the shared environment", newTargetStack(prod, shared), nil, TestTarget{URL: "https://qa.example.com", Kind: TestTargetShared, Branch: "dev"}},
		{"the default branch is never offered", newTargetStack(prod, preview), []BranchRef{{Owner: "acme", Repo: "app", Branch: "main"}}, TestTarget{}},
		{"a clone of the default branch is still production", newTargetStack(defaultClone), nil, TestTarget{}},
		{"shared rule on production's network is never offered", newTargetStack(prod, sharedOnProd), nil, TestTarget{}},
		{"an in-place rule redeploys production", newTargetStack(inPlace), []BranchRef{{Owner: "acme", Repo: "app", Branch: "hotfix"}}, TestTarget{}},
		{"no rules", newTargetStack(), feature, TestTarget{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := firstCandidate([]*Stack{tt.stack}, tt.branches)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestTestTarget_ComposeStackUsesItsProjectNetwork(t *testing.T) {
	stack := newTargetStack(BranchDeployRule{Pattern: "feature/*", DockerNetwork: "web_default", HostnameTemplate: "{branch}.example.com", Port: 80})
	stack.Strategy = StrategyCompose

	got := firstCandidate([]*Stack{stack}, []BranchRef{{Owner: "acme", Repo: "app", Branch: "feature/a"}})
	assert.Equal(t, TestTarget{}, got)
}

func TestTestTarget_ImageOnlyStackDefaultsToMain(t *testing.T) {
	stack := newTargetStack(BranchDeployRule{Pattern: "main", DockerNetwork: "qa_net", NameSuffix: "qa", HostnameTemplate: "qa.example.com", Port: 80})
	stack.BuildSource = nil

	got := firstCandidate([]*Stack{stack}, nil)
	assert.Equal(t, TestTarget{}, got)
}

// targetService knows one container per stack in hostnames, with that hostname routed to it.
func targetService(t *testing.T, deploys *fakeRepo, stacks *fakeStackRepo, hostnames map[string]string) *Service {
	t.Helper()
	containers, exposures := newFakeContainerRepo(), newFakeExposureManager()
	for stackID, hostname := range hostnames {
		require.NoError(t, containers.Create(t.Context(), &Container{ID: "c-" + stackID, StackID: stackID, Name: stackID}))
		exposures.exposures[stackID] = []HostnameRoute{{Hostname: hostname, ContainerID: "c-" + stackID, Port: 80}}
	}
	stacks.containers = containers
	s := NewService(deploys, stacks, containers, newFakeProjects())
	s.SetExposureManager(exposures)
	return s
}

func TestResolveTestTarget_SkipsBranchDeployments(t *testing.T) {
	stacks := newFakeStackRepo()
	base := newTargetStack(BranchDeployRule{Pattern: "feature/*", DockerNetwork: "qa_net", HostnameTemplate: "{branch}.example.com", Port: 80})
	require.NoError(t, stacks.Create(t.Context(), base))
	clone := newTargetStack(BranchDeployRule{Pattern: "dev", DockerNetwork: "qa_net", NameSuffix: "dev", HostnameTemplate: "clone.example.com", Port: 80})
	clone.ID, clone.DerivedFrom = "s2", "s1"
	require.NoError(t, stacks.Create(t.Context(), clone))
	require.NoError(t, stacks.Create(t.Context(), &Stack{ID: "s3", ProjectID: "p1", Name: "web-feature-a", DerivedFrom: "s1", Branch: "feature/a"}))
	s := targetService(t, newFakeRepo(), stacks, map[string]string{"s3": "a.example.com"})

	got, err := s.ResolveTestTarget(t.Context(), "p1", []BranchRef{{Owner: "acme", Repo: "app", Branch: "feature/a"}})

	require.NoError(t, err)
	assert.Equal(t, TestTarget{URL: "https://a.example.com", Kind: TestTargetPreview, Branch: "feature/a"}, got)
}

func TestResolveTestTarget_ListFails_ReturnsError(t *testing.T) {
	stacks := newFakeStackRepo()
	stacks.listErr = errors.New("disk gone")
	s := NewService(newFakeRepo(), stacks, newFakeContainerRepo(), newFakeProjects())

	_, err := s.ResolveTestTarget(t.Context(), "p1", nil)

	require.ErrorContains(t, err, "disk gone")
}

func TestResolveTestTarget_NamesTheBranchDeploymentsNewestHealthyDeploy(t *testing.T) {
	stacks := newFakeStackRepo()
	base := newTargetStack(BranchDeployRule{Pattern: "feature/*", DockerNetwork: "qa_net", HostnameTemplate: "{branch}.example.com", Port: 80})
	require.NoError(t, stacks.Create(t.Context(), base))
	for id, branch := range map[string]string{"clone-a": "feature/a", "clone-b": "feature/b"} {
		require.NoError(t, stacks.Create(t.Context(), &Stack{ID: id, ProjectID: "p1", Name: id, Slug: id, DerivedFrom: "s1", Branch: branch}))
	}
	deploys := newFakeRepo()
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	for i, d := range []*Deploy{
		{ID: "old", StackID: "clone-a", Status: StatusHealthy, Commit: "aaa111"},
		{ID: "live", StackID: "clone-a", Status: StatusHealthy, Commit: "bbb222"},
		{ID: "broken", StackID: "clone-a", Status: StatusFailed, Commit: "ccc333"},
		{ID: "rolling", StackID: "clone-a", Status: StatusRunning, Commit: "ddd444"},
		{ID: "other-branch", StackID: "clone-b", Status: StatusHealthy, Commit: "eee555"},
		{ID: "production", StackID: "s1", Status: StatusHealthy, Commit: "fff666"},
	} {
		d.CreatedAt = at.Add(time.Duration(i) * time.Minute)
		require.NoError(t, deploys.Create(t.Context(), d))
	}
	require.NoError(t, stacks.Create(t.Context(), &Stack{ID: "clone-new", ProjectID: "p1", Name: "clone-new", Slug: "clone-new", DerivedFrom: "s1", Branch: "feature/new"}))
	s := targetService(t, deploys, stacks, map[string]string{"clone-a": "a.example.com", "clone-new": "new.example.com"})

	got, err := s.ResolveTestTarget(t.Context(), "p1", []BranchRef{{Owner: "acme", Repo: "app", Branch: "feature/a"}})
	require.NoError(t, err)
	assert.Equal(t, TestTarget{URL: "https://a.example.com", Kind: TestTargetPreview, Branch: "feature/a", DeployID: "live", Commit: "bbb222"}, got)

	got, err = s.ResolveTestTarget(t.Context(), "p1", []BranchRef{{Owner: "acme", Repo: "app", Branch: "feature/new"}})
	require.NoError(t, err)
	assert.Equal(t, TestTarget{URL: "https://new.example.com", Kind: TestTargetPreview, Branch: "feature/new"}, got, "a preview with no healthy deploy yet names none")
}

// A copy can be up without the hostname its rule names: the main stack has it, or another stack's copy of the branch came
// first. The address then opens that one, so nobody may be sent there.
func TestResolveTestTarget_OffersOnlyAHostnameTheCopyHolds(t *testing.T) {
	rule := BranchDeployRule{Pattern: "feature/*", DockerNetwork: "qa_net", HostnameTemplate: "{branch}.example.com", Port: 80}
	for name, tt := range map[string]struct {
		holder string
		copies []string
		want   string
	}{
		"the copy":                              {holder: "copy-web", copies: []string{"web"}, want: "https://a.example.com"},
		"the main stack":                        {holder: "web", copies: []string{"web"}},
		"another branch's copy":                 {holder: "copy-other-branch", copies: []string{"web"}},
		"nobody, as the provider refused it":    {copies: []string{"web"}},
		"nobody, as no push made a copy":        {},
		"the second of two rules that want one": {holder: "copy-admin", copies: []string{"web", "admin"}, want: "https://a.example.com"},
	} {
		t.Run(name, func(t *testing.T) {
			stacks, deploys := newFakeStackRepo(), newFakeRepo()
			for _, id := range []string{"web", "admin"} {
				base := newTargetStack(rule)
				base.ID, base.Name, base.Slug = id, id, id
				require.NoError(t, stacks.Create(t.Context(), base))
			}
			for _, base := range tt.copies {
				id := "copy-" + base
				require.NoError(t, stacks.Create(t.Context(), &Stack{ID: id, ProjectID: "p1", Name: id, Slug: id, Strategy: StrategyRun, DerivedFrom: base, Branch: "feature/a"}))
				require.NoError(t, deploys.Create(t.Context(), &Deploy{ID: "d-" + base, StackID: id, Status: StatusHealthy}))
			}
			s := targetService(t, deploys, stacks, map[string]string{tt.holder: "a.example.com"})

			got, err := s.ResolveTestTarget(t.Context(), "p1", []BranchRef{{Owner: "acme", Repo: "app", Branch: "feature/a"}})

			require.NoError(t, err)
			assert.Equal(t, tt.want, got.URL)
			assert.Equal(t, tt.want == "", got.Reason != "", "no address says why")
			if tt.want == "" {
				assert.Empty(t, got.DeployID)
				return
			}
			assert.Equal(t, "d-"+strings.TrimPrefix(tt.holder, "copy-"), got.DeployID)
		})
	}
}
