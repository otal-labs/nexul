package pairing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/redact"
	shipped "github.com/otal-labs/nexul/internal/platform/skills"
)

type fakeInstance struct {
	url string
	err error
}

func (f fakeInstance) GetInstanceURL(context.Context) (string, error) { return f.url, f.err }

// setupBus records every ephemeral frame the setup turns publish.
type setupBus struct {
	mu     sync.Mutex
	frames []SetupTurnActivityEvent
}

func (b *setupBus) Publish(_ context.Context, topic string, payload any) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if topic == TopicSetupTurnActivity {
		b.frames = append(b.frames, payload.(SetupTurnActivityEvent))
	}
	return nil
}

// setupFixture pairs a computer listing Codex twice, then Claude; its fake harness plays the agent confirming through the use-cases.
type setupFixture struct {
	svc      *Service
	repo     *fakeRepo
	exch     *fakeExchanger
	tokens   *fakeTokens
	bus      *setupBus
	computer *Computer

	mu          sync.Mutex
	titles      []string
	prompts     []string
	models      []string
	projects    []string
	fail        map[string]harness.Update
	skipConfirm map[string]bool
	// started closes when a session with a title in hold starts; that session never ends on its own.
	hold        map[string]chan struct{}
	interrupted int
}

var setupDrivers = map[string]string{"codex-main": "codex", "codex-2": "codex", "claude": "claudeAgent", "pi": "pi"}

func newSetupFixture(t *testing.T) *setupFixture {
	t.Helper()
	repo := newFakeRepo()
	exch := &fakeExchanger{result: harness.PairResult{BearerToken: "secret", ExpiresIn: 30 * 24 * time.Hour}}
	exch.ListProvidersFn = func(context.Context, harness.Session) ([]harness.Provider, error) {
		return []harness.Provider{
			{ID: "codex-main", Driver: "codex", Name: "Codex"},
			{ID: "codex-2", Driver: "codex", Name: "Codex (work)"},
			{ID: "claude", Driver: "claudeAgent", Name: "Claude"},
		}, nil
	}
	exch.ListProjectsFn = func(context.Context, harness.Session) ([]harness.Project, error) {
		return []harness.Project{{ID: "t3-home", Title: "Home"}}, nil
	}
	var clockMu sync.Mutex
	now := testNow
	f := &setupFixture{repo: repo, exch: exch, tokens: newFakeTokens(), bus: &setupBus{}, fail: map[string]harness.Update{}, skipConfirm: map[string]bool{}, hold: map[string]chan struct{}{}}
	f.svc = NewService(Config{
		Repo: repo, Harnesses: registry(exch), EncryptionKey: testEncKey, Tokens: f.tokens, Bus: f.bus,
		Instance: fakeInstance{url: "https://nexul.example.com/app"},
		Now: func() time.Time {
			clockMu.Lock()
			defer clockMu.Unlock()
			now = now.Add(time.Second)
			return now
		},
	})
	exch.StartTurnFn = f.startTurn
	exch.InterruptFn = func(context.Context, harness.Target) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.interrupted++
		return nil
	}
	c, err := pairAt(f.svc, t.Context(), "u1", harness.KindT3Code, "Laptop", "https://laptop.example.com", "tok")
	require.NoError(t, err)
	f.computer = c
	return f
}

// startTurn is the agent: it reports a step carrying the prompt, and a check session confirms through the use-cases.
func (f *setupFixture) startTurn(ctx context.Context, target harness.Target, title string, prompts harness.TurnPrompts) (harness.StartResult, error) {
	f.mu.Lock()
	f.titles = append(f.titles, title)
	f.prompts = append(f.prompts, prompts.Full)
	model := target.Provider + "=" + target.Model
	for _, o := range target.ModelOptions {
		model += fmt.Sprintf(" %s:%v", o.ID, o.Value)
	}
	f.models = append(f.models, model)
	f.projects = append(f.projects, target.ProjectID)
	last, failing := f.fail[title]
	skip := f.skipConfirm[title]
	started, held := f.hold[title]
	f.mu.Unlock()
	updates := make(chan harness.Update, 4)
	updates <- harness.Update{Activity: &harness.Activity{Kind: harness.ActivityToolCall, Tool: "bash", Summary: "writing the config", Detail: prompts.Full}}
	if held {
		close(started)
		return harness.StartResult{SessionID: "s-" + title, Updates: updates}, nil
	}
	if !failing && !skip && (strings.HasPrefix(title, "Nexul setup check") || strings.HasPrefix(title, "Nexul skills update")) {
		if err := f.confirmAsPrompted(ctx, setupDrivers[target.Provider], prompts.Full); err != nil {
			return harness.StartResult{}, err
		}
	}
	updates <- harness.Update{Snapshot: &harness.Snapshot{MessageID: "m1", Text: "All set."}}
	if !failing {
		last = harness.Update{Terminal: &harness.TurnResult{State: harness.TurnDone}}
	}
	updates <- last
	close(updates)
	return harness.StartResult{SessionID: "s-" + title, Updates: updates}, nil
}

// promptedVersion is the skills_version a skills update's instructions tell the agent to report.
var promptedVersion = regexp.MustCompile(`skills_version "([0-9a-f]+)"`)

// confirmAsPrompted calls computer_setup_update with the arguments the confirm or skills update session's instructions spell out.
func (f *setupFixture) confirmAsPrompted(ctx context.Context, driver, prompt string) error {
	if !strings.Contains(prompt, "`computer_setup_update` with computer_id") {
		return nil
	}
	tools := MCPTools(f.svc)
	update := tools[slices.IndexFunc(tools, func(tool mcptool.Tool) bool { return tool.Name == "computer_setup_update" })]
	ctx = identity.WithActor(ctx, identity.Actor{ID: "u1"})
	if m := promptedVersion.FindStringSubmatch(prompt); m != nil {
		_, err := update.Call(ctx, json.RawMessage(fmt.Sprintf(`{"computer_id":%q,"confirmed":true,"skills_version":%q}`, f.computer.ID, m[1])))
		return err
	}
	args := fmt.Sprintf(`{"computer_id":%q,"provider":%q,"confirmed":true,"skills":["tdd","nexul-memory"]}`, f.computer.ID, driver)
	if _, err := update.Call(ctx, json.RawMessage(args)); err != nil {
		return err
	}
	if !strings.Contains(prompt, "confirm the computer itself") {
		return nil
	}
	_, err := update.Call(ctx, json.RawMessage(fmt.Sprintf(`{"computer_id":%q,"confirmed":true}`, f.computer.ID)))
	return err
}

func (f *setupFixture) sessionTitles() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.titles...)
}

// turns returns runID's saved turns keyed by provider.
func (f *setupFixture) turns(runID string) map[string]SetupTurn {
	f.repo.mu.Lock()
	defer f.repo.mu.Unlock()
	out := map[string]SetupTurn{}
	for _, turn := range f.repo.turns {
		if turn.RunID == runID {
			out[turn.Provider] = turn
		}
	}
	return out
}

func (f *setupFixture) outboxTopic(topic string) []eventbus.OutboxEvent {
	f.repo.mu.Lock()
	defer f.repo.mu.Unlock()
	var out []eventbus.OutboxEvent
	for _, e := range f.repo.outbox {
		if e.Topic == topic {
			out = append(out, e)
		}
	}
	return out
}

func (f *setupFixture) finished(t *testing.T, runID string) SetupFinishedEvent {
	t.Helper()
	for _, e := range f.outboxTopic(TopicSetupFinished) {
		if p := e.Payload.(SetupFinishedEvent); p.RunID == runID {
			return p
		}
	}
	require.FailNow(t, "no finished event for run "+runID)
	return SetupFinishedEvent{}
}

// resolveForPlay is a play's own gated resolution, once the user has picked a chat folder to run it in.
func (f *setupFixture) resolveForPlay(t *testing.T, provider string) error {
	t.Helper()
	chat := "t3-home"
	_, err := f.svc.UpdateComputer(t.Context(), "u1", f.computer.ID, ComputerPatch{ChatProjectID: &chat})
	require.NoError(t, err)
	_, err = f.svc.ResolveTargetOverride(t.Context(), "u1", "", f.computer.ID, provider, "", nil)
	return err
}

func (f *setupFixture) start(t *testing.T) *SetupRun {
	t.Helper()
	run, err := f.svc.StartSetup(onDevice(t), "u1", f.computer.ID, nil, nil, "", nil)
	require.NoError(t, err)
	f.svc.setupRuns.Wait()
	return run
}

func TestStartSetup_FreshComputer_ConfirmsEveryProviderAndAPlayRuns(t *testing.T) {
	t.Parallel()
	f := newSetupFixture(t)

	run := f.start(t)

	assert.Equal(t, []SetupProvider{{Provider: "codex", Name: "Codex"}, {Provider: "claudeagent", Name: "Claude"}}, run.Providers, "one turn per driver, in the harness's order")
	assert.ElementsMatch(t, []string{"Nexul setup: Codex", "Nexul setup check: Codex", "Nexul setup: Claude", "Nexul setup check: Claude"}, f.sessionTitles(), "the providers run side by side")
	turns := f.turns(run.RunID)
	require.Len(t, turns, 2)
	for _, turn := range turns {
		assert.Equal(t, SetupTurnConfirmed, turn.State)
		assert.Equal(t, "Confirmed with 2 skills", turn.Status)
		assert.NotNil(t, turn.EndedAt)
	}
	finished := f.finished(t, run.RunID)
	assert.True(t, finished.Confirmed)
	assert.Equal(t, []SetupTurnOutcome{{Provider: "codex", State: SetupTurnConfirmed, Status: "Confirmed with 2 skills"}, {Provider: "claudeagent", State: SetupTurnConfirmed, Status: "Confirmed with 2 skills"}}, finished.Providers)
	assert.Len(t, f.outboxTopic(TopicSetupTurnChanged), 6, "running, checking, and the end state per provider")

	for _, provider := range []string{"codex-main", "claude"} {
		require.NoError(t, f.resolveForPlay(t, provider), "the gate lets %s run once setup confirmed it", provider)
	}
}

func TestStartSetup_ProviderVersion_GatesOnlyPiBelowItsFirstMCPRelease(t *testing.T) {
	t.Parallel()
	const refusal = "Update Pi to 0.99 or later; earlier Pi has no MCP client"
	tests := []struct {
		name    string
		id      string
		driver  string
		version string
		blocked bool
	}{
		{"pi before MCP", "pi", "pi", "0.98.3", true},
		{"pi first MCP release", "pi", "pi", "0.99.0", false},
		{"pi 1.0", "pi", "pi", "1.0.1", false},
		{"pi version unknown", "pi", "pi", "", false},
		{"another provider on a low minor", "codex-main", "codex", "0.53.0", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newSetupFixture(t)
			f.exch.ListProvidersFn = func(context.Context, harness.Session) ([]harness.Provider, error) {
				return []harness.Provider{{ID: tt.id, Driver: tt.driver, Name: tt.driver, Version: tt.version}}, nil
			}

			run := f.start(t)

			turn := f.turns(run.RunID)[tt.driver]
			if tt.blocked {
				assert.Equal(t, SetupTurnFailed, turn.State)
				assert.Equal(t, refusal, turn.Status)
				assert.Empty(t, f.sessionTitles(), "no session starts for a provider that cannot take the steps")
				return
			}
			assert.Equal(t, SetupTurnConfirmed, turn.State)
			assert.Len(t, f.sessionTitles(), 2, "prepare and check sessions both ran")
		})
	}
}

func TestStartSetup_Instructions_EveryConfirmSessionConfirmsTheComputer(t *testing.T) {
	t.Parallel()
	f := newSetupFixture(t)
	f.start(t)

	prompts := f.promptsByTitle()
	require.Len(t, prompts, 4)
	codexPrepare, codexCheck := prompts["Nexul setup: Codex"], prompts["Nexul setup check: Codex"]
	assert.Regexp(t, `Bearer dep_\d{43}`, codexPrepare)
	assert.Contains(t, codexPrepare, "https://nexul.example.com/mcp")
	assert.Contains(t, codexPrepare, "[mcp_servers.nexul]")
	assert.Contains(t, prompts["Nexul setup: Claude"], "Edit ~/.claude.json")
	assert.Contains(t, codexPrepare, "name: nexul-memory")
	assert.Contains(t, codexPrepare, "move it into place with one rename", "turns side by side never see a half-copied skill")
	assert.Contains(t, codexCheck, "confirm the computer itself")
	assert.Contains(t, prompts["Nexul setup check: Claude"], "confirm the computer itself")
	assert.NotContains(t, codexPrepare, "computer_setup_update", "the prepare session cannot reach Nexul's MCP server yet")
	assert.Contains(t, prompts["Nexul setup check: Claude"], `provider "claudeAgent"`)
}

func TestStartSetup_Transcript_IsSavedAndStreamedWithoutTheToken(t *testing.T) {
	t.Parallel()
	f := newSetupFixture(t)
	run := f.start(t)

	for _, turn := range f.turns(run.RunID) {
		require.NotEmpty(t, turn.Transcript)
		for _, a := range turn.Transcript {
			assert.NotContains(t, a.Detail, "dep_0", "the prompt the step echoed carried the token")
		}
		assert.Contains(t, turn.Transcript[0].Detail, redact.Placeholder)
		assert.Equal(t, "All set.", turn.Transcript[len(turn.Transcript)-1].Detail, "the reply closes each session's transcript")
	}
	f.bus.mu.Lock()
	defer f.bus.mu.Unlock()
	require.NotEmpty(t, f.bus.frames)
	assert.Equal(t, "writing the config", f.bus.frames[0].Status)
	assert.Equal(t, run.RunID, f.bus.frames[0].RunID)
}

func TestStartSetup_OneProviderFails_OthersConfirmAndItRetriesAlone(t *testing.T) {
	t.Parallel()
	f := newSetupFixture(t)
	f.fail["Nexul setup: Codex"] = harness.Update{Terminal: &harness.TurnResult{State: harness.TurnError, LastError: "npx: command not found"}}

	run := f.start(t)

	turns := f.turns(run.RunID)
	assert.Equal(t, SetupTurnFailed, turns["codex"].State)
	assert.Equal(t, "npx: command not found", turns["codex"].Status)
	assert.Equal(t, SetupTurnConfirmed, turns["claudeagent"].State)
	assert.True(t, f.finished(t, run.RunID).Confirmed, "the confirmed provider confirmed the computer")
	err := f.resolveForPlay(t, "codex-main")
	var nc *NotConfiguredError
	require.ErrorAs(t, err, &nc)
	assert.Equal(t, ReasonSetupRequired, nc.Reason)

	delete(f.fail, "Nexul setup: Codex")
	before := len(f.sessionTitles())
	retry, err := f.svc.RetrySetupProvider(t.Context(), "u1", f.computer.ID, "Codex", "", nil, "")
	require.NoError(t, err)
	f.svc.setupRuns.Wait()

	assert.Equal(t, []SetupProvider{{Provider: "codex", Name: "Codex"}}, retry.Providers)
	assert.Equal(t, []string{"Nexul setup: Codex", "Nexul setup check: Codex"}, f.sessionTitles()[before:], "only the failed provider runs again")
	assert.Equal(t, SetupTurnConfirmed, f.turns(retry.RunID)["codex"].State)
	assert.Empty(t, f.tokens.revoked, "the retry reuses the token the other providers already hold")
	require.NoError(t, f.resolveForPlay(t, "codex-main"))
}

func TestStopSetupProvider_EndsTheRunningTurnAsStoppedAndLeavesTheOthersRunning(t *testing.T) {
	f := newSetupFixture(t)
	started := make(chan struct{})
	f.hold["Nexul setup: Claude"] = started

	err := f.svc.StopSetupProvider(t.Context(), "u1", f.computer.ID, "claudeAgent")
	require.ErrorIs(t, err, apperrs.ErrInvalid, "nothing runs yet")

	run, err := f.svc.StartSetup(onDevice(t), "u1", f.computer.ID, nil, nil, "", nil)
	require.NoError(t, err)
	<-started
	require.ErrorIs(t, f.svc.StopSetupProvider(t.Context(), "u2", f.computer.ID, "claudeAgent"), apperrs.ErrNotFound, "only the computer's owner stops its setup")
	require.NoError(t, f.svc.StopSetupProvider(t.Context(), "u1", f.computer.ID, "claudeAgent"))
	f.svc.setupRuns.Wait()

	turns := f.turns(run.RunID)
	assert.Equal(t, SetupTurnFailed, turns["claudeagent"].State)
	assert.Equal(t, "Stopped", turns["claudeagent"].Status)
	assert.Equal(t, SetupTurnConfirmed, turns["codex"].State, "the other provider's turn ran on")
	assert.Equal(t, 1, f.interrupted, "the stopped session is interrupted on the computer")
	require.ErrorIs(t, f.svc.StopSetupProvider(t.Context(), "u1", f.computer.ID, "claudeAgent"), apperrs.ErrInvalid, "a finished turn has nothing to stop")
}

func TestForgetSetupProvider_RemovesOnlyAProviderT3CodeNoLongerLists(t *testing.T) {
	f := newSetupFixture(t)
	run, err := f.svc.StartSetup(onDevice(t), "u1", f.computer.ID, nil, nil, "", nil)
	require.NoError(t, err)
	f.svc.setupRuns.Wait()
	require.Equal(t, SetupTurnConfirmed, f.turns(run.RunID)["claudeagent"].State)

	err = f.svc.ForgetSetupProvider(t.Context(), "u1", f.computer.ID, "claudeAgent")
	require.ErrorIs(t, err, apperrs.ErrInvalid, "T3 Code still lists Claude")

	f.exch.ListProvidersFn = func(context.Context, harness.Session) ([]harness.Provider, error) {
		return []harness.Provider{{ID: "codex-main", Driver: "codex", Name: "Codex"}}, nil
	}
	require.ErrorIs(t, f.svc.ForgetSetupProvider(t.Context(), "u2", f.computer.ID, "claudeAgent"), apperrs.ErrNotFound, "only the owner")
	require.NoError(t, f.svc.ForgetSetupProvider(t.Context(), "u1", f.computer.ID, "claudeAgent"))

	setup, err := f.svc.GetSetup(t.Context(), "u1", f.computer.ID)
	require.NoError(t, err)
	assert.False(t, slices.ContainsFunc(setup.Providers, func(p ProviderSetup) bool { return p.Provider == "claudeagent" }), "its confirmation is gone")
	assert.False(t, slices.ContainsFunc(setup.Turns, func(t SetupTurnSummary) bool { return t.Provider == "claudeagent" }), "its turns are gone")
	assert.True(t, slices.ContainsFunc(setup.Turns, func(t SetupTurnSummary) bool { return t.Provider == "codex" }), "the other provider keeps its own")
}

func TestStartSetup_Rerun_ReverifiesWithoutReplacingTheToken(t *testing.T) {
	t.Parallel()
	f := newSetupFixture(t)
	f.start(t)
	first, err := f.svc.GetMCPToken(t.Context(), "u1", f.computer.ID)
	require.NoError(t, err)

	run := f.start(t)

	second, err := f.svc.GetMCPToken(t.Context(), "u1", f.computer.ID)
	require.NoError(t, err)
	assert.Equal(t, first.ID, second.ID, "the providers' configs keep a working token")
	assert.Empty(t, f.tokens.revoked)
	assert.True(t, f.finished(t, run.RunID).Confirmed)
	for _, provider := range []string{"codex-main", "claude"} {
		require.NoError(t, f.resolveForPlay(t, provider))
	}
}

func TestStartSetup_TokenRevokedSinceLastRun_MintsAFreshOne(t *testing.T) {
	t.Parallel()
	f := newSetupFixture(t)
	f.start(t)
	require.NoError(t, f.svc.RevokeMCPToken(t.Context(), "u1", f.computer.ID))

	f.start(t)

	token, err := f.svc.GetMCPToken(t.Context(), "u1", f.computer.ID)
	require.NoError(t, err)
	require.NotNil(t, token)
	assert.Equal(t, "pat-2", token.ID)
}

func TestStartSetup_StaleConfirmation_DoesNotCountForThisTurn(t *testing.T) {
	t.Parallel()
	f := newSetupFixture(t)
	f.start(t)
	f.skipConfirm["Nexul setup check: Codex"] = true

	run := f.start(t)

	codex := f.turns(run.RunID)["codex"]
	assert.Equal(t, SetupTurnFailed, codex.State, "a confirmation from an earlier run is not this turn's evidence")
	assert.Equal(t, "The turn ended without confirming Codex", codex.Status)
}

func TestStartSetup_SessionFailures_FailTheProvider(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		script      func(*setupFixture)
		status      string
		interrupted int
	}{
		{"a question stops the unattended turn", func(f *setupFixture) {
			f.fail["Nexul setup: Claude"] = harness.Update{Question: &harness.Question{RequestID: "q1"}}
		}, "The agent stopped to ask a question; setup runs unattended", 1},
		{"an interrupted turn without an error", func(f *setupFixture) {
			f.fail["Nexul setup check: Claude"] = harness.Update{Terminal: &harness.TurnResult{State: harness.TurnInterrupted}}
		}, "The setup turn ended interrupted", 0},
		{"the stream closes without a result", func(f *setupFixture) {
			f.fail["Nexul setup: Claude"] = harness.Update{Approval: &harness.Approval{Kind: "exec"}}
		}, "The harness closed the setup turn without a result", 0},
		{"the harness refuses to start", func(f *setupFixture) {
			start := f.exch.StartTurnFn
			f.exch.StartTurnFn = func(ctx context.Context, target harness.Target, title string, prompts harness.TurnPrompts) (harness.StartResult, error) {
				if target.Provider == "claude" {
					return harness.StartResult{}, errBoom
				}
				return start(ctx, target, title, prompts)
			}
		}, "Could not start the setup turn: boom", 0},
		{"no project to run in, and making one fails", func(f *setupFixture) {
			f.exch.ListProjectsFn = func(context.Context, harness.Session) ([]harness.Project, error) { return nil, nil }
			f.exch.CreateProjectFn = func(context.Context, harness.Session, string, string) (harness.Project, error) {
				return harness.Project{}, errBoom
			}
		}, "make a folder for setup on Laptop: create nexul-chat on Laptop: boom", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newSetupFixture(t)
			tt.script(f)
			run := f.start(t)
			claude := f.turns(run.RunID)["claudeagent"]
			assert.Equal(t, SetupTurnFailed, claude.State)
			assert.Contains(t, claude.Status, tt.status)
			codexConfirmed := f.turns(run.RunID)["codex"].State == SetupTurnConfirmed
			assert.Equal(t, codexConfirmed, f.finished(t, run.RunID).Confirmed, "any confirmed provider confirms the computer")
			if codexConfirmed {
				require.NoError(t, f.resolveForPlay(t, "codex-main"), "a failed provider never locks out a confirmed one")
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			assert.Equal(t, tt.interrupted, f.interrupted)
		})
	}
}

func TestStartSetup_ErrorPaths(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		script  func(*setupFixture)
		call    func(context.Context, *setupFixture) error
		wantErr error
	}{
		{"another user's computer", nil, func(ctx context.Context, f *setupFixture) error {
			_, err := f.svc.StartSetup(ctx, "u2", f.computer.ID, nil, nil, "", nil)
			return err
		}, apperrs.ErrNotFound},
		{"no instance url", func(f *setupFixture) { f.svc.instance = fakeInstance{} }, nil, apperrs.ErrInvalid},
		{"instance url unreadable", func(f *setupFixture) { f.svc.instance = fakeInstance{err: errBoom} }, nil, errBoom},
		{"instance url not wired", func(f *setupFixture) { f.svc.instance = nil }, nil, apperrs.ErrFatal},
		{"harness offline", func(f *setupFixture) {
			f.exch.ListProvidersFn = func(context.Context, harness.Session) ([]harness.Provider, error) { return nil, errBoom }
		}, nil, errBoom},
		{"harness lists no provider", func(f *setupFixture) {
			f.exch.ListProvidersFn = func(context.Context, harness.Session) ([]harness.Provider, error) { return nil, nil }
		}, nil, apperrs.ErrInvalid},
		{"retry a provider the harness does not list", nil, func(ctx context.Context, f *setupFixture) error {
			_, err := f.svc.RetrySetupProvider(ctx, "u1", f.computer.ID, "grok", "", nil, "")
			return err
		}, apperrs.ErrInvalid},
		{"run limited to a provider the harness does not list", nil, func(ctx context.Context, f *setupFixture) error {
			_, err := f.svc.StartSetup(ctx, "u1", f.computer.ID, nil, nil, "", []string{"claudeagent", "grok"})
			return err
		}, apperrs.ErrInvalid},
		{"retry without a provider", nil, func(ctx context.Context, f *setupFixture) error {
			_, err := f.svc.RetrySetupProvider(ctx, "u1", f.computer.ID, " ", "", nil, "")
			return err
		}, apperrs.ErrInvalid},
		{"token mint fails", func(f *setupFixture) { f.tokens.mintErr = errBoom }, nil, errBoom},
		{"token store fails", nil, func(ctx context.Context, f *setupFixture) error {
			_, err := f.svc.setupToken(ctx, Computer{ID: "missing", UserID: "u1", Name: "Ghost"})
			return err
		}, apperrs.ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newSetupFixture(t)
			if tt.script != nil {
				tt.script(f)
			}
			call := tt.call
			if call == nil {
				call = func(ctx context.Context, f *setupFixture) error {
					_, err := f.svc.StartSetup(ctx, "u1", f.computer.ID, nil, nil, "", nil)
					return err
				}
			}
			require.ErrorIs(t, call(onDevice(t), f), tt.wantErr)
			f.svc.setupRuns.Wait()
			assert.Empty(t, f.sessionTitles(), "a refused start runs no turn")
			assert.True(t, f.svc.claimSetup(f.computer.ID, []string{"codex", "claudeagent"}), "a refused start leaves the computer free")
		})
	}
}

func TestStartSetup_WhileRunning_IsAConflict(t *testing.T) {
	t.Parallel()
	f := newSetupFixture(t)
	release := make(chan struct{})
	start := f.exch.StartTurnFn
	f.exch.StartTurnFn = func(ctx context.Context, target harness.Target, title string, prompts harness.TurnPrompts) (harness.StartResult, error) {
		<-release
		return start(ctx, target, title, prompts)
	}
	_, err := f.svc.StartSetup(onDevice(t), "u1", f.computer.ID, nil, nil, "", nil)
	require.NoError(t, err)

	_, err = f.svc.RetrySetupProvider(t.Context(), "u1", f.computer.ID, "codex", "", nil, "")
	require.ErrorIs(t, err, apperrs.ErrConflict)

	close(release)
	f.svc.setupRuns.Wait()
	_, err = f.svc.StartSetup(onDevice(t), "u1", f.computer.ID, nil, nil, "", nil)
	require.NoError(t, err, "a finished run frees the computer")
	f.svc.setupRuns.Wait()
}

func TestStartSetup_Providers_RunSideBySideAndEachFreesItsOwnDriver(t *testing.T) {
	t.Parallel()
	f := newSetupFixture(t)
	claudeStarted, releaseCodex := make(chan struct{}), make(chan struct{})
	var once sync.Once
	start := f.exch.StartTurnFn
	f.exch.StartTurnFn = func(ctx context.Context, target harness.Target, title string, prompts harness.TurnPrompts) (harness.StartResult, error) {
		if target.Provider == "claude" {
			once.Do(func() { close(claudeStarted) })
		}
		if title == "Nexul setup: Codex" {
			<-claudeStarted
			<-releaseCodex
		}
		return start(ctx, target, title, prompts)
	}
	run, err := f.svc.StartSetup(onDevice(t), "u1", f.computer.ID, nil, nil, "", nil)
	require.NoError(t, err)
	<-claudeStarted

	require.Eventually(t, func() bool { return f.turns(run.RunID)["claudeagent"].State == SetupTurnConfirmed }, 5*time.Second, 5*time.Millisecond,
		"Claude finishes while Codex is still in its first session")
	_, err = f.svc.RetrySetupProvider(t.Context(), "u1", f.computer.ID, "codex", "", nil, "")
	require.ErrorIs(t, err, apperrs.ErrConflict, "the running driver stays claimed")
	rerun, err := f.svc.RetrySetupProvider(t.Context(), "u1", f.computer.ID, "claudeAgent", "", nil, "")
	require.NoError(t, err, "a finished driver can run again beside the one still running")

	close(releaseCodex)
	f.svc.setupRuns.Wait()
	assert.Equal(t, SetupTurnConfirmed, f.turns(rerun.RunID)["claudeagent"].State)
	finished := f.finished(t, run.RunID)
	assert.ElementsMatch(t, []SetupTurnOutcome{
		{Provider: "codex", State: SetupTurnConfirmed, Status: "Confirmed with 2 skills"},
		{Provider: "claudeagent", State: SetupTurnConfirmed, Status: "Confirmed with 2 skills"},
	}, finished.Providers, "the run reports once, after its last provider ends")
	f.tokens.mu.Lock()
	defer f.tokens.mu.Unlock()
	assert.Equal(t, 1, f.tokens.seq, "the rerun reuses the run's token")
	assert.Empty(t, f.tokens.revoked, "no turn's token was revoked under it")
}

func TestSetupTurn_SaveFailure_IsLoggedAndTheRunCarriesOn(t *testing.T) {
	t.Parallel()
	f := newSetupFixture(t)
	f.start(t)
	f.repo.mu.Lock()
	f.repo.saveErr = errBoom
	f.repo.mu.Unlock()

	_, err := f.svc.StartSetup(onDevice(t), "u1", f.computer.ID, nil, nil, "", nil)
	require.NoError(t, err)
	f.svc.setupRuns.Wait()
	assert.Len(t, f.sessionTitles(), 8, "every session still ran")
}

func TestSetupHandlers_StartAndRetry(t *testing.T) {
	t.Parallel()
	f := newSetupFixture(t)
	routes := NewHandler(f.svc).Routes()

	rec := doRequest(routes, http.MethodPost, "/api/pairing/computers/"+f.computer.ID+"/setup/runs", "u1", nil)
	require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"run_id"`)
	f.svc.setupRuns.Wait()

	rec = doRequest(routes, http.MethodPost, "/api/pairing/computers/"+f.computer.ID+"/setup/providers/claudeAgent/retry", "u1", nil)
	require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"provider":"claudeagent"`)
	f.svc.setupRuns.Wait()

	rec = doRequest(routes, http.MethodPost, "/api/pairing/computers/"+f.computer.ID+"/setup/runs", "u1", map[string]any{"folder": "/nowhere"})
	assert.Equal(t, http.StatusBadRequest, rec.Code, "a folder no project opens is refused up front")

	rec = doRequest(routes, http.MethodPost, "/api/pairing/computers/"+f.computer.ID+"/setup/runs", "u2", nil)
	assert.Equal(t, http.StatusNotFound, rec.Code, "only the owner starts a computer's setup")
	rec = doRequest(routes, http.MethodPost, "/api/pairing/computers/"+f.computer.ID+"/setup/providers/grok/retry", "u1", nil)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestStartSetup_Folder_RunsEveryTurnInTheProjectThatOpensIt(t *testing.T) {
	t.Parallel()
	f := newSetupFixture(t)
	f.exch.ListProjectsFn = func(context.Context, harness.Session) ([]harness.Project, error) {
		return []harness.Project{{ID: "t3-gone", Title: "Gone", Path: "/home/me/gone"}, {ID: "t3-app", Title: "App", Path: "/home/me/app"}}, nil
	}

	run, err := f.svc.StartSetup(onDevice(t), "u1", f.computer.ID, nil, nil, " /home/me/app ", nil)
	require.NoError(t, err)
	assert.Equal(t, "/home/me/app", run.Folder)
	f.svc.setupRuns.Wait()

	f.mu.Lock()
	defer f.mu.Unlock()
	require.NotEmpty(t, f.projects)
	for _, id := range f.projects {
		assert.Equal(t, "t3-app", id, "no turn falls back to the first project")
	}
}

func TestStartSetup_Folder_NoProjectOpensIt_ListsTheFoldersThatDo(t *testing.T) {
	t.Parallel()
	f := newSetupFixture(t)
	f.exch.ListProjectsFn = func(context.Context, harness.Session) ([]harness.Project, error) {
		return []harness.Project{{ID: "t3-app", Title: "App", Path: "/home/me/app"}}, nil
	}

	_, err := f.svc.StartSetup(onDevice(t), "u1", f.computer.ID, nil, nil, "/home/me/missing", nil)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.Contains(t, err.Error(), "/home/me/app")

	_, err = f.svc.RetrySetupProvider(t.Context(), "u1", f.computer.ID, "codex", "", nil, "/home/me/missing")
	require.ErrorIs(t, err, apperrs.ErrInvalid, "a retry checks the folder too")

	f.exch.ListProjectsFn = func(context.Context, harness.Session) ([]harness.Project, error) { return nil, errBoom }
	_, err = f.svc.StartSetup(onDevice(t), "u1", f.computer.ID, nil, nil, "/home/me/app", nil)
	require.ErrorIs(t, err, errBoom)
	f.mu.Lock()
	defer f.mu.Unlock()
	assert.Empty(t, f.titles, "nothing runs when the folder cannot be resolved")
}

func TestResolveSetupTurnTarget_NoLinkedProject_UsesTheHarnessFirstProject(t *testing.T) {
	t.Parallel()
	f := newSetupFixture(t)

	target, err := f.svc.ResolveSetupTurnTarget(t.Context(), "u1", f.computer.ID, "claude", "")
	require.NoError(t, err)
	assert.Equal(t, "t3-home", target.HarnessProjectID)
	assert.Equal(t, "claude", target.Provider)
	assert.Equal(t, "secret", target.Computer.BearerToken)

	f.exch.ListProjectsFn = func(context.Context, harness.Session) ([]harness.Project, error) { return nil, errBoom }
	_, err = f.svc.ResolveSetupTurnTarget(t.Context(), "u1", f.computer.ID, "claude", "")
	require.ErrorIs(t, err, errBoom)
}

func TestStartSetup_ComputerWithNoProject_MakesOneFolderAndKeepsItAsTheChatFolder(t *testing.T) {
	t.Parallel()
	f := newSetupFixture(t)
	var (
		mu      sync.Mutex
		created []string
		listed  []harness.Project
	)
	f.exch.ListProjectsFn = func(context.Context, harness.Session) ([]harness.Project, error) {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(listed), nil
	}
	f.exch.CreateProjectFn = func(_ context.Context, _ harness.Session, title, path string) (harness.Project, error) {
		mu.Lock()
		defer mu.Unlock()
		created = append(created, path)
		p := harness.Project{ID: "t3-" + title, Title: title, Path: path}
		listed = append(listed, p)
		return p, nil
	}

	run := f.start(t)

	assert.True(t, f.finished(t, run.RunID).Confirmed, "a fresh T3 Code with no project still finishes setup")
	assert.Equal(t, []string{"~/Code/nexul-chat"}, created, "two providers' turns at once make the folder once")
	f.mu.Lock()
	projects := slices.Clone(f.projects)
	f.mu.Unlock()
	require.NotEmpty(t, projects)
	for _, p := range projects {
		assert.Equal(t, "t3-nexul-chat", p, "every setup session runs in the folder setup made")
	}
	stored, err := f.repo.GetComputer(t.Context(), "u1", f.computer.ID)
	require.NoError(t, err)
	assert.Equal(t, "t3-nexul-chat", stored.ChatProjectID, "a chat outside any project has somewhere to run next")
}

func TestSetupInstructions_PerDriver(t *testing.T) {
	t.Parallel()
	tests := []struct {
		driver string
		name   string
		want   string
	}{
		{"claudeAgent", "Claude", "\"nexul\": { \"type\": \"http\", \"url\": \"https://n.example.com/mcp\", \"headers\": { \"Authorization\": \"Bearer dep_x\" } }"},
		{"codex", "Codex", "[mcp_servers.nexul]"},
		{"opencode", "OpenCode", "~/.config/opencode/opencode.json"},
		{"cursor", "Cursor", "~/.cursor/mcp.json"},
		{"pi", "Pi", "Edit ~/.pi/agent/mcp.json"},
		{"grok", "Grok", "Edit ~/.grok/config.toml so it has exactly one `[mcp_servers.nexul]` table"},
		{"antigravity", "Antigravity", "Add it to Antigravity's own user-level MCP configuration"},
	}
	for _, tt := range tests {
		t.Run(tt.driver, func(t *testing.T) {
			t.Parallel()
			p := setupPrompt{ComputerID: "c1", ComputerName: "Laptop", Driver: tt.driver, ProviderName: tt.name, MCPURL: "https://n.example.com/mcp", Token: "dep_x"}
			prepare := prepareInstructions(p)
			assert.Contains(t, prepare, tt.want)
			assert.NotContains(t, prepare, "mcp add", "the token never goes on a command line, where any local user can read it")
			assert.Contains(t, prepare, "~/.claude/skills/ and ~/.agents/skills/")
			confirm := confirmInstructions(p)
			for _, thirdParty := range []string{"npx", "mattpocock"} {
				assert.NotContains(t, prepare, thirdParty, "setup installs only Nexul's own skills")
				assert.NotContains(t, confirm, thirdParty, "and checks only those")
			}
			assert.Contains(t, prepare, "Verify that nexul-memory and nexul-triage each have a SKILL.md")
			assert.Contains(t, confirm, "each hold nexul-memory and nexul-triage")
			assert.Contains(t, prepare, "move it into place with one rename", "parallel setup turns never see a half-written skill")
			assert.True(t, strings.HasSuffix(prepare, shipped.NexulTriage.Content+"````\n"), "the last skill file closes the instructions whole")
			for _, skill := range []shipped.Skill{shipped.NexulMemory, shipped.NexulTriage} {
				assert.Contains(t, prepare, skill.Content, "every shipped skill is given whole")
				assert.Contains(t, prepare, "is not \""+skill.Version+"\"", "an outdated copy is rewritten, not kept")
			}
			assert.NotContains(t, prepare, "unless it already exists")
			assert.NotContains(t, confirm, "dep_x", "the confirm session never needs the token")
		})
	}
}

func TestMCPURLFor(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "https://n.example.com/mcp", mcpURLFor(" https://n.example.com/some/path "))
	assert.Equal(t, "http://localhost:8080/mcp", mcpURLFor("http://localhost:8080"))
	assert.Empty(t, mcpURLFor(""))
	assert.Empty(t, mcpURLFor("not a url"))
	assert.Empty(t, mcpURLFor("://bad"))
}

func TestSetupToken_UnreadableStoredCopy_MintsAFreshOne(t *testing.T) {
	t.Parallel()
	f := newSetupFixture(t)
	f.start(t)
	f.repo.mu.Lock()
	c := f.repo.computers[f.computer.ID]
	c.SetupMCPToken = "not-sealed"
	f.repo.computers[f.computer.ID] = c
	f.repo.mu.Unlock()

	f.start(t)

	assert.Equal(t, []string{"pat-1"}, f.tokens.revoked, "an unreadable copy is replaced, not fatal")
}

func TestGetSetup_Turns_ShowEachProviderNewestTurnOverHTTP(t *testing.T) {
	t.Parallel()
	f := newSetupFixture(t)
	f.fail["Nexul setup: Codex"] = harness.Update{Terminal: &harness.TurnResult{State: harness.TurnError, LastError: "npx: command not found"}}
	first := f.start(t)
	delete(f.fail, "Nexul setup: Codex")
	retry, err := f.svc.RetrySetupProvider(t.Context(), "u1", f.computer.ID, "codex", "", nil, "")
	require.NoError(t, err)
	f.svc.setupRuns.Wait()

	setup, err := f.svc.GetSetup(t.Context(), "u1", f.computer.ID)
	require.NoError(t, err)
	require.Len(t, setup.Turns, 2)
	assert.Equal(t, "claudeagent", setup.Turns[0].Provider)
	assert.Equal(t, first.RunID, setup.Turns[0].RunID, "a retry leaves the other provider's turn in view")
	assert.Equal(t, SetupTurnConfirmed, setup.Turns[0].State)
	assert.Equal(t, "codex", setup.Turns[1].Provider)
	assert.Equal(t, retry.RunID, setup.Turns[1].RunID)
	assert.Equal(t, SetupTurnConfirmed, setup.Turns[1].State)
	assert.Equal(t, "Confirmed with 2 skills", setup.Turns[1].Status)
	assert.False(t, setup.Turns[1].UpdatedAt.IsZero())

	routes := NewHandler(f.svc).Routes()
	rec := doRequest(routes, http.MethodGet, "/api/pairing/computers/"+f.computer.ID+"/setup", "u1", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"run_id":"`+retry.RunID+`"`)
	assert.Contains(t, rec.Body.String(), `"updated_at":"`)
	assert.NotContains(t, rec.Body.String(), "Transcript", "the read never carries a transcript")
	rec = doRequest(routes, http.MethodGet, "/api/pairing/computers/"+f.computer.ID+"/setup", "u2", nil)
	assert.Equal(t, http.StatusNotFound, rec.Code, "only the owner reads a computer's setup turns")

	f.repo.mu.Lock()
	f.repo.listTurnsErr = errBoom
	f.repo.mu.Unlock()
	_, err = f.svc.GetSetup(t.Context(), "u1", f.computer.ID)
	require.ErrorIs(t, err, errBoom)
}

// promptsByTitle is each session's prompt keyed by its title, since providers run side by side in no fixed order.
func (f *setupFixture) promptsByTitle() map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]string{}
	for i, title := range f.titles {
		out[title] = f.prompts[i]
	}
	return out
}

func (f *setupFixture) sessionModels() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.models...)
}

func TestStartSetup_PickedModels_RunBothSessionsOnThemAndAreRecorded(t *testing.T) {
	t.Parallel()
	f := newSetupFixture(t)
	_, err := f.svc.SetDefaults(t.Context(), "u1", Defaults{Provider: "claude", Model: "claude-default"})
	require.NoError(t, err)

	options := map[string][]harness.OptionSetting{
		"codex":       {{ID: "reasoningEffort", Value: "high"}, {ID: "fastMode", Value: true}},
		"claudeAgent": {{ID: "effort", Value: "max"}},
	}
	run, err := f.svc.StartSetup(onDevice(t), "u1", f.computer.ID, map[string]string{"Codex": " gpt-mini ", "grok": "ignored"}, options, "", nil)
	require.NoError(t, err)
	f.svc.setupRuns.Wait()

	assert.Equal(t, []SetupProvider{
		{Provider: "codex", Name: "Codex", Model: "gpt-mini", ModelOptions: options["codex"]},
		{Provider: "claudeagent", Name: "Claude"},
	}, run.Providers)
	assert.ElementsMatch(t, []string{
		"codex-main=gpt-mini reasoningEffort:high fastMode:true", "codex-main=gpt-mini reasoningEffort:high fastMode:true", "claude=", "claude=",
	}, f.sessionModels(), "both sessions carry the picked options; an unpicked provider runs on its own default, never the pairing defaults' model")
	turns := f.turns(run.RunID)
	assert.Equal(t, "gpt-mini", turns["codex"].Model)
	assert.Empty(t, turns["claudeagent"].Model)
	for _, e := range f.outboxTopic(TopicSetupTurnChanged) {
		if p := e.Payload.(SetupTurnChangedEvent); p.Provider == "codex" && p.RunID == run.RunID {
			assert.Equal(t, "gpt-mini", p.Model)
		}
	}

	before := len(f.sessionModels())
	retry, err := f.svc.RetrySetupProvider(t.Context(), "u1", f.computer.ID, "claudeAgent", "claude-haiku", options["claudeAgent"], "")
	require.NoError(t, err)
	f.svc.setupRuns.Wait()
	assert.Equal(t, "claude-haiku", retry.Providers[0].Model)
	assert.Equal(t, []string{"claude=claude-haiku effort:max", "claude=claude-haiku effort:max"}, f.sessionModels()[before:])
	assert.Equal(t, "claude-haiku", f.turns(retry.RunID)["claudeagent"].Model)

	setup, err := f.svc.GetSetup(t.Context(), "u1", f.computer.ID)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"codex": "gpt-mini", "grok": "ignored"}, setup.Models, "the full run saved its picks; a retry never rewrites them")
	assert.Equal(t, options["codex"], setup.ModelOptions["codex"])
}

func TestSaveSetupChoices_CleansAndKeepsThemForTheNextOpen(t *testing.T) {
	t.Parallel()
	f := newSetupFixture(t)

	setup, err := f.svc.SaveSetupChoices(t.Context(), "u1", f.computer.ID, SetupChoices{
		Skipped:      []string{" Codex ", "codex"},
		Models:       map[string]string{"ClaudeAgent": " claude-opus-5-5 "},
		ModelOptions: map[string][]harness.OptionSetting{"ClaudeAgent": {{ID: "effort", Value: "high"}}, "codex": {}},
		Folder:       " /home/me/app ",
	})
	require.NoError(t, err)
	want := SetupChoices{
		Skipped:      []string{"codex"},
		Models:       map[string]string{"claudeagent": "claude-opus-5-5"},
		ModelOptions: map[string][]harness.OptionSetting{"claudeagent": {{ID: "effort", Value: "high"}}},
		Folder:       "/home/me/app",
	}
	assert.Equal(t, want, setup.SetupChoices)
	again, err := f.svc.GetSetup(t.Context(), "u1", f.computer.ID)
	require.NoError(t, err)
	assert.Equal(t, want, again.SetupChoices)
	assert.Empty(t, f.sessionTitles(), "saving runs nothing")

	_, err = f.svc.SaveSetupChoices(t.Context(), "u1", f.computer.ID, SetupChoices{ModelOptions: map[string][]harness.OptionSetting{"codex": {{ID: "effort", Value: 2.0}}}})
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	_, err = f.svc.SaveSetupChoices(t.Context(), "u2", f.computer.ID, SetupChoices{})
	require.ErrorIs(t, err, apperrs.ErrNotFound, "another user's computer is not found, never saved")
}

func TestSwitchedOffProvider_IsHiddenRefusedAndNeverTheDefault(t *testing.T) {
	t.Parallel()
	f := newSetupFixture(t)
	f.start(t)
	_, err := f.svc.SaveSetupChoices(t.Context(), "u1", f.computer.ID, SetupChoices{Skipped: []string{"codex"}})
	require.NoError(t, err)

	options, err := f.svc.ListProviders(t.Context(), "u1", f.computer.ID)
	require.NoError(t, err)
	byID := map[string]ProviderOption{}
	for _, o := range options {
		byID[o.ID] = o
	}
	assert.True(t, byID["codex-main"].Skipped, "the picker leaves it out")
	assert.True(t, byID["codex-main"].NeedsSetup, "a confirmed but switched-off provider is not runnable")
	assert.False(t, byID["claude"].Skipped)
	assert.False(t, byID["claude"].NeedsSetup)

	err = f.resolveForPlay(t, "codex-main")
	var nc *NotConfiguredError
	require.ErrorAs(t, err, &nc)
	assert.Equal(t, ReasonSetupRequired, nc.Reason)
	assert.Equal(t, "@Agent can't use Codex on Laptop: it's switched off. Switch it on in its setup in Settings → Computers.", err.Error())

	target, err := f.svc.ResolveTargetOverride(t.Context(), "u1", "", f.computer.ID, "", "", nil)
	require.NoError(t, err)
	assert.Equal(t, "claude", target.Provider, "the computer default skips the switched-off first provider")

	_, err = f.svc.SaveSetupChoices(t.Context(), "u1", f.computer.ID, SetupChoices{Skipped: []string{}})
	require.NoError(t, err)
	require.NoError(t, f.resolveForPlay(t, "codex-main"), "switching it back on keeps its confirmation")
}

func TestStartSetup_OnlyNamedProviders_RunsThoseAndRemembersTheRest(t *testing.T) {
	t.Parallel()
	f := newSetupFixture(t)

	run, err := f.svc.StartSetup(onDevice(t), "u1", f.computer.ID, nil, nil, "", []string{"ClaudeAgent"})
	require.NoError(t, err)
	f.svc.setupRuns.Wait()

	assert.Equal(t, []SetupProvider{{Provider: "claudeagent", Name: "Claude"}}, run.Providers)
	assert.Equal(t, []string{"Nexul setup: Claude", "Nexul setup check: Claude"}, f.sessionTitles(), "a left-out provider gets no turn")
	finished := f.finished(t, run.RunID)
	assert.True(t, finished.Confirmed, "the computer confirms from the providers that ran, not from every provider it lists")
	assert.Len(t, finished.Providers, 1)
	setup, err := f.svc.GetSetup(t.Context(), "u1", f.computer.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"codex"}, setup.Skipped)
	require.NoError(t, f.resolveForPlay(t, "claude"))
	require.Error(t, f.resolveForPlay(t, "codex-main"), "a skipped provider stays unconfirmed, so the gate still refuses it")

	_, err = f.svc.RetrySetupProvider(t.Context(), "u1", f.computer.ID, "codex", "", nil, "")
	require.NoError(t, err)
	f.svc.setupRuns.Wait()
	setup, err = f.svc.GetSetup(t.Context(), "u1", f.computer.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"codex"}, setup.Skipped, "retrying one provider never rewrites the choice")

	f.start(t)
	setup, err = f.svc.GetSetup(t.Context(), "u1", f.computer.ID)
	require.NoError(t, err)
	assert.Empty(t, setup.Skipped, "a run of every provider leaves none skipped")
}

func TestStartSetup_ToolCallUpdates_AreOneStep(t *testing.T) {
	t.Parallel()
	f := newSetupFixture(t)
	start := f.exch.StartTurnFn
	f.exch.StartTurnFn = func(ctx context.Context, target harness.Target, title string, prompts harness.TurnPrompts) (harness.StartResult, error) {
		res, err := start(ctx, target, title, prompts)
		if err != nil {
			return res, err
		}
		updates := make(chan harness.Update, 8)
		updates <- harness.Update{Activity: &harness.Activity{Kind: harness.ActivityToolCall, CallID: "call-" + title, Summary: "Ran command started"}}
		updates <- harness.Update{Activity: &harness.Activity{Kind: harness.ActivityToolResult, CallID: "call-" + title, Summary: "Ran command"}}
		for u := range res.Updates {
			updates <- u
		}
		close(updates)
		res.Updates = updates
		return res, nil
	}

	run := f.start(t)

	codex := f.turns(run.RunID)["codex"]
	var calls []string
	for _, a := range codex.Transcript {
		if a.CallID != "" {
			calls = append(calls, a.Summary)
		}
	}
	assert.Equal(t, []string{"Ran command", "Ran command"}, calls, "one step per tool call in each session, at its latest state")
	f.bus.mu.Lock()
	defer f.bus.mu.Unlock()
	var frames []SetupTurnActivityEvent
	for _, frame := range f.bus.frames {
		if frame.TurnID == codex.ID {
			frames = append(frames, frame)
		}
	}
	require.GreaterOrEqual(t, len(frames), 2)
	assert.Equal(t, "call-Nexul setup: Codex", frames[0].CallID)
	assert.Equal(t, frames[0].CallID, frames[1].CallID, "the live frames name the call, so the dialog updates its line")
	assert.Equal(t, []string{"tool_call", "tool_result"}, []string{frames[0].Kind, frames[1].Kind}, "the dialog spins an open call until its result lands")
}

func TestStartSetup_ClosedMessages_StreamAsTextStepsBetweenTheTools(t *testing.T) {
	t.Parallel()
	f := newSetupFixture(t)
	start := f.exch.StartTurnFn
	f.exch.StartTurnFn = func(ctx context.Context, target harness.Target, title string, prompts harness.TurnPrompts) (harness.StartResult, error) {
		res, err := start(ctx, target, title, prompts)
		if err != nil {
			return res, err
		}
		updates := make(chan harness.Update, 8)
		updates <- harness.Update{Snapshot: &harness.Snapshot{MessageID: "m0", Text: "I'll check", Streaming: true}}
		updates <- harness.Update{Snapshot: &harness.Snapshot{MessageID: "m0", Text: "I'll check both skill folders first."}}
		for u := range res.Updates {
			updates <- u
		}
		close(updates)
		res.Updates = updates
		return res, nil
	}

	run := f.start(t)

	var kinds []string
	for _, a := range f.turns(run.RunID)["codex"].Transcript {
		kinds = append(kinds, string(a.Kind)+":"+a.Summary)
	}
	session := []string{"text:I'll check both skill folders first.", "tool_call:writing the config", "text:All set."}
	assert.Equal(t, append(session, session...), kinds, "each closed message is a step where it was said in both Codex sessions, a streaming one is not")
	codexTurn := f.turns(run.RunID)["codex"].ID
	f.bus.mu.Lock()
	defer f.bus.mu.Unlock()
	var codexFrames []SetupTurnActivityEvent
	for _, frame := range f.bus.frames {
		if frame.TurnID == codexTurn {
			codexFrames = append(codexFrames, frame)
		}
	}
	require.GreaterOrEqual(t, len(codexFrames), 2)
	first, tool := codexFrames[0], codexFrames[1]
	assert.Equal(t, "I'll check both skill folders first.", first.Text, "a text frame carries the whole sentence for the prose")
	assert.False(t, first.At.IsZero())
	assert.Equal(t, "bash", tool.Tool, "the dialog tells a command from a tool by its name")
	assert.Empty(t, tool.Text, "a tool frame carries no prose")
}

func TestSetupHandlers_ProvidersChoice(t *testing.T) {
	t.Parallel()
	f := newSetupFixture(t)
	routes := NewHandler(f.svc).Routes()

	rec := doRequest(routes, http.MethodPost, "/api/pairing/computers/"+f.computer.ID+"/setup/runs", "u1", map[string]any{"providers": []string{"claudeagent"}})
	require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
	assert.JSONEq(t, `[{"provider":"claudeagent","name":"Claude"}]`, providersJSON(t, rec.Body.Bytes()))
	f.svc.setupRuns.Wait()

	rec = doRequest(routes, http.MethodPost, "/api/pairing/computers/"+f.computer.ID+"/setup/runs", "u1", map[string]any{"providers": []string{"grok"}})
	assert.Equal(t, http.StatusBadRequest, rec.Code, "a provider the computer does not list is refused")
}

func providersJSON(t *testing.T, body []byte) string {
	t.Helper()
	var run struct {
		Providers json.RawMessage `json:"providers"`
	}
	require.NoError(t, json.Unmarshal(body, &run))
	return string(run.Providers)
}

func TestSetupHandlers_ModelChoice(t *testing.T) {
	t.Parallel()
	f := newSetupFixture(t)
	routes := NewHandler(f.svc).Routes()

	rec := doRequest(routes, http.MethodPost, "/api/pairing/computers/"+f.computer.ID+"/setup/runs", "u1", map[string]any{"models": map[string]string{"codex": "gpt-mini"}})
	require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"model":"gpt-mini"`)
	f.svc.setupRuns.Wait()

	rec = doRequest(routes, http.MethodPost, "/api/pairing/computers/"+f.computer.ID+"/setup/providers/codex/retry", "u1", map[string]any{"model": "gpt-big"})
	require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"model":"gpt-big"`)
	f.svc.setupRuns.Wait()

	rec = doRequest(routes, http.MethodPost, "/api/pairing/computers/"+f.computer.ID+"/setup/runs", "u1", map[string]any{"models": "gpt-mini"})
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	rec = doRequest(routes, http.MethodPost, "/api/pairing/computers/"+f.computer.ID+"/setup/providers/codex/retry", "u1", map[string]any{"model": 7})
	assert.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestEndSetupTurnsAfterRestart_EndsWhatNobodyWatchesAndClosesItsRun(t *testing.T) {
	f := newSetupFixture(t)
	ended := testNow.Add(-time.Minute)
	seed := func(id, provider string, state SetupTurnState, endedAt *time.Time) {
		require.NoError(t, f.repo.SaveSetupTurn(t.Context(), SetupTurn{ID: id, RunID: "r1", ComputerID: f.computer.ID, UserID: "u1", Provider: provider,
			State: state, Status: string(state), Transcript: []harness.Activity{{Summary: "step"}}, StartedAt: testNow.Add(-time.Hour), EndedAt: endedAt}))
	}
	seed("t1", "codex", SetupTurnConfirmed, &ended)
	seed("t2", "claudeagent", SetupTurnRunning, nil)
	seed("t3", "pi", SetupTurnRunning, nil)

	require.NoError(t, f.svc.EndSetupTurnsAfterRestart(t.Context()))

	const reason = "Nexul restarted before this finished"
	turns := f.turns("r1")
	assert.Equal(t, &ended, turns["codex"].EndedAt, "a turn that had ended is left alone")
	for _, provider := range []string{"claudeagent", "pi"} {
		assert.Equal(t, SetupTurnFailed, turns[provider].State)
		assert.Equal(t, reason, turns[provider].Status)
		assert.NotNil(t, turns[provider].EndedAt)
		assert.Len(t, turns[provider].Transcript, 1, "its transcript stays")
	}
	assert.Len(t, f.outboxTopic(TopicSetupTurnChanged), 2, "open pages hear of both")
	require.Len(t, f.outboxTopic(TopicSetupFinished), 1, "the run ends once")
	assert.ElementsMatch(t, []SetupTurnOutcome{
		{Provider: "codex", State: SetupTurnConfirmed, Status: "confirmed"},
		{Provider: "claudeagent", State: SetupTurnFailed, Status: reason}, {Provider: "pi", State: SetupTurnFailed, Status: reason},
	}, f.finished(t, "r1").Providers)
}

func TestEndSetupTurnsAfterRestart_ListFails_ReturnsTheError(t *testing.T) {
	f := newSetupFixture(t)
	f.repo.listTurnsErr = errors.New("db down")
	require.ErrorContains(t, f.svc.EndSetupTurnsAfterRestart(t.Context()), "db down")
}

// A stopping server loses every computer before the setup turn's end, so what the turn says then is not how it ended.
func TestStartSetup_CutByTheServersShutdown_LeavesTheTurnForTheNextBoot(t *testing.T) {
	f := newSetupFixture(t)
	stopping := make(chan struct{})
	f.svc.SetShutdown(stopping)
	f.exch.StartTurnFn = func(context.Context, harness.Target, string, harness.TurnPrompts) (harness.StartResult, error) {
		return harness.StartResult{}, errors.New("T3 connection lost")
	}
	close(stopping)
	run := f.start(t)

	for _, turn := range f.turns(run.RunID) {
		assert.Equal(t, SetupTurnRunning, turn.State)
	}
	assert.Empty(t, f.outboxTopic(TopicSetupFinished))
	require.NoError(t, f.svc.EndSetupTurnsAfterRestart(t.Context()))
	for _, turn := range f.turns(run.RunID) {
		assert.Equal(t, "Nexul restarted before this finished", turn.Status)
	}
	assert.Len(t, f.outboxTopic(TopicSetupFinished), 1)
}

func TestStopSetupProvider_WhileItsSessionOpens_StopsTheAgentItMayHaveStarted(t *testing.T) {
	f := newSetupFixture(t)
	started, takenBack := make(chan harness.Target, 1), make(chan harness.Target, 1)
	f.exch.StartTurnFn = func(ctx context.Context, tgt harness.Target, _ string, _ harness.TurnPrompts) (harness.StartResult, error) {
		tgt.Opening("th-1")
		started <- tgt
		<-ctx.Done()
		return harness.StartResult{}, &harness.UnansweredError{Err: ctx.Err()}
	}
	f.exch.TakeBackFn = func(ctx context.Context, tgt harness.Target) (string, error) {
		takenBack <- tgt
		return "", ctx.Err()
	}
	run, err := f.svc.StartSetup(onDevice(t), "u1", f.computer.ID, nil, nil, "", []string{"claudeAgent"})
	require.NoError(t, err)
	prompt := <-started
	require.NoError(t, f.svc.StopSetupProvider(t.Context(), "u1", f.computer.ID, "claudeAgent"))
	f.svc.setupRuns.Wait()

	assert.Equal(t, "Stopped", f.turns(run.RunID)["claudeagent"].Status)
	got := <-takenBack
	assert.NotEmpty(t, prompt.TurnID)
	assert.Equal(t, []string{"th-1", prompt.TurnID}, []string{got.SessionID, got.TurnID})
}

// Two providers' first setups pressed at once each read the computer before either had a token: the second must take the
// first one's, or it revokes the token the first provider was just given.
func TestStartSetup_TwoProvidersPressedAtOnce_ShareOneToken(t *testing.T) {
	t.Parallel()
	f := newSetupFixture(t)
	list := f.exch.ListProvidersFn
	var both sync.WaitGroup
	both.Add(2)
	f.exch.ListProvidersFn = func(ctx context.Context, session harness.Session) ([]harness.Provider, error) {
		both.Done()
		both.Wait()
		return list(ctx, session)
	}
	var presses sync.WaitGroup
	for _, provider := range []string{"codex-main", "claude"} {
		presses.Go(func() {
			_, err := f.svc.StartSetup(onDevice(t), "u1", f.computer.ID, nil, nil, "", []string{provider})
			assert.NoError(t, err)
		})
	}
	presses.Wait()
	f.svc.setupRuns.Wait()
	assert.Empty(t, f.tokens.revoked, "neither press ends the token the other one writes")
}

// A setup that was going on while its computer was removed must not leave a token of a computer that is gone.
func TestDeleteComputer_WhileSetupMints_LeavesNoToken(t *testing.T) {
	t.Parallel()
	f := newSetupFixture(t)
	list := f.exch.ListProvidersFn
	f.exch.ListProvidersFn = func(ctx context.Context, session harness.Session) ([]harness.Provider, error) {
		assert.NoError(t, f.svc.DeleteComputer(ctx, "u1", f.computer.ID))
		return list(ctx, session)
	}
	_, err := f.svc.StartSetup(onDevice(t), "u1", f.computer.ID, nil, nil, "", nil)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	assert.Empty(t, f.tokens.active)
}

func TestStartSetup_APanicInOneTurn_EndsItAndFreesItsProvider(t *testing.T) {
	t.Parallel()
	f := newSetupFixture(t)
	turn := f.exch.StartTurnFn
	f.exch.StartTurnFn = func(ctx context.Context, target harness.Target, title string, prompts harness.TurnPrompts) (harness.StartResult, error) {
		if setupDrivers[target.Provider] == "codex" {
			panic("an odd frame")
		}
		return turn(ctx, target, title, prompts)
	}
	run := f.start(t)

	turns := f.turns(run.RunID)
	assert.Equal(t, SetupTurnFailed, turns["codex"].State)
	assert.NotNil(t, turns["codex"].EndedAt)
	assert.Equal(t, SetupTurnConfirmed, turns["claudeagent"].State)
	assert.Len(t, f.finished(t, run.RunID).Providers, 2, "the run's end is told")

	f.exch.StartTurnFn = turn
	again := f.start(t)
	assert.Equal(t, SetupTurnConfirmed, f.turns(again.RunID)["codex"].State, "its provider can run again")
}
