package pairing

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	shipped "github.com/otal-labs/nexul/internal/platform/skills"
)

func toolNamed(t *testing.T, tools []mcptool.Tool, name string) mcptool.Tool {
	t.Helper()
	for _, tool := range tools {
		if tool.Name == name {
			return tool
		}
	}
	t.Fatalf("tool %s not found", name)
	return mcptool.Tool{}
}

func actorCtx(t *testing.T, userID string) context.Context {
	return identity.WithActor(t.Context(), identity.Actor{ID: userID})
}

func callTool(t *testing.T, ctx context.Context, svc *Service, name, args string) (any, error) {
	t.Helper()
	return toolNamed(t, MCPTools(svc), name).Call(ctx, json.RawMessage(args))
}

func TestMCPTools_InvalidArguments(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		tool string
		args string
	}{
		{"list with a numeric id", "computer_list", `{"id": 7}`},
		{"pair without a computer", "computer_pair", `{"name": "VPS"}`},
		{"pair with a token, as before the Nexul app", "computer_pair", `{"id": "c1", "token": "tok"}`},
		{"delete without an id", "computer_delete", `{}`},
		{"project create with neither a repository nor a name", "computer_project_create", `{"id": "c1"}`},
		{"project create with a repository and a name", "computer_project_create", `{"id": "c1", "repository": "acme/api", "name": "notes"}`},
		{"setup run without a computer", "computer_setup_run", `{}`},
		{"setup run with model but no provider", "computer_setup_run", `{"computer_id": "c1", "model": "gpt-big"}`},
		{"setup run with provider and models", "computer_setup_run", `{"computer_id": "c1", "provider": "codex", "models": {"codex": "gpt-mini"}}`},
		{"setup run with provider and providers", "computer_setup_run", `{"computer_id": "c1", "provider": "codex", "providers": ["claude"]}`},
		{"setup run with a non-string model", "computer_setup_run", `{"computer_id": "c1", "models": {"codex": 7}}`},
		{"setup update without confirmed", "computer_setup_update", `{"computer_id": "c1"}`},
		{"setup update confirming a provider without skills", "computer_setup_update", `{"computer_id": "c1", "provider": "claude", "confirmed": true}`},
		{"setup update with skills but no provider", "computer_setup_update", `{"computer_id": "c1", "confirmed": true, "skills": ["tdd"]}`},
		{"setup update withdrawing with skills", "computer_setup_update", `{"computer_id": "c1", "provider": "claude", "confirmed": false, "skills": ["tdd"]}`},
		{"setup run skills only with a provider", "computer_setup_run", `{"computer_id": "c1", "skills_only": true, "provider": "codex"}`},
		{"setup run skills only with providers", "computer_setup_run", `{"computer_id": "c1", "skills_only": true, "providers": ["codex"]}`},
		{"setup run skills only with models", "computer_setup_run", `{"computer_id": "c1", "skills_only": true, "models": {"codex": "gpt-mini"}}`},
		{"setup run skills only with a folder", "computer_setup_run", `{"computer_id": "c1", "skills_only": true, "folder": "/code"}`},
		{"setup update with a skills version and a provider", "computer_setup_update", `{"computer_id": "c1", "provider": "codex", "confirmed": true, "skills_version": "abc"}`},
		{"setup update withdrawing with a skills version", "computer_setup_update", `{"computer_id": "c1", "confirmed": false, "skills_version": "abc"}`},
		{"setup update with an older skills version", "computer_setup_update", `{"computer_id": "c1", "confirmed": true, "skills_version": "0ld0ld0ld0ld"}`},
		{"setup update with a skills version before any provider is confirmed", "computer_setup_update", `{"computer_id": "c1", "confirmed": true, "skills_version": "` + shipped.SetVersion + `"}`},
		{"setup update with a non-string skill", "computer_setup_update", `{"computer_id": "c1", "provider": "claude", "confirmed": true, "skills": ["tdd", 3]}`},
		{"token create naming another user", "computer_mcp_token_create", `{"computer_id": "c1", "user_id": "u2"}`},
		{"token delete without a computer", "computer_mcp_token_delete", `{}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			svc, repo := newSetupService(t)
			_, err := callTool(t, actorCtx(t, "u1"), svc, tt.tool, tt.args)
			require.ErrorIs(t, err, apperrs.ErrInvalid)
			assert.Empty(t, repo.outbox)
		})
	}
}

func TestMCPTools_MissingEntity(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		tool string
		args string
	}{
		{"list one unknown computer", "computer_list", `{"id": "nope"}`},
		{"delete an unknown computer", "computer_delete", `{"id": "nope"}`},
		{"confirm an unknown computer", "computer_setup_update", `{"computer_id": "nope", "confirmed": true}`},
		{"delete a token the computer does not have", "computer_mcp_token_delete", `{"computer_id": "c1"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			svc, _ := newSetupService(t)
			_, err := callTool(t, actorCtx(t, "u1"), svc, tt.tool, tt.args)
			require.ErrorIs(t, err, apperrs.ErrNotFound)
		})
	}
}

func TestMCPTools_OnlyTheOwnerReachesAComputer(t *testing.T) {
	t.Parallel()
	calls := map[string]string{
		"computer_list":             `{"id": "c1"}`,
		"computer_pair":             `{"id": "c1"}`,
		"computer_delete":           `{"id": "c1"}`,
		"computer_setup_run":        `{"computer_id": "c1"}`,
		"computer_setup_update":     `{"computer_id": "c1", "provider": "claude", "confirmed": true, "skills": ["tdd"]}`,
		"computer_mcp_token_delete": `{"computer_id": "c1"}`,
	}
	for tool, args := range calls {
		t.Run(tool, func(t *testing.T) {
			t.Parallel()
			svc, repo := newSetupService(t)
			_, err := callTool(t, actorCtx(t, "u2"), svc, tool, args)
			require.ErrorIs(t, err, apperrs.ErrNotFound, "another user's computer is invisible")
			_, err = callTool(t, t.Context(), svc, tool, args)
			require.ErrorIs(t, err, apperrs.ErrUnauthorized)
			assert.Empty(t, repo.outbox)
			assert.Contains(t, repo.computers, "c1")
		})
	}
	t.Run("computer_create", func(t *testing.T) {
		t.Parallel()
		svc, _ := newSetupService(t)
		_, err := callTool(t, t.Context(), svc, "computer_create", `{"name": "Desk"}`)
		require.ErrorIs(t, err, apperrs.ErrUnauthorized)
	})
}

// TestComputerCreate_OnlyProposes: an agent asking for a computer, even on its person's own browser session, gets what
// to ask the person and no command; it adds no computer and mints no code, and another person's computer is not found.
func TestComputerCreate_OnlyProposes(t *testing.T) {
	t.Parallel()
	svc, repo, runners := newComputerService()
	waiting, err := svc.AddComputer(identitytest.OwnDevice(onDevice(t)), "u-alice", "Desk")
	require.NoError(t, err)
	runners.minted = nil

	_, err = callTool(t, actorCtx(t, "u-bob"), svc, "computer_create", `{"id": "`+waiting.Computer.ID+`"}`)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	for _, args := range []string{`{"name": "Laptop"}`, `{"id": "` + waiting.Computer.ID + `"}`} {
		out, err := callTool(t, onDevice(t), svc, "computer_create", args)
		require.NoError(t, err)
		raw, err := json.Marshal(out)
		require.NoError(t, err)
		assert.Contains(t, string(raw), `"proposed":true`, args)
		assert.NotContains(t, string(raw), "eyJ.", "no token in %s", args)
	}
	assert.Len(t, repo.computers, 1, "nothing added")
	assert.Empty(t, runners.minted, "nothing minted")

	next := func(id string) string {
		out, err := callTool(t, onDevice(t), svc, "computer_create", `{"id": "`+id+`"}`)
		require.NoError(t, err)
		return out.(*computerProposal).Next
	}
	assert.Contains(t, next(waiting.Computer.ID), "press Add this computer again")
	require.NoError(t, repo.CreateComputer(t.Context(), Computer{ID: "c-tunnel", UserID: "u-alice", Kind: harness.KindT3Code, Name: "Old desk",
		ServerURL: "https://t3.example.com", CreatedAt: testNow, UpdatedAt: testNow}))
	assert.Contains(t, next("c-tunnel"), "press Move", "a computer paired before the app moves")
}

func TestComputerSetupUpdate_ChangesOnlyTheNamedConfirmation(t *testing.T) {
	t.Parallel()
	svc, _, tokens := newTokenService(t)
	ctx := actorCtx(t, "u1")
	update := func(args string) Setup {
		t.Helper()
		out, err := callTool(t, ctx, svc, "computer_setup_update", args)
		require.NoError(t, err)
		return out.(Setup)
	}
	minted, err := svc.MintMCPToken(identitytest.OwnDevice(onDevice(t)), "u1", "c1")
	require.NoError(t, err)
	update(`{"computer_id": "c1", "provider": "codex", "confirmed": true, "skills": ["tdd", "nexul-memory"]}`)
	update(`{"computer_id": "c1", "provider": "claude", "confirmed": true, "skills": ["tdd"]}`)
	setup := update(`{"computer_id": "c1", "confirmed": true}`)
	require.NotNil(t, setup.ConfirmedAt)

	setup = update(`{"computer_id": "c1", "provider": "codex", "confirmed": false}`)
	assert.NotNil(t, setup.ConfirmedAt, "withdrawing a provider keeps the overall confirmation")
	assert.Equal(t, map[string]bool{"codex": false, "claude": true}, confirmedProviders(setup))

	setup = update(`{"computer_id": "c1", "confirmed": false}`)
	assert.Nil(t, setup.ConfirmedAt)
	assert.Equal(t, map[string]bool{"codex": false, "claude": true}, confirmedProviders(setup), "withdrawing the computer keeps each provider's own")
	assert.Equal(t, []string{minted.ID}, tokens.revoked, "an unconfirmed computer loses its MCP token")

	setup = update(`{"computer_id": "c1", "confirmed": false}`)
	assert.Nil(t, setup.ConfirmedAt, "withdrawing again changes nothing more")
}

func TestComputerSetupUpdate_SkillsVersion_MarksEveryConfirmedProviderCurrent(t *testing.T) {
	t.Parallel()
	svc, repo := newSetupService(t)
	for _, p := range []ProviderSetup{
		{Provider: "claude", ConfirmedAt: &testNow, Skills: []string{"nexul-memory"}, SkillsVersion: "0ld0ld0ld0ld"},
		{Provider: "codex", ConfirmedAt: &testNow, Skills: []string{"tdd"}},
		{Provider: "opencode", Skills: []string{}},
	} {
		require.NoError(t, repo.SaveProviderSetup(t.Context(), "c1", p, testNow, eventbus.OutboxEvent{}))
	}
	repo.outbox = nil

	out, err := callTool(t, actorCtx(t, "u1"), svc, "computer_setup_update", `{"computer_id": "c1", "confirmed": true, "skills_version": "`+shipped.SetVersion+`"}`)
	require.NoError(t, err)

	setup := out.(Setup)
	assert.Nil(t, setup.ConfirmedAt, "a skills report never confirms the computer")
	for _, p := range setup.Providers {
		assert.False(t, p.SkillsOutdated, p.Provider)
		if p.Provider == "opencode" {
			assert.Empty(t, p.SkillsVersion, "an unconfirmed provider gets nothing recorded")
			continue
		}
		assert.Equal(t, shipped.SetVersion, p.SkillsVersion, p.Provider)
		assert.Equal(t, &testNow, p.ConfirmedAt, "%s keeps its confirmation time", p.Provider)
	}
	require.Len(t, repo.outbox, 2, "one change event per provider whose record moved, so the browser follows it")
	assert.Equal(t, TopicSetupConfirmed, repo.outbox[0].Topic)

	_, err = callTool(t, actorCtx(t, "u1"), svc, "computer_setup_update", `{"computer_id": "c1", "confirmed": true, "skills_version": "`+shipped.SetVersion+`"}`)
	require.NoError(t, err)
	assert.Len(t, repo.outbox, 2, "repeating the report changes nothing more")
}

func TestComputerSetupRun_SkillsOnly_UpdatesThroughOneProvider(t *testing.T) {
	t.Parallel()
	f := newSetupFixture(t)
	f.outdate(t)

	out, err := callTool(t, actorCtx(t, "u1"), f.svc, "computer_setup_run", `{"computer_id": "`+f.computer.ID+`", "skills_only": true}`)

	require.NoError(t, err)
	assert.Equal(t, []SetupProvider{{Provider: "codex", Name: "Codex"}}, out.(*SetupRun).Providers)
	f.svc.setupRuns.Wait()
	assert.Equal(t, map[string]bool{"codex": false, "claudeagent": false}, f.outdated(t))
}

func confirmedProviders(s Setup) map[string]bool {
	out := map[string]bool{}
	for _, p := range s.Providers {
		out[p.Provider] = p.ConfirmedAt != nil
	}
	return out
}

func TestComputerPairAndDelete_ThroughTheRunner(t *testing.T) {
	t.Parallel()
	f := newRunnerFixture(t, Computer{Name: "Laptop"})
	ctx := actorCtx(t, "u-alice")

	out, err := callTool(t, ctx, f.svc, "computer_pair", `{"id": "c-laptop"}`)
	require.NoError(t, err)
	paired := out.(computerResult)
	assert.True(t, paired.Paired)
	assert.NotNil(t, paired.SessionExpiresAt)
	assert.Equal(t, runnerAddress("c-laptop"), f.exch.pairedURL)

	out, err = callTool(t, ctx, f.svc, "computer_delete", `{"id": "c-laptop"}`)
	require.NoError(t, err)
	assert.Equal(t, mcptool.Gone("c-laptop"), out)
	assert.NotContains(t, f.repo.computers, "c-laptop")
}

func TestComputerPair_WithRestart_RestartsTheAppAndPairsNothing(t *testing.T) {
	t.Parallel()
	f := newRunnerFixture(t, Computer{Name: "Laptop"})
	restarter := &fakeRestarter{}
	f.svc.restarter = restarter

	out, err := callTool(t, actorCtx(t, "u-alice"), f.svc, "computer_pair", `{"id": "c-laptop", "restart": true}`)

	require.NoError(t, err)
	assert.Equal(t, "c-laptop", out.(computerResult).ID)
	assert.Equal(t, []string{"c-laptop"}, restarter.asked)
	assert.Empty(t, f.exch.pairedURL, "a restart pairs nothing")
}

func TestComputerPair_WithInstallToolOrGitIdentity_DoesThatAndPairsNothing(t *testing.T) {
	t.Parallel()
	f := newRunnerFixture(t, Computer{Name: "Laptop", Facts: &Facts{Tools: []ToolFacts{{Name: "git", Path: "/usr/bin/git"}, {Name: "gh", Install: []string{"brew", "install", "gh"}}}}})
	tools := &fakeTools{}
	f.svc.tools, f.svc.identities = tools, fakeIdentities{id: aliceOnGitHub}
	ctx := actorCtx(t, "u-alice")

	_, err := callTool(t, ctx, f.svc, "computer_pair", `{"id": "c-laptop", "install_tool": "gh"}`)
	require.NoError(t, err)
	_, err = callTool(t, ctx, f.svc, "computer_pair", `{"id": "c-laptop", "git_identity": true}`)
	require.NoError(t, err)

	assert.Equal(t, []string{"c-laptop/gh"}, tools.installed)
	assert.Equal(t, []GitIdentity{aliceOnGitHub}, tools.identities)
	assert.Empty(t, f.exch.pairedURL, "neither pairs")
}

func TestComputerPair_WithName_OnlyRenames(t *testing.T) {
	t.Parallel()
	f := newRunnerFixture(t, Computer{Name: "Laptop"})

	out, err := callTool(t, actorCtx(t, "u-alice"), f.svc, "computer_pair", `{"id": "c-laptop", "name": "Box"}`)
	require.NoError(t, err)
	assert.Equal(t, "Box", out.(computerResult).Name)
	assert.Empty(t, f.exch.pairedURL, "a rename pairs nothing")
}

func TestComputerPair_OrderRunsAtOnceAndChatFolder_ChangeOnlyThose(t *testing.T) {
	t.Parallel()
	f := newPlacementFixture(t)
	f.add(t, "a", nil)
	f.add(t, "b", nil)
	f.add(t, "c", nil)
	ctx := actorCtx(t, "u1")
	f.exch.ListProjectsFn = listsT3Projects("t3-notes")

	out, err := callTool(t, ctx, f.svc, "computer_pair", `{"id": "c", "position": 0, "runs_at_once": 3, "chat_project_id": "t3-notes"}`)
	require.NoError(t, err)
	got := out.(computerResult)
	assert.Equal(t, []any{"c", 3, "t3-notes"}, []any{got.Name, got.RunsAtOnce, got.ChatProjectID}, "the name is kept")
	_, err = callTool(t, ctx, f.svc, "computer_pair", `{"id": "a", "position": 99}`)
	require.NoError(t, err, "a position past the end puts it last")

	out, err = callTool(t, ctx, f.svc, "computer_list", `{}`)
	require.NoError(t, err)
	var order []string
	for _, c := range out.(mcptool.Page[computerResult]).Items {
		order = append(order, c.ID)
	}
	assert.Equal(t, []string{"c", "b", "a"}, order)
	_, err = callTool(t, ctx, f.svc, "computer_pair", `{"id": "a", "runs_at_once": 6}`)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.Empty(t, f.exch.pairedURL, "nothing was paired")
}

func TestComputerPair_WithCheckout_PicksOneRepositorysAndComputerListShowsEach(t *testing.T) {
	t.Parallel()
	f := newPlacementFixture(t)
	f.add(t, "a", nil)
	f.add(t, "b", nil)
	ctx := actorCtx(t, "u1")

	_, err := callTool(t, ctx, f.svc, "computer_pair", `{"id": "a", "checkout": {"project_id": "proj-1", "repository": "Acme/E2E", "t3_project_id": "t3-e2e"}}`)
	require.NoError(t, err)
	_, err = callTool(t, ctx, f.svc, "computer_pair", `{"id": "a", "checkout": {"project_id": "proj-1", "repository": "acme/app", "t3_project_id": "t3-app-a"}}`)
	require.NoError(t, err)
	_, err = callTool(t, ctx, f.svc, "computer_pair", `{"id": "a", "checkout": {"project_id": "proj-1", "repository": "globex/api", "t3_project_id": "t3-x"}}`)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.ErrorContains(t, err, "not a repository of this project")

	out, err := callTool(t, ctx, f.svc, "computer_list", `{"id": "a"}`)
	require.NoError(t, err)
	assert.ElementsMatch(t, []computerCheckout{
		{ProjectID: "proj-1", Repository: "acme/e2e", T3ProjectID: "t3-e2e"},
		{ProjectID: "proj-1", Repository: "acme/app", T3ProjectID: "t3-app-a"},
	}, out.(mcptool.Page[computerResult]).Items[0].Checkouts)
	out, err = callTool(t, ctx, f.svc, "computer_list", `{"id": "b"}`)
	require.NoError(t, err)
	assert.Empty(t, out.(mcptool.Page[computerResult]).Items[0].Checkouts, "a pick is the computer's own")
	assert.Empty(t, f.exch.pairedURL, "picking a checkout pairs nothing")
}

func TestComputerList_WithProjectID_SaysWhereEachSetOfNeedsWouldLand(t *testing.T) {
	t.Parallel()
	f := newPlacementFixture(t)
	f.add(t, "laptop", nil)
	f.add(t, "desk", func(c *Computer) { c.Labels = []string{"gpu"} })
	ctx := actorCtx(t, "u1")

	_, err := callTool(t, ctx, f.svc, "computer_list", `{"project_id": "proj-1", "needs": [["bad need"]]}`)
	require.ErrorIs(t, err, apperrs.ErrInvalid)

	out, err := callTool(t, ctx, f.svc, "computer_list", `{"project_id": "proj-1", "needs": [[], ["gpu"], ["windows-vm"]]}`)
	require.NoError(t, err)
	answers := out.(map[string]any)["answers"].([]PlacementAnswer)
	require.Len(t, answers, 3)
	assert.Equal(t, []any{"laptop", []PassOver{}}, []any{answers[0].ComputerID, answers[0].PassedOver}, "no needs: the first computer")
	assert.Equal(t, "desk", answers[1].ComputerID)
	assert.Equal(t, []PassOver{{ComputerID: "laptop", Name: "laptop", Why: PassOverMissingNeed, Text: "laptop doesn't have gpu"}}, answers[1].PassedOver)
	assert.Equal(t, []any{"", string(ReasonNoComputerReady), 2}, []any{answers[2].ComputerID, answers[2].Reason, len(answers[2].PassedOver)},
		"a need nobody has names every computer passed over")

	out, err = callTool(t, ctx, f.svc, "computer_list", `{"project_id": "proj-1"}`)
	require.NoError(t, err)
	assert.Equal(t, "laptop", out.(map[string]any)["answers"].([]PlacementAnswer)[0].ComputerID, "omitted needs ask once for a play needing none")
	assert.Empty(t, f.exch.pairedURL, "asking touches no computer")
}

func TestComputerList_ShowsSetupAndTokenMetadata(t *testing.T) {
	t.Parallel()
	svc, _ := newTunnelService(newFakeRepo(), &fakeExchanger{}, &fakeTunnels{})
	id := tunnelComputer(t, svc)
	ctx := actorCtx(t, "u1")
	minted, err := svc.MintMCPToken(identitytest.OwnDevice(onDevice(t)), "u1", id)
	require.NoError(t, err)

	out, err := callTool(t, ctx, svc, "computer_list", `{}`)
	require.NoError(t, err)
	page := out.(mcptool.Page[computerResult])
	require.Len(t, page.Items, 1)
	listed := page.Items[0]
	assert.Equal(t, id, listed.ID)
	require.NotNil(t, listed.Setup)
	assert.Nil(t, listed.Setup.ConfirmedAt)
	require.NotNil(t, listed.MCPToken)
	assert.Equal(t, minted.ID, listed.MCPToken.ID)
	raw, err := json.Marshal(page)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), minted.Token, "a list never carries the token")
	assert.NotContains(t, string(raw), "tunnel", "a computer paired through a tunnel shows nothing of it")
}

func TestComputerList_OneComputerNamesItsT3Projects(t *testing.T) {
	t.Parallel()
	failing := false
	exch := &fakeExchanger{result: harness.PairResult{BearerToken: "b"}, version: "0.0.34"}
	exch.ListProjectsFn = func(context.Context, harness.Session) ([]harness.Project, error) {
		if failing {
			return nil, errors.New("dial tcp: connection refused")
		}
		return []harness.Project{{ID: "t3-app", Title: "App", Path: "/home/alice/app"}}, nil
	}
	svc := newTestService(newFakeRepo(), exch)
	ctx := actorCtx(t, "u1")
	c, err := pairAt(svc, ctx, "u1", harness.KindT3Code, "Home", "https://h.example.com", "tok")
	require.NoError(t, err)

	out, err := callTool(t, ctx, svc, "computer_list", `{"id": "`+c.ID+`"}`)
	require.NoError(t, err)
	assert.Equal(t, []harness.Project{{ID: "t3-app", Title: "App", Path: "/home/alice/app"}}, out.(mcptool.Page[computerResult]).Items[0].T3Projects)

	failing = true
	out, err = callTool(t, ctx, svc, "computer_list", `{"id": "`+c.ID+`"}`)
	require.NoError(t, err, "an unreachable harness still returns the computer")
	one := out.(mcptool.Page[computerResult]).Items[0]
	assert.Empty(t, one.T3Projects)
	assert.NotContains(t, one.T3ProjectsError, "refused", "the harness's raw error stays in the log")
}

// TestComputerSetupRun_NeedsATokenItsPersonMinted: an agent's setup reuses the token the computer has and mints none, so
// the first setup, and one after the token was revoked, are its person's (ADR 0567).
func TestComputerSetupRun_NeedsATokenItsPersonMinted(t *testing.T) {
	t.Parallel()
	f := newSetupFixture(t)
	agent, setup := actorCtx(t, "u1"), `{"computer_id": "`+f.computer.ID+`"}`
	overMCP := identity.WithActor(t.Context(), identity.Actor{ID: "u1", Session: true, MCP: true})

	for _, ctx := range []context.Context{agent, overMCP, t.Context()} {
		_, err := f.svc.StartSetup(ctx, "u1", f.computer.ID, nil, nil, "", nil)
		require.ErrorIs(t, err, errMintOnOwnDevice)
	}
	assert.Empty(t, f.tokens.active)

	f.start(t)
	first, err := f.svc.GetMCPToken(t.Context(), "u1", f.computer.ID)
	require.NoError(t, err)
	_, err = callTool(t, agent, f.svc, "computer_setup_run", setup)
	require.NoError(t, err, "a computer already set up keeps being set up by an agent")
	f.svc.setupRuns.Wait()
	again, err := f.svc.GetMCPToken(t.Context(), "u1", f.computer.ID)
	require.NoError(t, err)
	assert.Equal(t, first.ID, again.ID)

	replaced, err := f.svc.MintMCPToken(identitytest.OwnDevice(onDevice(t)), "u1", f.computer.ID)
	require.NoError(t, err)
	_, err = callTool(t, agent, f.svc, "computer_setup_run", setup)
	require.NoError(t, err, "nor does Replace lock an agent out")
	f.svc.setupRuns.Wait()
	again, err = f.svc.GetMCPToken(t.Context(), "u1", f.computer.ID)
	require.NoError(t, err)
	assert.Equal(t, replaced.ID, again.ID, "setup writes the replaced token, and mints none")

	require.NoError(t, f.svc.RevokeMCPToken(t.Context(), "u1", f.computer.ID))
	_, err = callTool(t, agent, f.svc, "computer_setup_run", setup)
	require.ErrorIs(t, err, errMintOnOwnDevice)
	f.start(t)
}

func TestComputerSetupRun_EveryProviderOrOneWithItsModel(t *testing.T) {
	t.Parallel()
	f := newSetupFixture(t)
	f.start(t)
	ctx := actorCtx(t, "u1")

	out, err := callTool(t, ctx, f.svc, "computer_setup_run", `{"computer_id": "`+f.computer.ID+`", "models": {"codex": "gpt-mini"}}`)
	require.NoError(t, err)
	run := out.(*SetupRun)
	assert.Equal(t, []SetupProvider{{Provider: "codex", Name: "Codex", Model: "gpt-mini"}, {Provider: "claudeagent", Name: "Claude"}}, run.Providers)
	f.svc.setupRuns.Wait()
	assert.True(t, f.finished(t, run.RunID).Confirmed, "the confirm sessions confirmed through computer_setup_update")

	out, err = callTool(t, ctx, f.svc, "computer_setup_run", `{"computer_id": "`+f.computer.ID+`", "providers": ["claudeagent"]}`)
	require.NoError(t, err)
	assert.Equal(t, []SetupProvider{{Provider: "claudeagent", Name: "Claude"}}, out.(*SetupRun).Providers)
	f.svc.setupRuns.Wait()

	out, err = callTool(t, ctx, f.svc, "computer_setup_run", `{"computer_id": "`+f.computer.ID+`", "provider": "codex", "model": "gpt-big"}`)
	require.NoError(t, err)
	assert.Equal(t, []SetupProvider{{Provider: "codex", Name: "Codex", Model: "gpt-big"}}, out.(*SetupRun).Providers)
	f.svc.setupRuns.Wait()
}

func TestComputerMCPToken_CreateIsRefusedAndDeleteRevokesIt(t *testing.T) {
	t.Parallel()
	svc, _, tokens := newTokenService(t)
	ctx := actorCtx(t, "u1")

	_, err := callTool(t, ctx, svc, "computer_mcp_token_create", `{"computer_id": "c1"}`)
	require.ErrorIs(t, err, errMintOnOwnDevice)
	minted, err := svc.MintMCPToken(identitytest.OwnDevice(onDevice(t)), "u1", "c1")
	require.NoError(t, err)

	out, err := callTool(t, ctx, svc, "computer_mcp_token_delete", `{"computer_id": "c1"}`)
	require.NoError(t, err)
	assert.Equal(t, mcptool.Gone(minted.ID), out)
	assert.Equal(t, []string{minted.ID}, tokens.revoked)

	_, err = callTool(t, ctx, svc, "computer_mcp_token_delete", `{"computer_id": "c1"}`)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestConfirmInstructions_NameOnlyToolsThatExist(t *testing.T) {
	t.Parallel()
	svc, _ := newSetupService(t)
	names := map[string]bool{}
	for _, tool := range MCPTools(svc) {
		names[tool.Name] = true
	}
	prompt := setupPrompt{ComputerID: "c1", Driver: "codex"}
	for _, instructions := range []string{confirmInstructions(prompt), skillsUpdateInstructions(prompt)} {
		named := regexp.MustCompile("`((?:computer|skill)_[a-z_]+)`").FindAllStringSubmatch(instructions, -1)
		require.NotEmpty(t, named)
		for _, m := range named {
			assert.True(t, names[m[1]], "a setup session is told to call %s", m[1])
		}
	}
}

func TestSkillGet(t *testing.T) {
	t.Parallel()
	call := skillGetTool().Call

	_, err := call(t.Context(), json.RawMessage(`{}`))
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	_, err = call(t.Context(), json.RawMessage(`{"name":"nexul-memroy"}`))
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	assert.Contains(t, err.Error(), "nexul-memory", "a miss names the skills that exist")

	out, err := call(t.Context(), json.RawMessage(`{"name":"nexul-memory"}`))
	require.NoError(t, err)
	got := out.(skillResult)
	assert.Equal(t, shipped.NexulMemory.Version, got.Version)
	assert.Equal(t, shipped.NexulMemory.Content, got.Content)
	assert.Equal(t, shipped.NexulMemory.Paths(), got.Paths)
	assert.Equal(t, shipped.SetVersion, got.SkillsVersion)

	out, err = call(t.Context(), json.RawMessage(`{"name":"nexul-triage"}`))
	require.NoError(t, err)
	assert.Equal(t, shipped.NexulTriage.Content, out.(skillResult).Content)
}
