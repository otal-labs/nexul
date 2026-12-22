package deploy_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/storage"
)

// noReaders is a server no runner has connected to yet.
type noReaders struct{ managers []string }

func (n *noReaders) ManagersOn(context.Context, string) ([]string, error) { return n.managers, nil }

// waitingRig is a stack that main deploys in place, with sha1 being deployed and sha2 waiting behind it.
type waitingRig struct {
	store *storage.Store
	svc   *deploy.Service
	first *deploy.Deploy
}

func newWaitingRig(t *testing.T) *waitingRig {
	t.Helper()
	r := &waitingRig{store: openStore(t)}
	r.svc = newService(t, r.store)
	stack := seedStack(t, r.store)
	stack.BuildSource = &deploy.BuildSource{RepoOwner: "acme", RepoName: "api"}
	stack.BranchDeployRules = []deploy.BranchDeployRule{{Pattern: "main"}}
	stack.Env = map[string]string{"KEY": "op://vault/item/key"}
	require.NoError(t, r.store.Stacks.Update(t.Context(), stack))
	r.push(t, "sha1")
	r.push(t, "sha2")
	require.Equal(t, []string{"sha1"}, r.refs(t))
	r.first = r.newest(t)
	pending, err := r.store.Outbox.Unpublished(t.Context(), 100)
	require.NoError(t, err)
	for _, e := range pending {
		require.NoError(t, r.store.Outbox.MarkPublished(t.Context(), e.ID))
	}
	return r
}

func (r *waitingRig) push(t *testing.T, sha string) {
	t.Helper()
	require.NoError(t, r.svc.HandlePush(t.Context(), busEvent(t, "git.push", deploy.PushTrigger{Owner: "acme", Repo: "api", Branch: "main", SHA: sha})))
}

func (r *waitingRig) end(t *testing.T, d *deploy.Deploy, status deploy.Status) {
	t.Helper()
	require.NoError(t, r.svc.HandleStatusChanged(t.Context(), busEvent(t, "deploy.status_changed", deploy.DeployStatusChangedEvent{ID: d.ID, Status: string(status)})))
}

func (r *waitingRig) newest(t *testing.T) *deploy.Deploy {
	t.Helper()
	d, err := r.store.Deploys.ListRecentByStackID(t.Context(), "svc-1", 1)
	require.NoError(t, err)
	return d[0]
}

// refs are what the stack's deploys were of, newest first.
func (r *waitingRig) refs(t *testing.T) (refs []string) {
	t.Helper()
	all, err := r.store.Deploys.ListRecentByStackID(t.Context(), "svc-1", 10)
	require.NoError(t, err)
	for _, d := range all {
		refs = append(refs, d.Ref)
	}
	return refs
}

func (r *waitingRig) waiting(t *testing.T) []string {
	t.Helper()
	stacks, err := r.store.Deploys.StacksWithWaitingPush(t.Context())
	require.NoError(t, err)
	return stacks
}

func TestWaitingPush_AServerRestartKeepsIt(t *testing.T) {
	r := newWaitingRig(t)
	r.svc = newService(t, r.store)
	readers := &noReaders{}
	r.svc.SetSecretReaders(readers)

	require.NoError(t, r.svc.RecoverAfterRestart(t.Context()))
	d, err := r.store.Deploys.GetByID(t.Context(), r.first.ID)
	require.NoError(t, err)
	assert.Equal(t, deploy.StatusFailed, d.Status, "the deploy under way was lost with the server")
	assert.Equal(t, []string{"sha1"}, r.refs(t), "no runner has come back that reads the stack's secrets")

	readers.managers = []string{"op"}
	require.NoError(t, r.svc.DeployWaitingPushes(t.Context()))
	assert.Equal(t, []string{"sha2", "sha1"}, r.refs(t))
	assert.Equal(t, "push:acme/api@main", r.newest(t).RuleName)
	assert.Empty(t, r.waiting(t))
	r.end(t, r.newest(t), deploy.StatusFailed)
	require.NoError(t, r.svc.RecoverAfterRestart(t.Context()))
	assert.Len(t, r.refs(t), 2, "it is not deployed twice")
}

func TestWaitingPush_ADeployAPersonStartedMeanwhile(t *testing.T) {
	for name, tc := range map[string]struct {
		ref  string
		end  deploy.Status
		want []string
	}{
		"went well, so theirs stays":            {"sha3", deploy.StatusHealthy, []string{"sha3", "sha1"}},
		"failed, so the push is deployed":       {"sha3", deploy.StatusFailed, []string{"sha2", "sha3", "sha1"}},
		"was of the push, so nothing waits now": {"sha2", deploy.StatusFailed, []string{"sha2", "sha1"}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newWaitingRig(t)
			// The end of the first deploy has landed, and its event has not come here yet.
			require.NoError(t, r.store.Deploys.UpdateStatus(t.Context(), r.first.ID, deploy.StatusHealthy))
			theirs, err := r.svc.Deploy(t.Context(), deploy.DeployRequest{StackID: "svc-1", Ref: tc.ref})
			require.NoError(t, err)
			r.end(t, r.first, deploy.StatusHealthy)
			r.end(t, theirs, tc.end)
			assert.Equal(t, tc.want, r.refs(t))
			assert.Empty(t, r.waiting(t))
		})
	}
}

func TestWaitingPush_GoesWithItsStackAndItsBranch(t *testing.T) {
	r := newWaitingRig(t)
	gone := func(branch string) {
		require.NoError(t, r.svc.HandleBranchDeleted(t.Context(), busEvent(t, "git.branch_deleted", deploy.BranchDeletedTrigger{Owner: "acme", Repo: "api", Branch: branch})))
	}
	gone("other")
	assert.Equal(t, []string{"svc-1"}, r.waiting(t))
	gone("main")
	assert.Empty(t, r.waiting(t))

	r.push(t, "sha3")
	require.Equal(t, []string{"svc-1"}, r.waiting(t))
	require.NoError(t, r.svc.DeleteStack(t.Context(), "svc-1"))
	assert.Empty(t, r.waiting(t))
}

// TestWaitingPush_EndsWithItsRule: a save that leaves no rule for the branch in place ends the wait at once, and any other
// save leaves it.
func TestWaitingPush_EndsWithItsRule(t *testing.T) {
	inPlace := []deploy.BranchDeployRule{{Pattern: "main", DockerNetwork: "web"}}
	for name, tc := range map[string]struct {
		change func(*deploy.Stack)
		stays  bool
	}{
		"deleted":                   {func(s *deploy.Stack) { s.BranchDeployRules = nil }, false},
		"for another branch now":    {func(s *deploy.Stack) { s.BranchDeployRules[0].Pattern = "release" }, false},
		"makes a copy now":          {func(s *deploy.Stack) { s.BranchDeployRules[0].NameSuffix = "main" }, false},
		"of another repository now": {func(s *deploy.Stack) { s.BuildSource = &deploy.BuildSource{RepoOwner: "acme", RepoName: "web"} }, false},
		"one more beside it": {func(s *deploy.Stack) {
			s.BranchDeployRules = append(s.BranchDeployRules, deploy.BranchDeployRule{Pattern: "next", DockerNetwork: "web"})
		}, true},
		"untouched, another variable": {func(s *deploy.Stack) { s.Env["MODE"] = "production" }, true},
	} {
		t.Run(name, func(t *testing.T) {
			r := newWaitingRig(t)
			stack, err := r.store.Stacks.GetByID(t.Context(), "svc-1")
			require.NoError(t, err)
			stack.BranchDeployRules = slices.Clone(inPlace)
			require.NoError(t, r.store.Stacks.Update(t.Context(), stack))
			tc.change(stack)
			_, err = r.svc.UpdateStack(t.Context(), *stack)
			require.NoError(t, err)
			assert.Equal(t, tc.stays, len(r.waiting(t)) == 1)
			assert.Equal(t, !tc.stays, slices.Contains(r.topics(t), deploy.TopicWaitingPushChanged), "an open page is told")
			r.end(t, r.first, deploy.StatusHealthy)
			assert.Equal(t, tc.stays, r.refs(t)[0] == "sha2")
		})
	}
}

// TestWaitingPush_OfAnotherGitHostAndABranchWithAnAt: both hold an @, and are read back and matched with their rule.
func TestWaitingPush_OfAnotherGitHostAndABranchWithAnAt(t *testing.T) {
	r := newWaitingRig(t)
	stack, err := r.store.Stacks.GetByID(t.Context(), "svc-1")
	require.NoError(t, err)
	const owner, branch = "acme@git.example.com", "release/v2@next"
	stack.BuildSource = &deploy.BuildSource{RepoOwner: owner, RepoName: "app"}
	stack.BranchDeployRules = []deploy.BranchDeployRule{{Pattern: branch, DockerNetwork: "web"}}
	require.NoError(t, r.store.Stacks.Update(t.Context(), stack))
	require.NoError(t, r.svc.HandlePush(t.Context(), busEvent(t, "git.push", deploy.PushTrigger{Owner: owner, Repo: "app", Branch: branch, SHA: "sha5"})))
	page, err := r.svc.PageStackDeploys(t.Context(), "svc-1", "", paging.Window{Limit: 1})
	require.NoError(t, err)
	require.NotNil(t, page.WaitingPush)
	assert.Equal(t, []string{"sha5", branch}, []string{page.WaitingPush.Commit, page.WaitingPush.Branch})
	r.end(t, r.first, deploy.StatusHealthy)
	assert.Equal(t, "sha5", r.refs(t)[0], "its rule still wants it")
}

// TestWaitingPush_OfACopyEndsWithItsBasesRule, and one nobody saved for: its rule went while the server was down.
func TestWaitingPush_OfACopyEndsWithItsBasesRule(t *testing.T) {
	r := newWaitingRig(t)
	base, err := r.store.Stacks.GetByID(t.Context(), "svc-1")
	require.NoError(t, err)
	base.BranchDeployRules = []deploy.BranchDeployRule{{Pattern: "feature/*", DockerNetwork: "web"}}
	require.NoError(t, r.store.Stacks.Update(t.Context(), base))
	for _, sha := range []string{"sha7", "sha8"} {
		require.NoError(t, r.svc.HandlePush(t.Context(), busEvent(t, "git.push", deploy.PushTrigger{Owner: "acme", Repo: "api", Branch: "feature/x", SHA: sha})))
	}
	require.Len(t, r.waiting(t), 2)
	base.BranchDeployRules = nil
	_, err = r.svc.UpdateStack(t.Context(), *base)
	require.NoError(t, err)
	assert.Empty(t, r.waiting(t), "the copy's and the base's own")

	r = newWaitingRig(t)
	base, err = r.store.Stacks.GetByID(t.Context(), "svc-1")
	require.NoError(t, err)
	base.BranchDeployRules = nil
	require.NoError(t, r.store.Stacks.Update(t.Context(), base))
	r.end(t, r.first, deploy.StatusHealthy)
	assert.Equal(t, []string{"sha1"}, r.refs(t))
	assert.Empty(t, r.waiting(t))
}

// TestWaitingPush_IsReadWithWhatItWaitsFor follows one push from behind a deploy, over a missing runner, to its own deploy.
func TestWaitingPush_IsReadWithWhatItWaitsFor(t *testing.T) {
	r := newWaitingRig(t)
	readers := &noReaders{}
	r.svc.SetSecretReaders(readers)
	read := func() *deploy.WaitingPushView {
		t.Helper()
		page, err := r.svc.PageStackDeploys(t.Context(), "svc-1", "", paging.Window{Limit: 1})
		require.NoError(t, err)
		return page.WaitingPush
	}
	got := read()
	require.NotNil(t, got)
	assert.Equal(t, []string{"sha2", "main", "deploy", r.first.ID, ""}, []string{got.Commit, got.Branch, got.WaitsFor, got.DeployID, got.Manager})
	assert.False(t, got.Since.IsZero())

	r.end(t, r.first, deploy.StatusHealthy)
	got = read()
	require.NotNil(t, got)
	assert.Equal(t, []string{"runner", "", "1Password"}, []string{got.WaitsFor, got.DeployID, got.Manager})

	readers.managers = []string{"op"}
	require.NoError(t, r.svc.DeployWaitingPushes(t.Context()))
	assert.Nil(t, read())
	assert.Contains(t, r.topics(t), deploy.TopicWaitingPushChanged, "its deploy ends the wait, and an open page is told")
}

// topics are what is still to be published since the rig was made.
func (r *waitingRig) topics(t *testing.T) (topics []string) {
	t.Helper()
	pending, err := r.store.Outbox.Unpublished(t.Context(), 100)
	require.NoError(t, err)
	for _, e := range pending {
		topics = append(topics, e.Topic)
	}
	return topics
}

// TestWaitingPush_IsForgottenOnceItsCommitIsTakenBack: main was reset to sha1, which is still being deployed.
func TestWaitingPush_IsForgottenOnceItsCommitIsTakenBack(t *testing.T) {
	r := newWaitingRig(t)
	push := func(before string) {
		require.NoError(t, r.svc.HandlePush(t.Context(), busEvent(t, "git.push", map[string]string{
			"owner": "acme", "repo": "api", "branch": "main", "sha": "sha1", "before": before,
		})))
	}
	push("sha0")
	assert.Equal(t, []string{"svc-1"}, r.waiting(t), "the first push, delivered again, takes nothing back")
	push("sha2")
	r.end(t, r.first, deploy.StatusHealthy)
	assert.Equal(t, []string{"sha1"}, r.refs(t))
	assert.Empty(t, r.waiting(t))
}

func TestWaitingPush_ANewerOneReplacesItWhileNoRunnerReadsTheSecrets(t *testing.T) {
	r := newWaitingRig(t)
	readers := &noReaders{}
	r.svc.SetSecretReaders(readers)
	r.end(t, r.first, deploy.StatusHealthy)
	require.Equal(t, []string{"sha1"}, r.refs(t))
	r.push(t, "sha3")

	readers.managers = []string{"op"}
	require.NoError(t, r.svc.DeployWaitingPushes(t.Context()))
	assert.Equal(t, []string{"sha3", "sha1"}, r.refs(t))
}

// TestWaitingPush_OfAnArchivedWorkspaceIsShownAndNotDeployed: what happened to its branch meanwhile was not heard.
func TestWaitingPush_OfAnArchivedWorkspaceIsShownAndNotDeployed(t *testing.T) {
	r := newWaitingRig(t)
	now := time.Now()
	archive := func(at *time.Time) {
		require.NoError(t, r.store.Workspaces.SetArchived(t.Context(), "workspace-default", at, now))
	}
	archive(&now)
	require.NoError(t, r.store.Deploys.SetCommit(t.Context(), r.first.ID, strings.Repeat("1", 40)))
	r.end(t, r.first, deploy.StatusHealthy)
	require.NoError(t, r.svc.DeployWaitingPushes(t.Context()))
	assert.Equal(t, []string{"sha1"}, r.refs(t), "nothing starts in an archived workspace")

	archive(nil)
	require.NoError(t, r.svc.DeployWaitingPushes(t.Context()))
	require.Equal(t, []string{"sha2", "sha1"}, r.refs(t))
	missed := r.newest(t)
	assert.Equal(t, deploy.StatusFailed, missed.Status)
	lines, err := r.svc.Log(t.Context(), missed.ID, 0)
	require.NoError(t, err)
	require.Len(t, lines, 1)
	assert.Contains(t, lines[0].Text, "waiting when the workspace was archived")
	pending, err := r.store.Outbox.Unpublished(t.Context(), 100)
	require.NoError(t, err)
	for _, e := range pending {
		assert.NotEqual(t, deploy.TopicDeployRequested, e.Topic, "no runner is asked")
	}
	assert.Empty(t, r.waiting(t))
	page, err := r.svc.PageStackDeploys(t.Context(), "svc-1", "", paging.Window{Limit: 1})
	require.NoError(t, err)
	assert.Nil(t, page.RollbackTo, "sha1 is still the version that runs, and there is none before it")
	again, err := r.svc.Retry(t.Context(), missed.ID, "alice")
	require.NoError(t, err)
	assert.Equal(t, "sha2", again.Ref, "a person can still have it")
}

func TestWaitingPush_AfterARestoreANewPushIsDeployed(t *testing.T) {
	r := newWaitingRig(t)
	now := time.Now()
	require.NoError(t, r.store.Workspaces.SetArchived(t.Context(), "workspace-default", &now, now))
	require.NoError(t, r.store.Workspaces.SetArchived(t.Context(), "workspace-default", nil, now))
	require.NoError(t, r.svc.DeployWaitingPushes(t.Context()))
	assert.Equal(t, []string{"sha1"}, r.refs(t), "the deploy from before is still under way")
	r.push(t, "sha3")
	r.end(t, r.first, deploy.StatusHealthy)
	assert.Equal(t, []string{"sha3", "sha1"}, r.refs(t))
	assert.Equal(t, deploy.StatusPending, r.newest(t).Status)
}
