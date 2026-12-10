package deploy

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// TestTargetKind says whether a tester lands on the branch's own preview or on an environment other work shares.
type TestTargetKind string

const (
	TestTargetPreview TestTargetKind = "preview"
	TestTargetShared  TestTargetKind = "shared"
)

// BranchRef is a repository branch whose work a tester is asked to check.
type BranchRef struct {
	Owner  string
	Repo   string
	Branch string
}

// TestTarget is where a tester checks a branch's work; an empty URL means no deployment is safe to test on. DeployID
// and Commit name the deploy it runs now, empty until its branch deployment has a healthy one.
type TestTarget struct {
	URL      string         `json:"url"`
	Kind     TestTargetKind `json:"kind,omitempty"`
	Branch   string         `json:"branch,omitempty"`
	DeployID string         `json:"deploy_id,omitempty"`
	Commit   string         `json:"commit,omitempty"`
}

// ResolveTestTarget offers the first branch's preview, else a shared test environment, and never production, with the
// newest healthy deploy of its branch deployment. It reads stacks unchecked: the URL is part of the ticket, which its
// caller has already been allowed to test.
func (s *Service) ResolveTestTarget(ctx context.Context, projectID string, branches []BranchRef) (TestTarget, error) {
	stacks, err := s.stacks.ListByProject(ctx, projectID)
	if err != nil {
		return TestTarget{}, fmt.Errorf("resolve test target: %w", err)
	}
	target, base := testTarget(baseStacks(stacks), branches)
	i := slices.IndexFunc(stacks, func(st *Stack) bool { return base != nil && st.DerivedFrom == base.ID && st.Branch == target.Branch })
	if i < 0 {
		return target, nil
	}
	d, err := s.repo.LastHealthy(ctx, stacks[i].ID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return target, nil
	}
	if err != nil {
		return TestTarget{}, fmt.Errorf("resolve test target: %w", err)
	}
	target.DeployID, target.Commit = d.ID, d.Commit
	return target, nil
}

// testTarget returns the target and the base stack whose rule offers it, nil when nothing is safe.
func testTarget(stacks []*Stack, branches []BranchRef) (TestTarget, *Stack) {
	for _, b := range branches {
		if target, stack := previewTarget(stacks, b); stack != nil {
			return target, stack
		}
	}
	for _, stack := range stacks {
		for _, rule := range stack.BranchDeployRules {
			if rule.IsWildcard() || !testable(stack, rule, rule.Pattern) {
				continue
			}
			return TestTarget{URL: ruleURL(rule, rule.Pattern), Kind: TestTargetShared, Branch: rule.Pattern}, stack
		}
	}
	return TestTarget{}, nil
}

func previewTarget(stacks []*Stack, b BranchRef) (TestTarget, *Stack) {
	for _, stack := range stacks {
		bs := stack.BuildSource
		if bs == nil || !strings.EqualFold(bs.RepoOwner, b.Owner) || !strings.EqualFold(bs.RepoName, b.Repo) {
			continue
		}
		rule, ok := matchingRule(stack.BranchDeployRules, b.Branch)
		if !ok || !rule.IsWildcard() || !testable(stack, rule, b.Branch) {
			continue
		}
		return TestTarget{URL: ruleURL(rule, b.Branch), Kind: TestTargetPreview, Branch: b.Branch}, stack
	}
	return TestTarget{}, nil
}

// testable refuses production: the default branch's deployment, the base redeployed in place, or its network with nothing overridden.
func testable(stack *Stack, rule BranchDeployRule, branch string) bool {
	if rule.HostnameTemplate == "" || !rule.DerivesClone() || branch == defaultBranch(stack) {
		return false
	}
	return rule.DockerNetwork != stack.DefaultNetwork() || len(rule.Overrides) > 0
}

// defaultBranch mirrors the project wizard's fallback when the build source names no branch.
func defaultBranch(stack *Stack) string {
	if stack.BuildSource != nil && stack.BuildSource.Branch != "" {
		return stack.BuildSource.Branch
	}
	return "main"
}

func ruleURL(rule BranchDeployRule, branch string) string {
	return "https://" + strings.ReplaceAll(rule.HostnameTemplate, "{branch}", rule.HostnameLabel(branch))
}
