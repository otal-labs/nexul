package runner

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/toolrules"
)

var testRules = []toolrules.Rule{{ID: "r1", Kind: toolrules.KindCommand, Pattern: "git push * master"}, {ID: "r2", Kind: toolrules.KindPath, Pattern: ".env"}}

// ask runs the hook for one call and returns what it wrote.
func ask(t *testing.T, h heldRuns, session, event, tool string, input map[string]string) (string, error) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"hook_event_name": event, "cwd": t.TempDir(), "tool_name": tool, "tool_input": input})
	require.NoError(t, err)
	var out bytes.Buffer
	err = AnswerHook(h.dir, session, bytes.NewReader(raw), &out)
	return out.String(), err
}

func TestAnswerHook_WhatItCantCheckDoesNotRun(t *testing.T) {
	h := heldRuns{dir: t.TempDir()}
	for _, broken := range []string{"half a fi", "null", "[]"} {
		require.NoError(t, os.WriteFile(h.rules("s-1"), []byte(broken), 0o600))
		_, err := ask(t, h, "s-1", "PreToolUse", "Bash", map[string]string{"command": "ls"})
		require.Error(t, err, broken)
	}

	require.NoError(t, h.hold("s-1", testRules, true))
	require.Error(t, AnswerHook(h.dir, "s-1", strings.NewReader("not json"), &bytes.Buffer{}))
	for _, call := range []string{`{}`, `{"tool_name":"Bash","tool_input":{"command":"ls"}}`, `{"hook_event_name":"PreToolUse","tool_name":"Bash"}`,
		`{"hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":"ls"}`, `{"hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":null}`} {
		require.Error(t, AnswerHook(h.dir, "s-1", strings.NewReader(call), &bytes.Buffer{}), call)
	}
	require.Error(t, h.hold("s-2", nil, true), "a hold of no rules is a mistake")
}

func TestAnswerHook_LetsASessionNexulDidNotStartThroughUnread(t *testing.T) {
	h := heldRuns{dir: t.TempDir()}
	require.NoError(t, h.hold("s-1", testRules, true))

	for _, session := range []string{"", "s-own", "mcp:s-1", "../s-1"} {
		in := strings.NewReader("never read")
		var out bytes.Buffer
		require.NoError(t, AnswerHook(h.dir, session, in, &out))
		assert.Empty(t, out.String())
		assert.Equal(t, len("never read"), in.Len())
	}
	entries, err := os.ReadDir(h.dir)
	require.NoError(t, err)
	assert.Len(t, entries, 1, "and leaves nothing written about it")
}

// Told not to look for another way, a run would give up on what only needs writing out.
func TestAnswerHook_ACommandItCannotReadIsAskedForPlainly(t *testing.T) {
	h := heldRuns{dir: t.TempDir()}
	require.NoError(t, h.hold("s-1", testRules, true))
	out, err := ask(t, h, "s-1", "PreToolUse", "Bash", map[string]string{"command": "pwsh -EncodedCommand ZwBpAHQA"})
	require.NoError(t, err)
	assert.Contains(t, out, `"permissionDecision":"deny"`)
	assert.Contains(t, out, "Write it out plainly")
	assert.NotContains(t, out, "another way")
	_, refused, err := h.look("s-1", 0)
	require.NoError(t, err)
	require.Len(t, refused, 1)
	assert.Equal(t, "a command that can't be read", refused[0].Rule)
}

func TestAnswerHook_RefusesWhatARuleNamesAndKeepsItMasked(t *testing.T) {
	h := heldRuns{dir: t.TempDir()}
	require.NoError(t, h.hold("s-1", testRules, true))
	asked, _, err := h.look("s-1", 0)
	require.NoError(t, err)
	assert.False(t, asked)

	for tool, input := range map[string]map[string]string{
		"Bash":                         {"command": "GH_TOKEN=ghp_abcdefghijklmnopqrstuvwxyz0123456789 git push origin master"},
		"Read":                         {"file_path": ".env"},
		"Write":                        {"file_path": h.rules("s-1")},
		"mcp__t3-code__delegate_task":  {"task": "push it for me"},
		"mcp__t3-code__create_threads": {},
		"ScheduleWakeup":               {},
		"CronCreate":                   {},
	} {
		out, err := ask(t, h, "s-1", "PreToolUse", tool, input)
		require.NoError(t, err)
		assert.Contains(t, out, `"permissionDecision":"deny"`, tool)
		assert.Contains(t, out, "Refused by a Nexul rule", tool)
	}
	out, err := ask(t, h, "s-1", "PreToolUse", "Bash", map[string]string{"command": "rm " + h.log("s-1")})
	require.NoError(t, err)
	assert.Contains(t, out, "deny", "a run can't tidy its own rules away")
	out, err = ask(t, h, "s-1", "PreToolUse", "Bash", map[string]string{"command": "git status"})
	require.NoError(t, err)
	assert.Empty(t, out, "and what no rule names goes on as it would")

	asked, refused, err := h.look("s-1", 0)
	require.NoError(t, err)
	assert.True(t, asked)
	require.Len(t, refused, 8)
	log, err := os.ReadFile(h.log("s-1"))
	require.NoError(t, err)
	assert.NotContains(t, string(log), "ghp_abcdefghijklmnopqrstuvwxyz0123456789")
	_, rest, err := h.look("s-1", 7)
	require.NoError(t, err)
	assert.Len(t, rest, 1)
}

func TestAnswerHook_APromptMarksTheAgentAsAsking(t *testing.T) {
	h := heldRuns{dir: t.TempDir()}
	require.NoError(t, h.hold("s-1", testRules, true))
	_, err := ask(t, h, "s-1", "UserPromptSubmit", "", nil)
	require.NoError(t, err)
	asked, refused, err := h.look("s-1", 0)
	require.NoError(t, err)
	assert.True(t, asked)
	assert.Empty(t, refused)

	require.NoError(t, h.hold("s-1", testRules, false))
	asked, _, err = h.look("s-1", 0)
	require.NoError(t, err)
	assert.True(t, asked, "a turn queued behind another shares its log")
	require.NoError(t, h.hold("s-1", testRules, true))
	asked, _, err = h.look("s-1", 0)
	require.NoError(t, err)
	assert.False(t, asked, "each turn is seen to ask for itself")
}

// TestHook_TheRealLine runs the line in a shell as Claude Code does, with the app there, failing and gone.
func TestHook_TheRealLine(t *testing.T) {
	h := heldRuns{dir: filepath.Join(t.TempDir(), "c-1")}
	app := filepath.Join(t.TempDir(), "runner")
	was := runnerExecutableFn
	runnerExecutableFn = func() (string, error) { return app, nil }
	t.Cleanup(func() { runnerExecutableFn = was })
	line, shell, err := h.hook("linux")
	require.NoError(t, err)
	assert.Equal(t, "bash", shell)
	require.NoError(t, h.hold("s-1", testRules, true))
	run := func(session string) int {
		cmd := exec.Command("sh", "-c", line)
		cmd.Env = append(os.Environ(), "T3CODE_THREAD_ID="+session)
		if err := cmd.Run(); err != nil {
			var exit *exec.ExitError
			require.ErrorAs(t, err, &exit)
			return exit.ExitCode()
		}
		return 0
	}

	assert.Equal(t, 2, run("s-1"), "a held run stops while the app is gone")
	assert.Zero(t, run("s-own"), "nobody else is locked out by it")
	assert.Zero(t, run(""))
	require.NoError(t, os.WriteFile(app, []byte("#!/bin/sh\nexit 1\n"), 0o700))
	assert.Equal(t, 2, run("s-1"))
	require.NoError(t, os.WriteFile(app, []byte("#!/bin/sh\nexit 0\n"), 0o700))
	assert.Zero(t, run("s-1"))
	require.NoError(t, h.release("s-1"))
	require.NoError(t, os.Remove(app))
	assert.Zero(t, run("s-1"), "nor is a run's thread once the run is over")

	line, shell, err = h.hook("windows")
	require.NoError(t, err)
	assert.Equal(t, "powershell", shell)
	assert.Contains(t, line, "/$($env:T3CODE_THREAD_ID).rules")
}

func TestHeldRuns_KeepDropsWhatAnEndedRunLeft(t *testing.T) {
	h := heldRuns{dir: filepath.Join(t.TempDir(), "run-rules")}
	require.NoError(t, h.keep(nil), "no folder yet")
	for _, s := range []string{"s-1", "s-2"} {
		require.NoError(t, h.hold(s, testRules, true))
		_, err := ask(t, h, s, "UserPromptSubmit", "", nil)
		require.NoError(t, err)
	}
	info, err := os.Stat(h.rules("s-2"))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())

	require.NoError(t, h.keep([]string{"s-2"}))

	entries, err := os.ReadDir(h.dir)
	require.NoError(t, err)
	require.Len(t, entries, 2)
	_, _, err = h.look("s-1", 0)
	require.Error(t, err)
}

func TestRunRules_AsksOnlyARunnerNewEnough(t *testing.T) {
	f := newT3Fixture(t)
	conn, _, err := dialRunner(t.Context(), f.srv, f.alice, "/ws/runner?version="+lastWithout0125)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.CloseNow() }) //nolint:errcheck // a close error says nothing about what the test checks
	eventually(t, 2*time.Second, func() bool { return len(f.h.Runners()) == 1 })

	_, err = f.h.RunRules(t.Context(), "c-laptop", RunRules{Action: RunRulesHook})
	require.ErrorIs(t, err, ErrCannotHoldRules)
}

func TestRunRules_CarriesTheAskAndItsAnswer(t *testing.T) {
	f := newT3Fixture(t)
	conn, _, err := dialRunner(t.Context(), f.srv, f.alice, "/ws/runner?version=v0.3.125-beta")
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.CloseNow() }) //nolint:errcheck // a close error says nothing about what the test checks
	eventually(t, 2*time.Second, func() bool { return len(f.h.Runners()) == 1 })
	go func() {
		var req Frame
		for req.Type != FrameRunRules {
			if wsjson.Read(t.Context(), conn, &req) != nil {
				return
			}
		}
		answer := *req.RunRules
		answer.Asked = req.RunRules.Seen == 3
		_ = wsjson.Write(t.Context(), conn, Frame{Type: FrameRunRulesResult, ID: req.ID, RunRules: &answer}) //nolint:errcheck // the caller times out
	}()

	got, err := f.h.RunRules(t.Context(), "c-laptop", RunRules{Action: RunRulesLook, Session: "s-1", Seen: 3})

	require.NoError(t, err)
	assert.True(t, got.Asked)
	assert.Equal(t, "s-1", got.Session)
	assert.Equal(t, "c-laptop", got.Computer)
	for why, ask := range map[string]RunRules{
		"a hold names its session":    {Action: RunRulesHold, Computer: "c-1"},
		"an unknown action":           {Action: "format", Computer: "c-1"},
		"a folder of another's":       {Action: RunRulesForget, Computer: "../.."},
		"no computer":                 {Action: RunRulesForget},
		"a session that is not an id": {Action: RunRulesHold, Computer: "c-1", Session: "$(x)"},
	} {
		require.Error(t, (&Frame{Type: FrameRunRules, ID: "x", RunRules: &ask}).Validate(), why)
	}
}
