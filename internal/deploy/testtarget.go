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
	// Reason is why a rule's address is not offered; empty with a URL, and when no rule names one.
	Reason string `json:"reason,omitempty"`
}

// ResolveTestTarget offers the first branch's preview, else a shared test environment, and never production, with the
// newest healthy deploy of its branch deployment. An address is offered only while that deployment holds it, since the
// same hostname may be the main stack's or another copy's. It reads stacks unchecked: the URL is part of the ticket,
// which its caller has already been allowed to test.
func (s *Service) ResolveTestTarget(ctx context.Context, projectID string, branches []BranchRef) (TestTarget, error) {
	stacks, err := s.stacks.ListByProject(ctx, projectID)
	if err != nil {
		return TestTarget{}, fmt.Errorf("resolve test target: %w", err)
	}
	var refused TestTarget
	for _, c := range targetCandidates(baseStacks(stacks), branches) {
		i := slices.IndexFunc(stacks, func(st *Stack) bool { return st.DerivedFrom == c.base.ID && st.Branch == c.Branch })
		held := false
		if i >= 0 {
			if held, err = s.holdsHostname(ctx, stacks[i], strings.TrimPrefix(c.URL, "https://")); err != nil {
				return TestTarget{}, fmt.Errorf("resolve test target: %w", err)
			}
		}
		if held {
			return s.withLiveDeploy(ctx, c.TestTarget, stacks[i].ID)
		}
		if refused.Reason != "" {
			continue
		}
		refused = TestTarget{Kind: c.Kind, Branch: c.Branch, Reason: c.Branch + " has no copy now; the next push to it makes one."}
		if i >= 0 {
			refused.Reason = fmt.Sprintf("%s does not lead to the copy of %s: another deployment has that hostname, or it could not be made.", strings.TrimPrefix(c.URL, "https://"), c.Branch)
		}
	}
	return refused, nil
}

func (s *Service) withLiveDeploy(ctx context.Context, target TestTarget, stackID string) (TestTarget, error) {
	d, err := s.repo.LastHealthy(ctx, stackID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return target, nil
	}
	if err != nil {
		return TestTarget{}, fmt.Errorf("resolve test target: %w", err)
	}
	target.DeployID, target.Commit = d.ID, d.Commit
	return target, nil
}

// holdsHostname reports whether hostname leads to a service of stack that runs, not to a placeholder left behind.
func (s *Service) holdsHostname(ctx context.Context, stack *Stack, hostname string) (bool, error) {
	route, err := s.ownRoute(ctx, stack, hostname)
	return route != nil, err
}

// targetCandidate is an address a rule of base names for a branch.
type targetCandidate struct {
	TestTarget
	base *Stack
}

// targetCandidates lists the previews the branches' rules name, else the shared environments; a branch with a preview of
// its own is never sent to a shared environment, which lacks its changes.
func targetCandidates(stacks []*Stack, branches []BranchRef) []targetCandidate {
	var out []targetCandidate
	for _, b := range branches {
		out = append(out, previewCandidates(stacks, b)...)
	}
	if len(out) > 0 {
		return out
	}
	for _, stack := range stacks {
		for _, rule := range stack.BranchDeployRules {
			if rule.IsWildcard() || !testable(stack, rule, rule.Pattern) {
				continue
			}
			out = append(out, targetCandidate{TestTarget{URL: ruleURL(rule, rule.Pattern), Kind: TestTargetShared, Branch: rule.Pattern}, stack})
		}
	}
	return out
}

func previewCandidates(stacks []*Stack, b BranchRef) []targetCandidate {
	var out []targetCandidate
	for _, stack := range stacks {
		bs := stack.BuildSource
		if bs == nil || !strings.EqualFold(bs.RepoOwner, b.Owner) || !strings.EqualFold(bs.RepoName, b.Repo) {
			continue
		}
		rule, ok := matchingRule(stack.BranchDeployRules, b.Branch)
		if !ok || !rule.IsWildcard() || !testable(stack, rule, b.Branch) {
			continue
		}
		out = append(out, targetCandidate{TestTarget{URL: ruleURL(rule, b.Branch), Kind: TestTargetPreview, Branch: b.Branch}, stack})
	}
	return out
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
