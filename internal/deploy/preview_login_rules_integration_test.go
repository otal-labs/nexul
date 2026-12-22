package deploy_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/storage"
)

func loginRule(pattern string, login bool) deploy.BranchDeployRule {
	return deploy.BranchDeployRule{Pattern: pattern, DockerNetwork: "web", HostnameTemplate: "{branch}.example.com", Port: 80, RequireLogin: login}
}

// ruleRig is a sleepRig whose base's rules a person changes, and the machines whose gateways were told.
type ruleRig struct {
	*sleepRig
	synced []string
}

func newRuleRig(t *testing.T) *ruleRig {
	t.Helper()
	r := &ruleRig{sleepRig: newSleepRig(t)}
	r.on(r.svc)
	return r
}

func (r *ruleRig) on(svc *deploy.Service) {
	r.svc = svc
	svc.SetGate(allowGate{})
	svc.SetSleep(r.store.StackSleep, r.runner, func(_ context.Context, machine string) error {
		r.synced = append(r.synced, machine)
		return nil
	})
	svc.SetPreviewLogin(r.store.PreviewSessions, []byte("k"), func(context.Context) string { return "" })
}

func (r *ruleRig) save(ctx context.Context, t *testing.T, rules ...deploy.BranchDeployRule) error {
	t.Helper()
	base, err := r.store.Stacks.GetByID(t.Context(), "svc-1")
	require.NoError(t, err)
	base.BranchDeployRules = rules
	_, err = r.svc.UpdateStack(identity.WithActor(ctx, identity.Actor{ID: "alice", Session: true}), *base)
	return err
}

func (r *ruleRig) closed(t *testing.T, id string) bool {
	t.Helper()
	s, err := r.store.Stacks.GetByID(t.Context(), id)
	require.NoError(t, err)
	return s.RequireLogin
}

// TestPreviewLogin_OnlySwitchingOffTheRuleThatClosedACopyOpensIt: the copy is feature/x, and each case starts with it closed by
// feature/*.
func TestPreviewLogin_OnlySwitchingOffTheRuleThatClosedACopyOpensIt(t *testing.T) {
	type rules = []deploy.BranchDeployRule
	on, off, wider := loginRule("feature/*", true), loginRule("feature/*", false), loginRule("fea*", false)
	for name, tc := range map[string]struct {
		saves []rules
		open  bool
	}{
		"switched off":                              {[]rules{{off}}, true},
		"switched off beside another":               {[]rules{{on, wider}, {off, wider}}, true},
		"removed":                                   {[]rules{{}}, false},
		"removed beside a wider rule":               {[]rules{{on, wider}, {wider}}, false},
		"put after a wider rule":                    {[]rules{{on, wider}, {wider, on}}, false},
		"switched off once it no longer decides":    {[]rules{{wider, on}, {wider, off}}, false},
		"removed and added back":                    {[]rules{{}, {off}}, false},
		"renamed":                                   {[]rules{{wider}}, false},
		"the first of two alike removed":            {[]rules{{on, off}, {off}}, false},
		"another rule switched on and off after it": {[]rules{{wider}, {loginRule("fea*", true)}, {wider}}, true},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRuleRig(t)
			require.NoError(t, r.save(t.Context(), t, on))
			require.True(t, r.closed(t, "copy-1"))
			for _, s := range tc.saves {
				require.NoError(t, r.save(t.Context(), t, s...))
			}
			assert.Equal(t, tc.open, !r.closed(t, "copy-1"))
		})
	}
}

// TestPreviewLogin_OnlyAPersonOnTheirOwnDeviceSwitchesItOff: a token or an agent may switch it on.
func TestPreviewLogin_OnlyAPersonOnTheirOwnDeviceSwitchesItOff(t *testing.T) {
	r := newRuleRig(t)
	base, err := r.store.Stacks.GetByID(t.Context(), "svc-1")
	require.NoError(t, err)
	agent := identity.WithActor(t.Context(), identity.Actor{ID: "alice", Session: true, MCP: true})
	base.BranchDeployRules = []deploy.BranchDeployRule{loginRule("feature/*", true)}
	_, err = r.svc.UpdateStack(agent, *base)
	require.NoError(t, err)
	base.BranchDeployRules = []deploy.BranchDeployRule{loginRule("feature/*", false)}
	for _, a := range []identity.Actor{{ID: "alice", Session: true, MCP: true}, {ID: "alice"}} {
		_, err = r.svc.UpdateStack(identity.WithActor(t.Context(), a), *base)
		require.ErrorIs(t, err, apperrs.ErrForbidden)
	}
	assert.True(t, r.closed(t, "copy-1"))
	saved, err := r.store.Stacks.GetByID(t.Context(), "svc-1")
	require.NoError(t, err)
	assert.True(t, saved.BranchDeployRules[0].RequireLogin, "and the rule says so")
}

// TestPreviewLogin_EveryMachineWithAChangedCopyIsTold: a copy stays where it ran when its base moves.
func TestPreviewLogin_EveryMachineWithAChangedCopyIsTold(t *testing.T) {
	r := newRuleRig(t)
	base, err := r.store.Stacks.GetByID(t.Context(), "svc-1")
	require.NoError(t, err)
	base.Machine = "host2"
	require.NoError(t, r.store.Stacks.Update(t.Context(), base))
	r.synced = nil
	require.NoError(t, r.save(t.Context(), t, loginRule("feature/*", true)))
	assert.Contains(t, r.synced, copyMachine)
}

// racingStacks runs a change of someone else's right after a create, or right before an update.
type racingStacks struct {
	*storage.StacksRepo
	created, updating func()
}

func (r *racingStacks) CreateWith(ctx context.Context, s *deploy.Stack, containers []deploy.Container, evts ...eventbus.OutboxEvent) error {
	err := r.StacksRepo.CreateWith(ctx, s, containers, evts...)
	if r.created != nil {
		r.created()
	}
	return err
}

func (r *racingStacks) Update(ctx context.Context, s *deploy.Stack, evts ...eventbus.OutboxEvent) error {
	if r.updating != nil {
		r.updating()
	}
	return r.StacksRepo.Update(ctx, s, evts...)
}

func (r *ruleRig) push(t *testing.T, branch string) {
	t.Helper()
	require.NoError(t, r.svc.HandlePush(t.Context(), busEvent(t, "push", map[string]any{"owner": "acme", "repo": "api", "branch": branch, "sha": "abc"})))
}

func TestPreviewLogin_APushClosesACopyItsRuleAsksFor(t *testing.T) {
	setRule := func(t *testing.T, r *ruleRig, login bool) {
		base, err := r.store.Stacks.GetByID(t.Context(), "svc-1")
		require.NoError(t, err)
		rule := loginRule("feature/*", login)
		rule.HostnameTemplate = ""
		base.BranchDeployRules = []deploy.BranchDeployRule{rule}
		require.NoError(t, r.store.Stacks.Update(t.Context(), base))
	}
	copyOf := func(t *testing.T, r *ruleRig, branch string) *deploy.Stack {
		copies, err := r.store.Stacks.ListByDerivedFrom(t.Context(), "svc-1")
		require.NoError(t, err)
		i := slices.IndexFunc(copies, func(s *deploy.Stack) bool { return s.Branch == branch })
		require.GreaterOrEqual(t, i, 0)
		return copies[i]
	}
	racing := func(t *testing.T) (*ruleRig, *racingStacks) {
		r := newRuleRig(t)
		stacks := &racingStacks{StacksRepo: r.store.Stacks}
		r.on(deploy.NewService(r.store.Deploys, stacks, r.store.Services, &testProjects{store: r.store}))
		return r, stacks
	}
	t.Run("one that is there", func(t *testing.T) {
		r := newRuleRig(t)
		setRule(t, r, false)
		r.push(t, "feature/y")
		require.False(t, copyOf(t, r, "feature/y").RequireLogin)
		setRule(t, r, true)
		r.push(t, "feature/y")
		assert.True(t, copyOf(t, r, "feature/y").RequireLogin)
		assert.Contains(t, r.synced, copyMachine)
	})
	t.Run("the switch lands while the push makes one", func(t *testing.T) {
		r, stacks := racing(t)
		setRule(t, r, false)
		stacks.created = func() { setRule(t, r, true) }
		r.push(t, "feature/y")
		assert.True(t, copyOf(t, r, "feature/y").RequireLogin)
	})
	t.Run("the push makes one while the switch is saved", func(t *testing.T) {
		r, stacks := racing(t)
		stacks.updating = func() {
			stacks.updating = nil
			made := *copyOf(t, r, "feature/x")
			made.ID, made.Name, made.Slug, made.Branch, made.RequireLogin = "copy-2", "api-y", "api-y", "feature/y", false
			require.NoError(t, r.store.Stacks.Create(t.Context(), &made))
		}
		require.NoError(t, r.save(t.Context(), t, loginRule("feature/*", true)))
		assert.True(t, copyOf(t, r, "feature/y").RequireLogin)
	})
}

// countedSessions counts the lookups of a preview's visitors.
type countedSessions struct {
	deploy.PreviewSessionRepo
	reads int
}

func (c *countedSessions) PreviewVisitor(ctx context.Context, hash, host string, now time.Time) (userID, stackID string, err error) {
	c.reads++
	return c.PreviewSessionRepo.PreviewVisitor(ctx, hash, host, now)
}

// TestPreviewLogin_AStrangerNeitherSpendsSomeonesPassNorTheDatabase: every visitor can come from the gateway's own address, and so
// share the strangers' budget.
func TestPreviewLogin_AStrangerNeitherSpendsSomeonesPassNorTheDatabase(t *testing.T) {
	r := newLoginRig(t)
	sessions := &countedSessions{PreviewSessionRepo: r.store.PreviewSessions}
	r.useSessions(sessions)
	mine := r.signIn(t)
	link, err := r.pass(t, "alice", previewHost, "/")
	require.NoError(t, err)
	var last int
	for _, made := range []string{"made-up", "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY", mine[len("__Host-nexul-preview="):] + "x"} {
		for range 80 {
			last = r.ask("c-copy", previewHost, "__Host-nexul-preview="+made).Code
		}
	}
	require.Equal(t, http.StatusTooManyRequests, last, "the strangers' budget is spent")
	assert.Zero(t, sessions.reads)
	assert.Equal(t, http.StatusOK, r.ask("c-copy", previewHost, mine).Code)
	_, cookie := r.enter(t, link)
	assert.NotNil(t, cookie, "whoever is let in is not held to it")
}

// TestPreviewLogin_ACopyStaysClosedWhateverAnUpdateOfItLeavesOut: a client that sends the copy back without what makes it one.
func TestPreviewLogin_ACopyStaysClosedWhateverAnUpdateOfItLeavesOut(t *testing.T) {
	r := newRuleRig(t)
	require.NoError(t, r.save(t.Context(), t, loginRule("feature/*", true)))
	require.Equal(t, http.StatusOK, r.patch(t, "copy-1", `{"name":"api-x","machine":"`+copyMachine+`","strategy":"compose","compose_path":"docker-compose.yml"}`))
	copied, err := r.store.Stacks.GetByID(t.Context(), "copy-1")
	require.NoError(t, err)
	assert.Equal(t, []any{"svc-1", "feature/x", "project-general", true}, []any{copied.DerivedFrom, copied.Branch, copied.ProjectID, copied.RequireLogin})

	copied.DerivedFrom, copied.Branch = "", ""
	require.NoError(t, r.store.Stacks.Update(t.Context(), copied))
	states, err := r.svc.RouteStates(t.Context(), []string{"c-copy"})
	require.NoError(t, err)
	assert.True(t, states["c-copy"].Login, "its sign-in hangs on nothing else")
}

// patch is alice's browser saving a stack.
func (r *ruleRig) patch(t *testing.T, id, body string) int {
	t.Helper()
	req := httptest.NewRequestWithContext(identity.WithActor(t.Context(), identity.Actor{ID: "alice", Session: true}), http.MethodPatch, "/api/stacks/"+id, strings.NewReader(body))
	w := httptest.NewRecorder()
	deploy.NewHandler(r.svc).Routes().ServeHTTP(w, req)
	return w.Code
}

// TestPreviewLogin_ASaveThatDoesNotSayKeepsTheSwitch: a tab opened before someone switched it on sends its rules without it.
func TestPreviewLogin_ASaveThatDoesNotSayKeepsTheSwitch(t *testing.T) {
	r := newRuleRig(t)
	require.NoError(t, r.save(t.Context(), t, loginRule("feature/*", true)))
	body := func(login string) string {
		return `{"project_id":"project-general","name":"api","machine":"` + copyMachine + `","strategy":"compose","compose_path":"docker-compose.yml","build_source":{"repo_owner":"acme","repo_name":"api"},` +
			`"branch_deploy_rules":[{"pattern":"feature/*","docker_network":"web","hostname_template":"{branch}.example.com","port":80,"expose_all":true` + login + `}]}`
	}
	rule := func() deploy.BranchDeployRule {
		base, err := r.store.Stacks.GetByID(t.Context(), "svc-1")
		require.NoError(t, err)
		require.Len(t, base.BranchDeployRules, 1)
		return base.BranchDeployRules[0]
	}
	require.Equal(t, http.StatusOK, r.patch(t, "svc-1", body("")))
	assert.Equal(t, []bool{true, true, true}, []bool{rule().ExposeAll, rule().RequireLogin, r.closed(t, "copy-1")})
	without := strings.Replace(body(""), `"hostname_template":"{branch}.example.com","port":80,"expose_all":true`, `"port":80`, 1)
	require.NotContains(t, without, "hostname_template")
	require.Equal(t, http.StatusOK, r.patch(t, "svc-1", without))
	assert.Equal(t, []bool{false, true}, []bool{rule().RequireLogin, r.closed(t, "copy-1")}, "a rule with no hostname has no switch, and opens nothing")
	require.NoError(t, r.save(t.Context(), t, loginRule("feature/*", true)))
	require.Equal(t, http.StatusOK, r.patch(t, "svc-1", body(`,"require_login":false`)))
	assert.Equal(t, []bool{false, false}, []bool{rule().RequireLogin, r.closed(t, "copy-1")})
}

// TestPreviewLogin_TheGatewayHearsOfAClosedCopyWhateverHappensToTheSave: what is closed in the database alone is open.
func TestPreviewLogin_TheGatewayHearsOfAClosedCopyWhateverHappensToTheSave(t *testing.T) {
	r := newRuleRig(t)
	stacks := &racingStacks{StacksRepo: r.store.Stacks}
	r.on(deploy.NewService(r.store.Deploys, stacks, r.store.Services, &testProjects{store: r.store}))
	ctx, closeTab := context.WithCancel(t.Context())
	stacks.updating = closeTab
	require.Error(t, r.save(ctx, t, loginRule("feature/*", true)))
	require.True(t, r.closed(t, "copy-1"))
	assert.Contains(t, r.synced, copyMachine, "the tab closed after the copies did")

	stacks.updating = nil
	require.NoError(t, r.save(t.Context(), t, loginRule("feature/*", true)))
	r.synced = nil
	require.NoError(t, r.save(t.Context(), t, loginRule("feature/*", true)))
	assert.Contains(t, r.synced, copyMachine, "saving again tells it again")

	r.push(t, "feature/z")
	r.synced = nil
	r.push(t, "feature/z")
	assert.Contains(t, r.synced, copyMachine, "and so does a push that is tried again")
}

// lateTunnel serves a copy from the moment it is closed.
type lateTunnel struct {
	deploy.ExposureManager
	closed func() bool
}

func (l lateTunnel) TunnelHostnames(context.Context, []string, []string) ([]string, error) {
	if l.closed() {
		return []string{"x.example.com"}, nil
	}
	return nil, nil
}

func (lateTunnel) GatewayMachines(context.Context, []string) ([]string, error) {
	return []string{"old-host"}, nil
}

// TestPreviewLogin_ATunnelHostnameAddedDuringTheSwitchRefusesIt: the copy is then as open as it was, and nothing says closed.
func TestPreviewLogin_ATunnelHostnameAddedDuringTheSwitchRefusesIt(t *testing.T) {
	r := newRuleRig(t)
	r.svc.SetExposureManager(lateTunnel{closed: func() bool { return r.closed(t, "copy-1") }})
	require.ErrorIs(t, r.save(t.Context(), t, loginRule("feature/*", true)), apperrs.ErrConflict)
	assert.False(t, r.closed(t, "copy-1"))
}

// TestPreviewLogin_TheMachineOfACopysHostnameIsToldToo: a copy moved by itself leaves its hostname where it was.
func TestPreviewLogin_TheMachineOfACopysHostnameIsToldToo(t *testing.T) {
	r := newRuleRig(t)
	r.svc.SetExposureManager(lateTunnel{closed: func() bool { return false }})
	require.NoError(t, r.save(t.Context(), t, loginRule("feature/*", true)))
	assert.Subset(t, r.synced, []string{copyMachine, "old-host"})
}

// otherSave closes the copies between a save's first look for tunnels and its own closing, and has a tunnel by the second.
type otherSave struct {
	lateTunnel
	looks *int
	close func()
}

func (o otherSave) TunnelHostnames(context.Context, []string, []string) ([]string, error) {
	if *o.looks++; *o.looks == 1 {
		o.close()
		return nil, nil
	}
	return []string{"x.example.com"}, nil
}

func TestPreviewLogin_ARefusedSwitchOpensOnlyWhatItClosed(t *testing.T) {
	r := newRuleRig(t)
	r.svc.SetExposureManager(otherSave{looks: new(int), close: func() {
		_, err := r.store.Stacks.SetRequireLogin(t.Context(), []string{"copy-1"}, true)
		require.NoError(t, err)
	}})
	require.ErrorIs(t, r.save(t.Context(), t, loginRule("feature/*", true)), apperrs.ErrConflict)
	assert.True(t, r.closed(t, "copy-1"), "someone else closed it")
}

// TestPreviewLogin_ASaveNamesATunnelThatStillServesAClosedCopy: Cloudflare can refuse to take back a hostname that was added during
// the switch, and the copy then only looks closed.
func TestPreviewLogin_ASaveNamesATunnelThatStillServesAClosedCopy(t *testing.T) {
	r := newRuleRig(t)
	require.NoError(t, r.save(t.Context(), t, loginRule("feature/*", true)))
	r.svc.SetExposureManager(lateTunnel{closed: func() bool { return true }})
	wider := loginRule("feature/*", true)
	wider.ExposeAll = true
	err := r.save(t.Context(), t, wider)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	require.ErrorContains(t, err, "x.example.com")
	base, err := r.store.Stacks.GetByID(t.Context(), "svc-1")
	require.NoError(t, err)
	assert.True(t, base.BranchDeployRules[0].ExposeAll, "what was saved is not held back for it")
	assert.True(t, r.closed(t, "copy-1"))
}

func TestPreviewLogin_APushTellsTheGatewayOnce(t *testing.T) {
	r := newRuleRig(t)
	require.NoError(t, r.save(t.Context(), t, loginRule("feature/*", true)))
	r.push(t, "feature/y")
	r.synced = nil
	r.push(t, "feature/y")
	assert.Equal(t, []string{copyMachine}, r.synced)
}
