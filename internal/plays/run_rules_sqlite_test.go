package plays_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/toolrules"
	"github.com/otal-labs/nexul/internal/plays"
)

// ruleRig has dev, who may set rules, and tester, who may only read them.
func ruleRig(t *testing.T) *rig {
	t.Helper()
	r := newRig(t, openStore(t))
	r.GrantAlso(dev, permissions.PlaysRules)
	r.Runner.SetRules(r.store.RunRules)
	return r
}

func command(pattern string) toolrules.Rule {
	return toolrules.Rule{Kind: toolrules.KindCommand, Pattern: pattern}
}

func (r *rig) rule(t *testing.T, projectID string, rule toolrules.Rule) plays.RunRule {
	t.Helper()
	added, err := r.Runner.AddRunRule(as(t.Context(), dev), ws, projectID, rule)
	require.NoError(t, err)
	return added
}

func patterns(rules []plays.RunRule) []string {
	out := []string{}
	for _, r := range rules {
		out = append(out, r.Pattern)
	}
	return out
}

func TestAddRunRule_RefusesWhatItCannotHold(t *testing.T) {
	t.Parallel()
	r := ruleRig(t)
	r.rule(t, "", command("git push"))
	for name, tc := range map[string]struct {
		who, workspace, project string
		rule                    toolrules.Rule
		want                    error
	}{
		"no workspace":            {dev, " ", "", command("rm"), apperrs.ErrInvalid},
		"who may only read":       {tester, ws, "", command("rm"), apperrs.ErrForbidden},
		"an unknown kind":         {dev, ws, "", toolrules.Rule{Kind: "tool", Pattern: "rm"}, apperrs.ErrInvalid},
		"a rule of everything":    {dev, ws, "", command(" "), apperrs.ErrInvalid},
		"an unknown project":      {dev, ws, "p-none", command("rm"), apperrs.ErrNotFound},
		"another workspace's one": {dev, "ws-other", project, command("rm"), apperrs.ErrNotFound},
		"the same rule":           {dev, ws, "", command(" git push "), apperrs.ErrConflict},
	} {
		_, err := r.Runner.AddRunRule(as(t.Context(), tc.who), tc.workspace, tc.project, tc.rule)
		assert.ErrorIs(t, err, tc.want, name)
	}
	r.rule(t, project, command("git push"))
	rules, err := r.Runner.ListRunRules(as(t.Context(), dev), ws)
	require.NoError(t, err)
	assert.Len(t, rules, 2, "a project may hold a rule of the workspace's as its own")
	assert.Equal(t, dev, rules[0].CreatedBy)
	assert.Contains(t, outboxed(t, r.store), plays.TopicRulesChanged)
}

func TestAddRunRule_PastTheMost_Conflicts(t *testing.T) {
	t.Parallel()
	r := ruleRig(t)
	for i := range plays.MaxRunRules {
		r.rule(t, "", command(fmt.Sprintf("tool-%d", i)))
	}
	_, err := r.Runner.AddRunRule(as(t.Context(), dev), ws, project, command("one more"))
	require.ErrorIs(t, err, apperrs.ErrConflict, "a project's rules count too")
	assert.ErrorContains(t, err, "remove one first")
}

// A second copy of a rule would go on refusing after somebody removed the rule they see.
func TestAddRunRule_TheSameRuleAddedAtOnce_IsKeptOnce(t *testing.T) {
	t.Parallel()
	r := ruleRig(t)
	var added atomic.Int32
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			_, err := r.Runner.AddRunRule(as(t.Context(), dev), ws, "", command("git push"))
			if err == nil {
				added.Add(1)
				return
			}
			assert.ErrorIs(t, err, apperrs.ErrConflict)
		})
	}
	wg.Wait()
	assert.EqualValues(t, 1, added.Load())
}

// TestRunRules_OfAProjectAreHiddenFromWhoIsNotInIt: a project's rule may name what others can't see, so neither the list
// nor its id shows it, and it can't be removed or added to.
func TestRunRules_OfAProjectAreHiddenFromWhoIsNotInIt(t *testing.T) {
	t.Parallel()
	r := ruleRig(t)
	shared, hidden := r.rule(t, "", command("rm")), r.rule(t, project, command("deploy acme"))
	r.GrantAlso(tester, permissions.PlaysRules)
	r.HideProject(tester, project)

	seen, err := r.Runner.ListRunRules(as(t.Context(), tester), ws)
	require.NoError(t, err)
	assert.Equal(t, []string{"rm"}, patterns(seen))
	require.ErrorIs(t, r.Runner.RemoveRunRule(person(t.Context(), tester), hidden.ID), apperrs.ErrNotFound)
	_, err = r.Runner.AddRunRule(as(t.Context(), tester), ws, project, command("ls"))
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	_, err = r.Runner.ListRunRules(as(t.Context(), "u-out"), ws)
	require.ErrorIs(t, err, apperrs.ErrForbidden)

	require.NoError(t, r.Runner.RemoveRunRule(person(t.Context(), tester), shared.ID))
	require.ErrorIs(t, r.Runner.RemoveRunRule(person(t.Context(), dev), shared.ID), apperrs.ErrNotFound)
	r.RevokeAll(tester)
	r.Grant(tester)
	left := r.rule(t, "", command("rm"))
	require.ErrorIs(t, r.Runner.RemoveRunRule(person(t.Context(), tester), left.ID), apperrs.ErrForbidden)
}

func TestRulesFor_IsTheWorkspacesAndTheProjectsOwn(t *testing.T) {
	t.Parallel()
	r := ruleRig(t)
	r.rule(t, "", command("rm"))
	r.rule(t, project, command("deploy acme"))
	held := func(workspaceID, projectID string) []string {
		rules, err := r.Runner.RulesFor(t.Context(), workspaceID, projectID)
		require.NoError(t, err)
		out := []string{}
		for _, rule := range rules {
			out = append(out, rule.Pattern)
		}
		return out
	}
	assert.Equal(t, []string{"rm", "deploy acme"}, held("", project), "the project says which workspace holds it")
	assert.Equal(t, []string{"rm"}, held(ws, ""))
	assert.Empty(t, held("ws-other", ""))
	_, err := r.Runner.RulesFor(t.Context(), ws, "p-none")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a run whose rules can't be read must not start as if it had none")
}

func TestTryRunRules_NamesTheRuleThatWouldRefuse(t *testing.T) {
	t.Parallel()
	r := ruleRig(t)
	encoded := plays.RuleTry{WorkspaceID: ws, Command: "pwsh -EncodedCommand ZwBpAHQA"}
	got, err := r.Runner.TryRunRules(as(t.Context(), tester), encoded)
	require.NoError(t, err)
	assert.Nil(t, got.RefusedBy, "a workspace with no rules holds nothing, not even what can't be read")
	r.rule(t, "", command("git push * master"))
	r.rule(t, project, toolrules.Rule{Kind: toolrules.KindPath, Pattern: "secrets"})
	for name, tc := range map[string]struct {
		try     plays.RuleTry
		refused string
		ifThere bool
	}{
		"a saved command":              {plays.RuleTry{Command: "git push origin master"}, "git push * master", false},
		"one that can't be read":       {encoded, "a command that can't be read", false},
		"another branch":               {plays.RuleTry{Command: "git push origin feature"}, "", false},
		"a project's path":             {plays.RuleTry{ProjectID: project, Path: "secrets/key.pem"}, "secrets", false},
		"that path outside it":         {plays.RuleTry{Path: "secrets/key.pem"}, "", false},
		"a bare word that may be one":  {plays.RuleTry{ProjectID: project, Command: "cat secrets"}, "secrets", true},
		"an unsaved rule":              {plays.RuleTry{Command: "docker ps", Rule: command("docker")}, "docker", false},
		"an unsaved rule that doesn't": {plays.RuleTry{Command: "ls", Rule: command("docker")}, "", false},
	} {
		tc.try.WorkspaceID = ws
		got, err := r.Runner.TryRunRules(as(t.Context(), tester), tc.try)
		require.NoError(t, err, name)
		refused := ""
		if got.RefusedBy != nil {
			refused = got.RefusedBy.Pattern
		}
		assert.Equal(t, tc.refused, refused, name)
		assert.Equal(t, tc.ifThere, got.OnlyIfThere, name)
	}
	for name, try := range map[string]plays.RuleTry{
		"nothing to test":  {WorkspaceID: ws, Command: " "},
		"too long":         {WorkspaceID: ws, Command: strings.Repeat("a", 4001)},
		"no workspace":     {Command: "ls"},
		"a bad draft rule": {WorkspaceID: ws, Command: "ls", Rule: toolrules.Rule{Kind: "tool", Pattern: "ls"}},
	} {
		_, err := r.Runner.TryRunRules(as(t.Context(), tester), try)
		assert.ErrorIs(t, err, apperrs.ErrInvalid, name)
	}
}

// brokenRules fails every read and write of the rules.
type brokenRules struct{ plays.RuleRepo }

var errDisk = errors.New("disk I/O error")

func (brokenRules) ListRunRules(context.Context, string) ([]plays.RunRule, error) {
	return nil, errDisk
}

// halfRules reads, and fails every write.
type halfRules struct{ plays.RuleRepo }

func (halfRules) AddRunRule(context.Context, plays.RunRule, eventbus.OutboxEvent) error {
	return errDisk
}

func (halfRules) RemoveRunRule(context.Context, string, eventbus.OutboxEvent) error { return errDisk }

// TestRunRules_ThatCannotBeRead_AreAnErrorNeverNone: a run started as if there were no rules would be held to nothing.
func TestRunRules_ThatCannotBeRead_AreAnErrorNeverNone(t *testing.T) {
	t.Parallel()
	r := ruleRig(t)
	rule := r.rule(t, "", command("rm"))
	r.Runner.SetRules(brokenRules{r.store.RunRules})
	_, err := r.Runner.RulesFor(t.Context(), ws, "")
	require.ErrorIs(t, err, errDisk)
	_, err = r.Runner.ListRunRules(as(t.Context(), dev), ws)
	require.ErrorIs(t, err, errDisk)
	_, err = r.Runner.AddRunRule(as(t.Context(), dev), ws, "", command("ls"))
	require.ErrorIs(t, err, errDisk)
	r.Runner.SetRules(halfRules{r.store.RunRules})
	_, err = r.Runner.AddRunRule(as(t.Context(), dev), ws, "", command("ls"))
	require.ErrorIs(t, err, errDisk)
	require.ErrorIs(t, r.Runner.RemoveRunRule(person(t.Context(), dev), rule.ID), errDisk)

	r.Runner.SetRules(nil)
	none, err := r.Runner.RulesFor(t.Context(), ws, "")
	require.NoError(t, err, "a server without rules holds runs to none")
	assert.Empty(t, none)
	_, err = r.Runner.ListRunRules(as(t.Context(), dev), ws)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	require.ErrorIs(t, r.Runner.RemoveRunRule(person(t.Context(), dev), rule.ID), apperrs.ErrNotFound)
}

func TestRuleHandler_ATokenAddsAndNeverRemoves(t *testing.T) {
	t.Parallel()
	r := ruleRig(t)
	h := plays.NewRunHandler(r.Runner, nil).Routes()
	const at = "/api/plays/rules"
	body := `{"workspace_id":"` + ws + `","kind":"command","pattern":"git push"}`
	rec := call(t, h, dev, false, http.MethodPost, at, body)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var rule plays.RunRule
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &rule))

	assert.Equal(t, http.StatusConflict, call(t, h, dev, true, http.MethodPost, at, body).Code)
	assert.Equal(t, http.StatusForbidden, call(t, h, tester, true, http.MethodPost, at, `{"workspace_id":"`+ws+`","kind":"command","pattern":"rm"}`).Code)
	assert.Equal(t, http.StatusBadRequest, call(t, h, dev, true, http.MethodPost, at, `{`).Code)
	assert.Equal(t, http.StatusBadRequest, call(t, h, dev, true, http.MethodPost, at+"/try", `{`).Code)
	rec = call(t, h, tester, false, http.MethodPost, at+"/try", `{"workspace_id":"`+ws+`","command":"git push"}`)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), rule.ID)

	assert.Equal(t, http.StatusForbidden, call(t, h, dev, false, http.MethodDelete, at+"/"+rule.ID, "").Code)
	list := func() string {
		rec := call(t, h, tester, true, http.MethodGet, at+"?workspace_id="+ws, "")
		require.Equal(t, http.StatusOK, rec.Code)
		return rec.Body.String()
	}
	assert.Contains(t, list(), rule.ID)
	assert.Equal(t, http.StatusNoContent, call(t, h, dev, true, http.MethodDelete, at+"/"+rule.ID, "").Code)
	assert.JSONEq(t, `[]`, list())
}
