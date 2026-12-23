package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/pairing"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/toolrules"
	"github.com/otal-labs/nexul/internal/plays"
)

func commandRule(pattern string) toolrules.Rule {
	return toolrules.Rule{Kind: toolrules.KindCommand, Pattern: pattern}
}

func TestIntegration_RunRules_OnlyAnOwnerSetsThemAndOnlyAPersonTakesOneOff(t *testing.T) {
	t.Parallel()
	c := newSharingCast(t)
	const ws, project = "workspace-default", "project-general"
	runner := c.svc.playsRunner
	owner, member := "u-carol", "u-alice"
	require.NoError(t, c.store.Access.Set(t.Context(), "project", project, owner, grant("projects:open"), nil))
	_, err := c.db.Exec(`UPDATE roles SET permissions = '["plays:read","plays:write","plays:run","workspaces:write"]' WHERE id = 'role-member'`)
	require.NoError(t, err)

	_, err = runner.AddRunRule(as(member), ws, "", commandRule("git push"))
	require.ErrorIs(t, err, apperrs.ErrForbidden, "writing plays is not writing their rules")
	_, err = runner.AddRunRule(as(owner), ws, "", toolrules.Rule{Kind: "allow", Pattern: "git push"})
	require.ErrorIs(t, err, apperrs.ErrInvalid, "nothing loosens")
	_, err = runner.AddRunRule(as(owner), ws, "project-elsewhere", commandRule("git push"))
	require.ErrorIs(t, err, apperrs.ErrNotFound)

	push, err := runner.AddRunRule(as(owner), ws, "", commandRule("git push * master"))
	require.NoError(t, err)
	_, err = runner.AddRunRule(as(owner), ws, "", commandRule("git push * master"))
	require.ErrorIs(t, err, apperrs.ErrConflict)
	secret, err := runner.AddRunRule(as(owner), ws, project, toolrules.Rule{Kind: toolrules.KindPath, Pattern: "billing/.env"})
	require.NoError(t, err)

	seen, err := runner.ListRunRules(as(member), ws)
	require.NoError(t, err)
	assert.Equal(t, push.ID, seen[0].ID)
	assert.Len(t, seen, 1, "a project's rule stays with the people in it")
	_, err = runner.ListRunRules(as("u-stranger"), ws)
	require.ErrorIs(t, err, apperrs.ErrForbidden)

	require.ErrorIs(t, runner.RemoveRunRule(identitytest.OwnDevice(signedIn(member)), push.ID), apperrs.ErrForbidden)
	require.ErrorIs(t, runner.RemoveRunRule(identitytest.OwnDevice(signedIn(member)), secret.ID), apperrs.ErrNotFound)
	req := httptest.NewRequest(http.MethodDelete, "/api/plays/rules/"+push.ID, strings.NewReader("")).WithContext(as(owner))
	rec := httptest.NewRecorder()
	plays.NewRunHandler(runner, nil).Routes().ServeHTTP(rec, req)
	assert.Equal(t, http.StatusForbidden, rec.Code, "a token, an agent's included, takes no rule off")

	held, err := runner.RulesFor(context.Background(), ws, "")
	require.NoError(t, err)
	assert.Len(t, held, 1, "a run in no project")
	held, err = runner.RulesFor(context.Background(), "", project)
	require.NoError(t, err)
	assert.Len(t, held, 2)

	require.NoError(t, runner.RemoveRunRule(identitytest.OwnDevice(signedIn(owner)), push.ID))
	require.NoError(t, runner.RemoveRunRule(identitytest.OwnDevice(signedIn(owner)), secret.ID))
	held, err = runner.RulesFor(context.Background(), ws, project)
	require.NoError(t, err)
	assert.Empty(t, held)
}

func TestIntegration_RunRules_ATestAnswersWithTheRuleARunWouldMeet(t *testing.T) {
	t.Parallel()
	c := newSharingCast(t)
	const ws, project = "workspace-default", "project-general"
	runner := c.svc.playsRunner
	owner := as("u-carol")
	require.NoError(t, c.store.Access.Set(t.Context(), "project", project, "u-carol", grant("projects:open"), nil))
	_, err := runner.AddRunRule(owner, ws, project, commandRule("rm -rf"))
	require.NoError(t, err)

	try := func(in plays.RuleTry) *toolrules.Rule {
		t.Helper()
		in.WorkspaceID = ws
		tried, err := runner.TryRunRules(owner, in)
		require.NoError(t, err)
		return tried.RefusedBy
	}
	assert.Nil(t, try(plays.RuleTry{Command: "rm -rf build"}), "another project's rule")
	assert.NotNil(t, try(plays.RuleTry{Command: "cd x && rm -rf build", ProjectID: project}))
	draft := commandRule("git push * master")
	refused := try(plays.RuleTry{Command: "git push origin master", Rule: draft})
	require.NotNil(t, refused)
	assert.Equal(t, draft, *refused, "before it is saved")
	assert.NotNil(t, try(plays.RuleTry{Path: "~/.ssh/id", Rule: toolrules.Rule{Kind: toolrules.KindPath, Pattern: "~/.ssh"}}))

	tried, err := runner.TryRunRules(owner, plays.RuleTry{WorkspaceID: ws, Command: "npm run build", Rule: toolrules.Rule{Kind: toolrules.KindPath, Pattern: "build"}})
	require.NoError(t, err)
	assert.NotNil(t, tried.RefusedBy)
	assert.True(t, tried.OnlyIfThere, "a test knows no computer's files, so it says what it hangs on")

	_, err = runner.TryRunRules(owner, plays.RuleTry{WorkspaceID: ws})
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	_, err = runner.TryRunRules(as("u-stranger"), plays.RuleTry{WorkspaceID: ws, Command: "ls"})
	require.ErrorIs(t, err, apperrs.ErrForbidden)
}

func TestIntegration_RunRules_ARunWhoseComputerCantTakeThemDoesNotStart(t *testing.T) {
	t.Parallel()
	c := newSharingCast(t)
	computer := pairing.Computer{ID: "c-none", UserID: "u-alice", Name: "Laptop"}

	held, err := c.svc.pairingSvc.HoldRun(t.Context(), "workspace-default", "project-general", computer, &harness.Target{}, false)
	require.NoError(t, err)
	assert.Nil(t, held, "no rules, so nothing changes")

	_, err = c.svc.playsRunner.AddRunRule(as("u-carol"), "workspace-default", "", commandRule("git push"))
	require.NoError(t, err)
	_, err = c.svc.pairingSvc.HoldRun(t.Context(), "workspace-default", "project-general", computer, &harness.Target{}, false)
	require.ErrorIs(t, err, apperrs.ErrRetryable)
	assert.Contains(t, err.Error(), "Laptop can't hold a run")
}

func TestLiveAudience_AProjectsRuleIsNewsOnlyToThePeopleInIt(t *testing.T) {
	t.Parallel()
	c := newSharingCast(t)
	_, err := c.db.Exec(`UPDATE roles SET permissions = '["plays:read"]' WHERE id = 'role-member'`)
	require.NoError(t, err)
	require.NoError(t, c.store.Access.Set(t.Context(), "project", "project-general", "u-dave", grant("projects:open"), nil))
	a := liveAudience{access: c.svc.accessSvc}
	for project, want := range map[string]map[string]bool{
		"":                {"u-alice": true, "u-dave": true, "u-stranger": false},
		"project-general": {"u-alice": false, "u-dave": true, "u-stranger": false},
	} {
		raw, err := json.Marshal(plays.RulesChangedEvent{WorkspaceID: "workspace-default", ProjectID: project, RuleID: "r-1", Action: "added"})
		require.NoError(t, err)
		for user, sees := range want {
			assert.Equal(t, sees, a.allows(as(user), plays.TopicRulesChanged, json.RawMessage(raw)), "%q as %s", project, user)
		}
	}
}
