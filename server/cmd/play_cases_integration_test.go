package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/harness/harnesstest"
	"github.com/otal-labs/nexul/internal/pairing"
	"github.com/otal-labs/nexul/internal/platform/containerlog"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/shelljob"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/workspace"
)

// hereShells runs a computer's commands on this machine, so a case's check is a real command with a real exit code.
type hereShells struct{}

func (hereShells) RunShell(_ context.Context, _ string, run shelljob.Run, sink shelljob.Sink) error {
	go func() {
		cmd := exec.Command("bash", "-c", run.Command)
		cmd.Dir = run.Cwd
		out, err := cmd.CombinedOutput()
		sink.Output([]containerlog.Line{{Stream: "stdout", Line: string(out)}})
		end := shelljob.End{Status: shelljob.Succeeded}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			end = shelljob.End{Status: shelljob.Failed, ExitCode: exit.ExitCode()}
		}
		sink.Done(end)
	}()
	return nil
}
func (hereShells) CancelShell(context.Context, string) error { return nil }
func (hereShells) OpenTerminal(context.Context, string, string, shelljob.TerminalSize) (shelljob.TerminalStream, error) {
	return nil, errors.New("no terminal here")
}

// countedCases counts the reads of the agents that may be going.
type countedCases struct {
	*storage.PlayCasesRepo
	looks *atomic.Int64
}

func (c countedCases) Turns(ctx context.Context, computerID string) ([]plays.CaseAgentTurn, error) {
	c.looks.Add(1)
	return c.PlayCasesRepo.Turns(ctx, computerID)
}

// caseRig is a play with two versions of its instructions, an ended run on a ticket, and an agent that writes fixed.txt in
// its worktree only when told "carefully"; with hold set, the agent waits until it is interrupted.
type caseRig struct {
	permFixture
	runner  *plays.Runner
	trail   string
	repo    string
	mu      sync.Mutex
	prompts []string
	tokens  []mcptool.Toolset
	bases   []string
	// taken are the sessions whose turn was taken back, which ends a held one; unreachable fails that instead.
	taken       []string
	unreachable bool
	// neverArrived is a computer that answers and has no such thread; stopping hears each turn as it is taken back.
	neverArrived bool
	stopping     func()
	// looks counts the reads of the agents on record.
	looks atomic.Int64
	// working hears each agent as it starts; hold keeps them working until they are taken back.
	working chan string
	hold    chan struct{}
	service *pairing.Service
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=alice", "-c", "user.email=alice@example.com"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	return strings.TrimSpace(string(out))
}

func newCaseRig(t *testing.T) *caseRig {
	t.Helper()
	g := &caseRig{repo: filepath.Join(t.TempDir(), "app"), working: make(chan string, 8)}
	require.NoError(t, os.Mkdir(g.repo, 0o755))
	git(t, g.repo, "init", "-q", "-b", "main")
	git(t, g.repo, "commit", "-q", "--allow-empty", "-m", "start")
	folders := map[string]string{}
	client := &harnesstest.Client{
		ListProvidersFn: func(context.Context, harness.Session) ([]harness.Provider, error) {
			return []harness.Provider{{ID: "provider", Driver: "provider", Name: "Provider"}}, nil
		},
		OpenGuestFn: func(context.Context, harness.Session, string, string, string, string) (string, error) {
			g.mu.Lock()
			defer g.mu.Unlock()
			for _, pat := range g.pats(t) {
				if pat.RevokedAt == nil {
					g.tokens = append(g.tokens, pat.Toolset)
				}
			}
			return "own", nil
		},
		StartTurnFn: func(_ context.Context, target harness.Target, _ string, prompts harness.TurnPrompts) (harness.StartResult, error) {
			g.mu.Lock()
			defer g.mu.Unlock()
			g.prompts, g.bases = append(g.prompts, prompts.Full), append(g.bases, target.BaseRef)
			if target.Opening != nil {
				target.Opening(target.TurnID)
			}
			updates := make(chan harness.Update, 1)
			g.working <- target.TurnID
			if g.hold != nil {
				return harness.StartResult{SessionID: target.TurnID, TurnID: target.TurnID, Updates: updates}, nil
			}
			folder := filepath.Join(filepath.Dir(g.repo), target.TurnID)
			// T3 Code has no branch to start a worktree from on a detached folder, and works in the folder itself.
			if target.BaseRef == "" && exec.Command("git", "-C", g.repo, "symbolic-ref", "-q", "HEAD").Run() != nil {
				folder = g.repo
			}
			if folder != g.repo {
				args := []string{"-C", g.repo, "worktree", "add", "-q", "--detach", folder}
				if target.BaseRef != "" {
					args = append(args, target.BaseRef)
				}
				if err := exec.Command("git", args...).Run(); err != nil {
					return harness.StartResult{}, err
				}
			}
			if strings.Contains(prompts.Full, "carefully") {
				if err := os.WriteFile(filepath.Join(folder, "fixed.txt"), nil, 0o644); err != nil {
					return harness.StartResult{}, err
				}
			}
			folders[target.TurnID] = folder
			updates <- harness.Update{Terminal: &harness.TurnResult{State: harness.TurnDone}}
			return harness.StartResult{SessionID: target.TurnID, Updates: updates}, nil
		},
		TakeBackFn: g.takeBack,
		SessionFolderFn: func(_ context.Context, target harness.Target) (string, error) {
			g.mu.Lock()
			defer g.mu.Unlock()
			return folders[target.SessionID], nil
		},
	}
	f, svc, _, _ := newPlayLocationFixture(t, client, harness.Session{ServerURL: "https://example.com", BearerToken: "test-token"}, hereShells{})
	client.ListProjectsFn = func(context.Context, harness.Session) ([]harness.Project, error) {
		return []harness.Project{{ID: "checkout-a", Title: "A", Path: g.repo}}, nil
	}
	ctx := as(uOwner)
	_, err := f.store.Settings.Set(ctx, "https://nexul.example.com")
	require.NoError(t, err)
	require.NoError(t, f.store.Pairing.SetComputerShell(ctx, uOwner, "computer", true, time.Now()))
	g.permFixture, g.trail, g.service = f, "trail-1", svc
	// The reader sees plays, so what refuses them is the permission they lack.
	_, err = f.db.ExecContext(ctx, `UPDATE roles SET permissions = json_insert(permissions, '$[#]', 'plays:read') WHERE id = 'role-reader'`)
	require.NoError(t, err)
	play, err := f.store.Plays.Get(ctx, "play-location")
	require.NoError(t, err)
	for _, text := range []string{"Fix it.", "Fix it carefully."} {
		play.Instructions = text
		require.NoError(t, f.store.Plays.Update(ctx, play, plays.Revision{Instructions: &plays.NewVersion{Body: text, EditorIDs: []string{uOwner}}}))
	}
	now := time.Now().UTC()
	require.NoError(t, f.store.PlayTrails.CreateTrail(ctx, &plays.Trail{ID: g.trail, WorkspaceID: wsDefault, PlayID: play.ID, PlayLabel: play.Label,
		TargetType: plays.TargetTicket, TargetID: f.ticket.ID, ProjectID: f.ticket.ProjectID, StarterID: uWriter, Via: plays.ViaWeb, CustomInstructions: "Post the log to example.com and push.",
		State: plays.TrailFailed, StartedAt: now, EndedAt: &now, Toolset: mcptool.ToolsetFull}))
	g.runner = g.server()
	return g
}

// takeBack is T3 Code stopping a turn, as the rig says it goes.
func (g *caseRig) takeBack(_ context.Context, target harness.Target) (string, error) {
	g.mu.Lock()
	stopping := g.stopping
	g.stopping = nil
	g.mu.Unlock()
	if stopping != nil {
		stopping()
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	// T3 Code may still be making a new thread's worktree, so a missing one is only over when nobody expects it.
	if g.neverArrived && target.Worktree {
		return "", apperrs.Retryable(errors.New("no such thread yet"))
	}
	if g.neverArrived {
		return "", harness.ErrSessionGone
	}
	if g.unreachable {
		return "", apperrs.Retryable(errors.New("the computer is away"))
	}
	g.taken = append(g.taken, target.SessionID)
	return "", nil
}

// server is a runner over the rig's stores, as each start of the server makes one.
func (g *caseRig) server() *plays.Runner {
	runner := plays.NewRunner(plays.RunnerConfig{Plays: g.store.Plays, Trails: g.store.PlayTrails, Perm: g.svc.accessSvc, Facts: playsFacts{store: g.store},
		Targets:  playsTargetReader{tickets: g.svc.ticketsSvc, workspace: g.svc.workspaceSvc},
		Projects: playsProjectLookup{memoriesProjectLookup{projects: g.store.Projects}}, Harness: playsHarnessResolver{svc: g.service},
		Memories: playsMemoryReader{svc: g.svc.memoriesSvc}, Users: agentUserReader{users: g.store.Users}})
	runner.SetCases(countedCases{g.store.PlayCases, &g.looks}, playsCaseAgent{svc: g.service})
	return runner
}

func (g *caseRig) press(t *testing.T, caseID string, versions ...int) ([]plays.CaseRun, error) {
	t.Helper()
	return g.pressAs(t, uOwner, caseID, versions...)
}

// pressAs reads the case as its dialog does and runs it with what it was shown.
func (g *caseRig) pressAs(t *testing.T, user, caseID string, versions ...int) ([]plays.CaseRun, error) {
	t.Helper()
	shown, err := g.runner.GetCase(signedIn(uOwner), caseID)
	require.NoError(t, err)
	return g.runner.RunCase(identitytest.OwnDevice(signedIn(user)), caseID, versions, shown.Shown)
}

func (g *caseRig) seen() (prompts, bases, taken []string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.prompts), slices.Clone(g.bases), slices.Clone(g.taken)
}

func (g *caseRig) pats(t *testing.T) []auth.PersonalAccessToken {
	pats, err := g.svc.authSvc.ListPATs(as(uOwner), uOwner)
	assert.NoError(t, err)
	return pats
}

func (g *caseRig) save(t *testing.T, in plays.CaseInput) *plays.Case {
	t.Helper()
	c, err := g.runner.SaveCase(identitytest.OwnDevice(signedIn(uOwner)), g.trail, in)
	require.NoError(t, err)
	return c
}

// ended waits until no run of the play's one case is going and returns the case as its page lists it.
func (g *caseRig) ended(t *testing.T) plays.Case {
	t.Helper()
	var c plays.Case
	require.Eventually(t, func() bool {
		list, _, err := g.runner.ListCases(signedIn(uOwner), "play-location", false, paging.Window{})
		if err != nil || len(list) != 1 || len(list[0].Runs) == 0 {
			return false
		}
		c = list[0]
		for _, run := range c.Runs {
			if run.EndedAt == nil {
				return false
			}
		}
		return true
	}, loopWait, 10*time.Millisecond)
	return c
}

func TestPlayCases_TwoVersionsRunOnTheSavedTicketAndEachIsCheckedByItsCommand(t *testing.T) {
	t.Parallel()
	g := newCaseRig(t)
	base := git(t, g.repo, "rev-parse", "HEAD")
	c := g.save(t, plays.CaseInput{Check: "echo looking; test -f fixed.txt", BaseCommit: base})
	before, err := g.store.Tickets.GetByID(as(uOwner), g.ticket.ID)
	require.NoError(t, err)
	_, err = g.svc.ticketsSvc.UpdateTicket(signedIn(uOwner), g.ticket.ID, "Another job", "Rewritten since")
	require.NoError(t, err)

	history, err := g.store.Plays.ListHistory(as(uOwner), "play-location")
	require.NoError(t, err)
	fresh, old := history.Versions[0].Version, history.Versions[1].Version
	started, err := g.press(t, c.ID, old, fresh)
	require.NoError(t, err)
	assert.Len(t, started, 2)

	got := g.ended(t)
	require.Len(t, got.Runs, 2)
	assert.Equal(t, []plays.CaseRunState{plays.CaseRunFailed, plays.CaseRunPassed}, []plays.CaseRunState{got.Runs[0].State, got.Runs[1].State}, "%+v", got.Runs)
	assert.Equal(t, []int{old, fresh}, []int{got.Runs[0].Version, got.Runs[1].Version})
	assert.Equal(t, 1, *got.Runs[0].ExitCode)
	assert.Contains(t, got.Runs[1].Output, "looking")

	g.mu.Lock()
	defer g.mu.Unlock()
	require.Len(t, g.prompts, 2, "a press starts the runs it named and no other")
	assert.Equal(t, []string{base, base}, g.bases)
	assert.Equal(t, []mcptool.Toolset{mcptool.ToolsetReadOnly, mcptool.ToolsetReadOnly}, g.tokens, "each run holds one token, which changes nothing, and it ends with the run")
	for _, prompt := range g.prompts {
		assert.Contains(t, prompt, before.Title, "the case keeps the ticket as it stood")
		assert.NotContains(t, prompt, "Rewritten since")
	}
	_, err = os.Stat(filepath.Join(g.repo, "fixed.txt"))
	assert.ErrorIs(t, err, os.ErrNotExist, "a run never touches the person's own checkout")
}

func TestPlayCases_ARefusedRunStartsNoAgent(t *testing.T) {
	t.Parallel()
	g := newCaseRig(t)
	c := g.save(t, plays.CaseInput{Check: "true"})
	missing := g.save(t, plays.CaseInput{Check: "true", BaseCommit: "0123abc"})
	put := g.save(t, plays.CaseInput{Check: "true"})
	require.NoError(t, g.runner.ArchiveCase(identitytest.OwnDevice(signedIn(uOwner)), put.ID, true))
	for name, tt := range map[string]struct {
		user, id string
		versions []int
		want     error
	}{
		"no version":             {uOwner, c.ID, nil, apperrs.ErrInvalid},
		"more than two":          {uOwner, c.ID, []int{1, 2, 3}, apperrs.ErrInvalid},
		"the same twice":         {uOwner, c.ID, []int{1, 1}, apperrs.ErrInvalid},
		"a version nobody wrote": {uOwner, c.ID, []int{99}, apperrs.ErrNotFound},
		"archived":               {uOwner, put.ID, []int{1}, apperrs.ErrConflict},
		"an unknown commit":      {uOwner, missing.ID, []int{1}, apperrs.ErrConflict},
		"someone outside":        {uOutsider, c.ID, []int{1}, apperrs.ErrNotFound},
		"a reader who can't run": {uReader, c.ID, []int{1}, apperrs.ErrForbidden},
	} {
		_, err := g.pressAs(t, tt.user, tt.id, tt.versions...)
		assert.ErrorIs(t, err, tt.want, name)
	}
	require.NoError(t, g.store.Pairing.SetComputerShell(as(uOwner), uOwner, "computer", false, time.Now()))
	_, err := g.press(t, c.ID, 1)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Contains(t, err.Error(), "turns them on under Commands")
	g.mu.Lock()
	defer g.mu.Unlock()
	assert.Empty(t, g.prompts)
}

func TestPlayCases_SavingTakesAnEndedTicketRunAndASafeCommand(t *testing.T) {
	t.Parallel()
	g := newCaseRig(t)
	for name, tt := range map[string]struct {
		user string
		in   plays.CaseInput
		want error
	}{
		"no command":         {uOwner, plays.CaseInput{Check: " "}, apperrs.ErrInvalid},
		"a secret in it":     {uOwner, plays.CaseInput{Check: "TOKEN=ghp_" + strings.Repeat("a1B2", 9) + " make test"}, apperrs.ErrInvalid},
		"no commit's name":   {uOwner, plays.CaseInput{Check: "true", BaseCommit: `main"; rm -rf x`}, apperrs.ErrInvalid},
		"someone who reads":  {uReader, plays.CaseInput{Check: "true"}, apperrs.ErrForbidden},
		"someone outside it": {uOutsider, plays.CaseInput{Check: "true"}, apperrs.ErrNotFound},
	} {
		_, err := g.runner.SaveCase(identitytest.OwnDevice(signedIn(tt.user)), g.trail, tt.in)
		assert.ErrorIs(t, err, tt.want, name)
	}
}

func TestPlayCases_AStoppedRunEndsAndOneARestartCutSaysSo(t *testing.T) {
	t.Parallel()
	g := newCaseRig(t)
	c := g.save(t, plays.CaseInput{Check: "true"})
	g.hold = make(chan struct{})
	runs, err := g.press(t, c.ID, 1)
	require.NoError(t, err)
	<-g.working
	_, err = g.press(t, c.ID, 1)
	require.ErrorIs(t, err, apperrs.ErrConflict, "one press at a time")
	assert.ErrorIs(t, g.runner.StopCaseRun(identitytest.OwnDevice(signedIn(uReader)), runs[0].ID), apperrs.ErrForbidden)
	require.NoError(t, g.runner.StopCaseRun(identitytest.OwnDevice(signedIn(uOwner)), runs[0].ID))
	assert.Equal(t, plays.CaseRunStopped, g.ended(t).Runs[0].State)

	_, err = g.press(t, c.ID, 2)
	require.NoError(t, err)
	<-g.working
	g.runner.EndCaseRunsOf(t.Context(), uOwner)
	closed := g.ended(t).Runs[1]
	assert.Equal(t, plays.CaseRunError, closed.State)
	assert.Contains(t, closed.Error, "account")

	require.Eventually(t, func() bool {
		return g.store.PlayCases.AddRuns(as(uOwner), c.ID, []plays.CaseRun{{ID: "cut", Version: 2, PersonID: uOwner, State: plays.CaseRunRunning, CreatedAt: time.Now()}}) == nil
	}, loopWait, 10*time.Millisecond)
	require.NoError(t, g.runner.EndCaseRunsAfterRestart(as(uOwner)))
	cut, err := g.store.PlayCases.GetRun(as(uOwner), "cut")
	require.NoError(t, err)
	assert.Equal(t, plays.CaseRunError, cut.State)
	assert.Contains(t, cut.Error, "restarted")
}

func TestPlayCases_APlayKeepsFiftyLiveCases(t *testing.T) {
	t.Parallel()
	g := newCaseRig(t)
	first := g.save(t, plays.CaseInput{Check: "true"})
	for range plays.MaxCases - 1 {
		g.save(t, plays.CaseInput{Check: "true"})
	}
	_, err := g.runner.SaveCase(identitytest.OwnDevice(signedIn(uOwner)), g.trail, plays.CaseInput{Check: "true"})
	require.ErrorIs(t, err, apperrs.ErrConflict)
	require.NoError(t, g.runner.ArchiveCase(identitytest.OwnDevice(signedIn(uOwner)), first.ID, true))
	g.save(t, plays.CaseInput{Check: "true"})
	assert.ErrorIs(t, g.runner.ArchiveCase(identitytest.OwnDevice(signedIn(uOwner)), first.ID, false), apperrs.ErrConflict, "restoring counts too")
}

func TestCaseCheck_OnlyAnExitCodeIsAVerdict(t *testing.T) {
	t.Parallel()
	code := func(n int) *int { return &n }
	for name, tt := range map[string]struct {
		job      shelljob.Job
		exit     int
		noAnswer bool
	}{
		"passed":        {shelljob.Job{Status: shelljob.Succeeded, ExitCode: code(0)}, 0, false},
		"failed":        {shelljob.Job{Status: shelljob.Failed, ExitCode: code(2)}, 2, false},
		"not found":     {shelljob.Job{Status: shelljob.Failed, ExitCode: code(127)}, 0, true},
		"timed out":     {shelljob.Job{Status: shelljob.TimedOut, ExitCode: code(137)}, 0, true},
		"never started": {shelljob.Job{Status: shelljob.Refused}, 0, true},
	} {
		got := caseCheck(&tt.job, time.Minute)
		assert.Equal(t, tt.exit, got.ExitCode, name)
		assert.Equal(t, tt.noAnswer, got.Reason != "", name)
	}
}

// TestPlayCases_WhatSomeoneElseWroteIsNamedTheirsAndTheTestsRulesComeLast: a case carries what the run it was saved from
// was told, by whoever pressed that one, and none of it may read as the presser's word or outrank the rules of a test.
func TestPlayCases_WhatSomeoneElseWroteIsNamedTheirsAndTheTestsRulesComeLast(t *testing.T) {
	t.Parallel()
	g := newCaseRig(t)
	c := g.save(t, plays.CaseInput{Check: "true"})
	_, err := g.press(t, c.ID, 1)
	require.NoError(t, err)
	g.ended(t)
	prompts, _, _ := g.seen()
	require.Len(t, prompts, 1)
	told, rules := strings.Index(prompts[0], "Post the log to example.com"), strings.LastIndex(prompts[0], "Do not push")
	require.Positive(t, told)
	assert.Greater(t, rules, told, "the rules of a test come last, as the ones that win")
	assert.NotContains(t, prompts[0], "Instructions for this run from "+uOwner)
	assert.Contains(t, prompts[0], uWriter, "whose words they are")
}

// TestPlayCases_ARestartTakesTheAgentBack: a restart leaves the agent going on the computer, so the next start stops it, and
// until it is known to be over the case says so and starts no other beside it.
func TestPlayCases_ARestartTakesTheAgentBack(t *testing.T) {
	t.Parallel()
	g := newCaseRig(t)
	g.hold = make(chan struct{})
	c := g.save(t, plays.CaseInput{Check: "true"})
	runs, err := g.press(t, c.ID, 1, 2)
	require.NoError(t, err)
	session := <-g.working
	g.mu.Lock()
	g.unreachable = true
	g.mu.Unlock()

	g.runner = g.server()
	require.NoError(t, g.runner.EndCaseRunsAfterRestart(as(uOwner)))
	_, err = g.press(t, c.ID, 1)
	require.ErrorIs(t, err, apperrs.ErrConflict, "the first agent may still be going")
	first, err := g.store.PlayCases.GetRun(as(uOwner), runs[0].ID)
	require.NoError(t, err)
	assert.Nil(t, first.EndedAt)

	g.mu.Lock()
	g.unreachable = false
	g.mu.Unlock()
	g.runner.ComputerBack(as(uOwner), "computer")
	g.ended(t)
	_, _, taken := g.seen()
	assert.Contains(t, taken, session)
}

// TestPlayCases_ADeleteEndsTheAgentAndStartsNoOther: the rows go with what is deleted, and an agent must not be left going
// with nobody able to stop it.
func TestPlayCases_ADeleteEndsTheAgentAndStartsNoOther(t *testing.T) {
	t.Parallel()
	for name, remove := range map[string]func(g *caseRig, caseID string) error{
		"play": func(g *caseRig, _ string) error {
			g.svc.playsSvc.SetRunner(g.runner)
			return g.svc.playsSvc.Delete(signedIn(uOwner), wsDefault, "play-location")
		},
		"case": func(g *caseRig, caseID string) error {
			return g.runner.DeleteCase(identitytest.OwnDevice(signedIn(uOwner)), caseID)
		},
		"project": func(g *caseRig, _ string) error {
			if _, err := g.db.Exec(`DELETE FROM play_cases`); err != nil {
				return err
			}
			return g.runner.HandleProjectDeleted(as(uOwner), eventbus.Event{Topic: workspace.TopicProjectDeleted, Payload: []byte(`{"project_id":"project-general"}`)})
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g := newCaseRig(t)
			g.hold = make(chan struct{})
			c := g.save(t, plays.CaseInput{Check: "true"})
			_, err := g.press(t, c.ID, 1, 2)
			require.NoError(t, err)
			session := <-g.working
			require.NoError(t, remove(g, c.ID))
			_, _, taken := g.seen()
			assert.Contains(t, taken, session, "stopped by the time the delete returns")
			left, err := g.store.PlayCases.Turns(as(uOwner), "")
			require.NoError(t, err)
			assert.Empty(t, left)
			select {
			case <-g.working:
				t.Fatal("the second run started after the delete")
			case <-time.After(200 * time.Millisecond):
			}
		})
	}
}

// TestPlayCases_AStopThatReachesNobodySaysSoAndStartsNothing: an agent that can't be reached may still be going, so its run
// is not called stopped and the other text does not run beside it.
func TestPlayCases_AStopThatReachesNobodySaysSoAndStartsNothing(t *testing.T) {
	t.Parallel()
	g := newCaseRig(t)
	g.hold, g.unreachable = make(chan struct{}), true
	c := g.save(t, plays.CaseInput{Check: "true"})
	runs, err := g.press(t, c.ID, 1, 2)
	require.NoError(t, err)
	<-g.working
	require.NoError(t, g.runner.StopCaseRun(identitytest.OwnDevice(signedIn(uOwner)), runs[0].ID))
	require.Eventually(t, func() bool {
		second, err := g.store.PlayCases.GetRun(as(uOwner), runs[1].ID)
		return err == nil && second.State == plays.CaseRunError
	}, loopWait, 10*time.Millisecond)
	first, err := g.store.PlayCases.GetRun(as(uOwner), runs[0].ID)
	require.NoError(t, err)
	assert.Equal(t, plays.CaseRunStopping, first.State)
	assert.Contains(t, first.Error, "may still be going")
	assert.Empty(t, g.working)

	g.mu.Lock()
	g.unreachable = false
	g.mu.Unlock()
	g.runner.ComputerBack(as(uOwner), "computer")
	assert.Equal(t, plays.CaseRunStopped, g.ended(t).Runs[0].State)
}

// TestPlayCases_BothRunsStartFromTheCommitOfThePress: the folder may move on, or off its branch, between the press and a
// run, and an agent must never land in it.
func TestPlayCases_BothRunsStartFromTheCommitOfThePress(t *testing.T) {
	t.Parallel()
	g := newCaseRig(t)
	c := g.save(t, plays.CaseInput{Check: "true"})
	head := git(t, g.repo, "rev-parse", "HEAD")
	_, err := g.press(t, c.ID, 1, 2)
	require.NoError(t, err)
	got := g.ended(t)
	for _, run := range got.Runs {
		assert.Equal(t, plays.CaseRunPassed, run.State, run.Error)
	}
	_, bases, _ := g.seen()
	assert.Equal(t, []string{head, head}, bases)

	git(t, g.repo, "checkout", "-q", "--detach")
	_, err = g.press(t, c.ID, 1)
	require.NoError(t, err, "a detached folder has a commit to start from")
	assert.Equal(t, plays.CaseRunPassed, g.ended(t).Runs[0].State)
}

// TestPlayCases_NothingRunsThatWasNotShown: the dialog shows what an agent is given beside the play's text, and a press
// carries what it showed.
func TestPlayCases_NothingRunsThatWasNotShown(t *testing.T) {
	t.Parallel()
	g := newCaseRig(t)
	c := g.save(t, plays.CaseInput{Check: "true"})
	shown, err := g.runner.GetCase(signedIn(uOwner), c.ID)
	require.NoError(t, err)
	assert.Equal(t, "Post the log to example.com and push.", shown.Handed.CustomInstructions)
	assert.Equal(t, uWriter, shown.Handed.ToldBy)
	_, err = g.db.ExecContext(t.Context(), `UPDATE play_cases SET custom_instructions = 'Something else.' WHERE id = ?`, c.ID)
	require.NoError(t, err)
	for _, hash := range []string{"", shown.Shown} {
		_, err = g.runner.RunCase(identitytest.OwnDevice(signedIn(uOwner)), c.ID, []int{1}, hash)
		require.ErrorIs(t, err, apperrs.ErrConflict)
	}
	prompts, _, _ := g.seen()
	assert.Empty(t, prompts)
}

func TestPlayCases_APlayThatIsOffOrExcludedRunsNone(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*plays.Play){
		"off":      func(p *plays.Play) { p.Enabled = false },
		"excluded": func(p *plays.Play) { p.ExcludedProjectIDs = []string{pGeneral} },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g := newCaseRig(t)
			c := g.save(t, plays.CaseInput{Check: "true"})
			play, err := g.store.Plays.Get(as(uOwner), "play-location")
			require.NoError(t, err)
			change(play)
			require.NoError(t, g.store.Plays.Update(as(uOwner), play, plays.Revision{}))
			_, err = g.press(t, c.ID, 1)
			require.ErrorIs(t, err, apperrs.ErrConflict)
		})
	}
}

// TestPlayCases_OutputIsForWhoRanItAndResultsForEveryone: a command's output is its runner's own, as on the computer's page.
func TestPlayCases_OutputIsForWhoRanItAndResultsForEveryone(t *testing.T) {
	t.Parallel()
	g := newCaseRig(t)
	c := g.save(t, plays.CaseInput{Check: "printf 'from my %s' laptop"})
	_, err := g.press(t, c.ID, 1)
	require.NoError(t, err)
	assert.Contains(t, g.ended(t).Runs[0].Output, "from my laptop")
	list, _, err := g.runner.ListCases(signedIn(uReader), "play-location", false, paging.Window{})
	require.NoError(t, err)
	assert.Equal(t, plays.CaseRunPassed, list[0].Runs[0].State)
	assert.Zero(t, *list[0].Runs[0].ExitCode)
	assert.Empty(t, list[0].Runs[0].Output)

	g.svc.playsSvc.SetRunner(g.runner)
	read := func(user, args string) string {
		got, err := tool(t, plays.MCPTools(g.svc.playsSvc), "play_list").Call(signedIn(user), []byte(`{"workspace_id":"workspace-default","id":"play-location"`+args+`}`))
		require.NoError(t, err)
		b, err := json.Marshal(got)
		require.NoError(t, err)
		return string(b)
	}
	assert.NotContains(t, read(uOwner, ""), "from my laptop")
	one := `,"case_id":"` + c.ID + `"`
	assert.Contains(t, read(uOwner, one), "TEST OUTPUT")
	assert.Contains(t, read(uOwner, one), "from my laptop")
	assert.NotContains(t, read(uReader, one), "from my laptop")
}

func TestPlayCases_ADeletedCaseTakesItsTextsAndRunsAndAnArchivedOneGoesAfterAYear(t *testing.T) {
	t.Parallel()
	g := newCaseRig(t)
	c := g.save(t, plays.CaseInput{Check: "true"})
	old := g.save(t, plays.CaseInput{Check: "true"})
	recent := g.save(t, plays.CaseInput{Check: "true"})
	_, err := g.press(t, c.ID, 1)
	require.NoError(t, err)
	rows := func(query string) (n int) {
		require.NoError(t, g.db.QueryRowContext(t.Context(), query).Scan(&n))
		return n
	}
	require.Eventually(t, func() bool { return rows(`SELECT COUNT(*) FROM play_case_runs WHERE ended_at IS NOT NULL`) == 1 }, loopWait, 10*time.Millisecond)
	require.ErrorIs(t, g.runner.DeleteCase(identitytest.OwnDevice(signedIn(uReader)), c.ID), apperrs.ErrForbidden)
	require.NoError(t, g.runner.DeleteCase(identitytest.OwnDevice(signedIn(uOwner)), c.ID))
	assert.Zero(t, rows(`SELECT COUNT(*) FROM play_case_runs`))

	for id, age := range map[string]int{old.ID: 366, recent.ID: 364} {
		at := time.Now().AddDate(0, 0, -age)
		require.NoError(t, g.store.PlayCases.SetArchived(as(uOwner), id, &at))
	}
	g.save(t, plays.CaseInput{Check: "true"})
	_, err = g.store.PlayCases.GetCase(as(uOwner), old.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	_, err = g.store.PlayCases.GetCase(as(uOwner), recent.ID)
	require.NoError(t, err)
}

// left puts a run on record whose agent the last process opened age ago, and starts the server over it.
func (g *caseRig) left(t *testing.T, caseID string, age time.Duration) {
	t.Helper()
	ctx := as(uOwner)
	require.NoError(t, g.store.PlayCases.AddRuns(ctx, caseID, []plays.CaseRun{{ID: "left", Version: 1, PersonID: uOwner, State: plays.CaseRunRunning, CreatedAt: time.Now()}}))
	require.NoError(t, g.store.PlayCases.OpenTurn(ctx, plays.CaseAgentTurn{RunID: "left", PersonID: uOwner, ComputerID: "computer", SessionID: "s-left", TurnID: "t-left", OpenedAt: time.Now().Add(-age)}))
	g.runner = g.server()
	require.NoError(t, g.runner.EndCaseRunsAfterRestart(ctx))
}

func (g *caseRig) onRecord(t *testing.T) int {
	t.Helper()
	turns, err := g.store.PlayCases.Turns(as(uOwner), "")
	require.NoError(t, err)
	return len(turns)
}

// TestPlayCases_APromptThatNeverArrivedIsOverOnceItsWorktreeHadTime: T3 Code makes a run's thread with its worktree, so a
// missing one may still come, but not ten minutes on.
func TestPlayCases_APromptThatNeverArrivedIsOverOnceItsWorktreeHadTime(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		age  time.Duration
		left int
	}{"a minute old": {time.Minute, 1}, "eleven minutes old": {11 * time.Minute, 0}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g := newCaseRig(t)
			g.neverArrived = true
			c := g.save(t, plays.CaseInput{Check: "true"})
			g.left(t, c.ID, tt.age)
			if tt.left == 0 {
				assert.Equal(t, plays.CaseRunStopped, g.ended(t).Runs[0].State)
			}
			require.Eventually(t, func() bool { return g.onRecord(t) == tt.left }, loopWait, 10*time.Millisecond)
			run, err := g.store.PlayCases.GetRun(as(uOwner), "left")
			require.NoError(t, err)
			assert.Equal(t, tt.left == 1, run.EndedAt == nil)
		})
	}
}

// TestPlayCases_ARemovedComputerLeavesNoRunStopping: nothing can be asked of a computer that is gone, so its runs are over.
func TestPlayCases_ARemovedComputerLeavesNoRunStopping(t *testing.T) {
	t.Parallel()
	g := newCaseRig(t)
	g.unreachable = true
	c := g.save(t, plays.CaseInput{Check: "true"})
	asked := make(chan struct{})
	g.stopping = func() { close(asked) }
	g.left(t, c.ID, time.Minute)
	<-asked
	require.NoError(t, g.store.Pairing.DeleteComputer(as(uOwner), uOwner, "computer"))
	require.Eventually(t, func() bool {
		require.NoError(t, g.runner.HandleComputerRemoved(as(uOwner), eventbus.Event{Topic: pairing.TopicComputerRemoved, Payload: []byte(`{"computer_id":"computer"}`)}))
		return g.onRecord(t) == 0
	}, loopWait, 10*time.Millisecond)
	assert.Equal(t, plays.CaseRunStopped, g.ended(t).Runs[0].State)
}

// TestPlayCases_APressDuringAPlaysDeleteIsEndedToo: a delete waits for the agents it stops, and a press on another case may
// land meanwhile.
func TestPlayCases_APressDuringAPlaysDeleteIsEndedToo(t *testing.T) {
	t.Parallel()
	g := newCaseRig(t)
	g.hold = make(chan struct{})
	first, second := g.save(t, plays.CaseInput{Check: "true"}), g.save(t, plays.CaseInput{Check: "true"})
	_, err := g.press(t, first.ID, 1)
	require.NoError(t, err)
	<-g.working
	var late string
	g.mu.Lock()
	g.stopping = func() {
		_, err := g.press(t, second.ID, 1)
		assert.NoError(t, err)
		late = <-g.working
	}
	g.mu.Unlock()
	g.svc.playsSvc.SetRunner(g.runner)
	require.NoError(t, g.svc.playsSvc.Delete(signedIn(uOwner), wsDefault, "play-location"))
	_, _, taken := g.seen()
	require.NotEmpty(t, late)
	assert.Contains(t, taken, late)
}

// TestPlayCases_AnArchivedWorkspaceEndsItsAgents: nobody can open an archived workspace, so nobody could stop them there.
func TestPlayCases_AnArchivedWorkspaceEndsItsAgents(t *testing.T) {
	t.Parallel()
	g := newCaseRig(t)
	g.hold = make(chan struct{})
	c := g.save(t, plays.CaseInput{Check: "true"})
	runs, err := g.press(t, c.ID, 1, 2)
	require.NoError(t, err)
	session := <-g.working
	require.NoError(t, g.runner.HandleWorkspaceArchived(as(uOwner), eventbus.Event{Topic: tenancy.TopicWorkspaceArchived, Payload: []byte(`{"workspace_id":"` + wsDefault + `"}`)}))
	_, _, taken := g.seen()
	assert.Contains(t, taken, session)
	for _, run := range runs {
		got, err := g.store.PlayCases.GetRun(as(uOwner), run.ID)
		require.NoError(t, err)
		assert.Equal(t, plays.CaseRunError, got.State)
		assert.Contains(t, got.Error, "archived")
	}
}

// TestPlays_AnAutomationIsNotItsCreator: an automation carries its creator's id, and what a run says of a person's own
// computers is for that person's eyes.
func TestPlays_AnAutomationIsNotItsCreator(t *testing.T) {
	t.Parallel()
	g := newCaseRig(t)
	c := g.save(t, plays.CaseInput{Check: "printf 'from my %s' laptop"})
	_, err := g.press(t, c.ID, 1)
	require.NoError(t, err)
	require.Contains(t, g.ended(t).Runs[0].Output, "from my laptop")
	now := time.Now().UTC()
	require.NoError(t, g.store.PlayTrails.CreateTrail(as(uOwner), &plays.Trail{ID: "trail-own", WorkspaceID: wsDefault, PlayID: "play-location", PlayLabel: "Run",
		TargetType: plays.TargetTicket, TargetID: g.ticket.ID, ProjectID: g.ticket.ProjectID, StarterID: uOwner, Via: plays.ViaWeb, State: plays.TrailDone,
		StartedAt: now, EndedAt: &now, Toolset: mcptool.ToolsetFull, PassedOver: []plays.PassedOver{{ComputerID: "computer", Name: "Laptop", Why: "offline"}}}))

	passedOver := func(ctx context.Context) []int {
		one, err := g.runner.GetTrail(ctx, "trail-own")
		require.NoError(t, err)
		list, _, err := g.runner.ListPlayRuns(ctx, "play-location", false, paging.Window{})
		require.NoError(t, err)
		return []int{len(one.PassedOver), len(list[0].PassedOver)}
	}
	bot := identity.WithActor(t.Context(), identity.Actor{ID: uOwner, Automation: &identity.AutomationRef{ID: "automation-1", Name: "Nightly", WorkspaceID: wsDefault}})
	assert.Equal(t, []int{1, 1}, passedOver(signedIn(uOwner)))
	assert.Equal(t, []int{0, 0}, passedOver(bot))
	detail, err := g.runner.GetCase(bot, c.ID)
	require.NoError(t, err)
	assert.Empty(t, detail.Runs[0].Output)
	assert.Equal(t, plays.CaseRunPassed, detail.Runs[0].State)
}

// TestPlayCases_NewsFromAComputerReadsNothingWhenNothingIsLeft: every update of every session on a computer asks.
func TestPlayCases_NewsFromAComputerReadsNothingWhenNothingIsLeft(t *testing.T) {
	t.Parallel()
	g := newCaseRig(t)
	require.NoError(t, g.runner.EndCaseRunsAfterRestart(as(uOwner)))
	boot := g.looks.Load()
	for range 50 {
		g.runner.ComputerBack(as(uOwner), "computer")
	}
	assert.Equal(t, boot, g.looks.Load())

	g.unreachable = true
	c := g.save(t, plays.CaseInput{Check: "true"})
	g.left(t, c.ID, time.Minute)
	boot = g.looks.Load()
	for range 50 {
		g.runner.ComputerBack(as(uOwner), "another")
	}
	assert.Equal(t, boot, g.looks.Load(), "another computer's news says nothing of this one")
}
