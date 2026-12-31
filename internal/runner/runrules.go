package runner

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/coder/websocket"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/osfile"
	"github.com/otal-labs/nexul/internal/platform/redact"
	"github.com/otal-labs/nexul/internal/platform/toolrules"
	"github.com/otal-labs/nexul/internal/platform/version"
)

// HookCommand is the runner binary's argument that makes it answer Claude Code's hook and nothing else (ADR 0510).
const HookCommand = "check-tool-call"

const (
	// runRulesTimeout bounds one ask of a computer about its rules, each a few small files there.
	runRulesTimeout = 15 * time.Second
	// maxRefusals is how many refusals of one turn a computer keeps, and maxRefusedText how much of each call.
	maxRefusals    = 200
	maxRefusedText = 300
	maxHookInput   = 32 << 20
)

// What a run_rules frame asks for.
const (
	// RunRulesHook asks for the command that checks a tool call on this computer.
	RunRulesHook = "hook"
	// RunRulesHold writes the rules a session is held to, RunRulesLook reads what its hook has done, RunRulesRelease removes both.
	RunRulesHold    = "hold"
	RunRulesLook    = "look"
	RunRulesRelease = "release"
	// RunRulesKeep removes the rules of every session but those named, which a crash may have left.
	RunRulesKeep = "keep"
	// RunRulesForget removes all the computer keeps, as it is removed from Nexul.
	RunRulesForget = "forget"
	// RunTokensHelper asks for the command that prints the headers an agent reaches Nexul with, RunTokensPut keeps a run's own
	// token for a session, and RunTokensKeep, as a put does, removes every token but those named (ADR 0606).
	RunTokensHelper = "token_helper"
	RunTokensPut    = "token_put"
	RunTokensKeep   = "token_keep"
)

// RunRules is a run_rules frame's ask, and its result's answer.
type RunRules struct {
	Action string `json:"action"`
	// Computer is the computer's id, whose folder the rules are in: a home folder can have a Nexul app of two instances.
	Computer string           `json:"computer"`
	Session  string           `json:"session,omitempty"`
	Sessions []string         `json:"sessions,omitempty"`
	Rules    []toolrules.Rule `json:"rules,omitempty"`
	// Fresh is a hold no other turn on the session shares, so what an earlier one was refused is forgotten.
	Fresh bool `json:"fresh,omitempty"`
	// Seen is how many of the session's refusals the asker has already.
	Seen int `json:"seen,omitempty"`
	// Hook is the command and Shell the shell it is written for, Asked whether the hook has run since the hold, and Refusals what it refused after Seen.
	Hook     string    `json:"hook,omitempty"`
	Shell    string    `json:"shell,omitempty"`
	Asked    bool      `json:"asked,omitempty"`
	Refusals []Refusal `json:"refusals,omitempty"`
	// Token is the one token_put keeps, and Tokens the ids of those of the computer's runs that still go.
	Token  *RunToken `json:"token,omitempty"`
	Tokens []string  `json:"tokens,omitempty"`
	// URL is the Nexul a token_helper asks for, and InSettings whether the person's own Claude settings ask the helper for it.
	URL        string `json:"url,omitempty"`
	InSettings bool   `json:"in_settings,omitempty"`
}

// Refusal is one tool call a rule stopped: What is its command or file with secrets masked.
type Refusal struct {
	Tool string    `json:"tool"`
	Rule string    `json:"rule"`
	What string    `json:"what"`
	At   time.Time `json:"at"`
}

// ErrCannotHoldRules means the computer's runner is too old to hold a run to rules.
var ErrCannotHoldRules = errors.New("the runner cannot hold a run to rules")

func (f *Frame) validateRunRules() error {
	if f.ID == "" || f.RunRules == nil || !oneOf(f.RunRules.Action, RunRulesHook, RunRulesHold, RunRulesLook, RunRulesRelease, RunRulesKeep, RunRulesForget, RunTokensHelper, RunTokensPut, RunTokensKeep) {
		return fmt.Errorf("%w: run_rules requires id and a known action", apperrs.ErrInvalid)
	}
	// Both name a file or a folder on the computer, and the session one in the shell line that looks for it.
	if !plainName(f.RunRules.Computer) || f.RunRules.Session != "" && !plainName(f.RunRules.Session) {
		return fmt.Errorf("%w: run_rules requires plain computer and session ids", apperrs.ErrInvalid)
	}
	if f.RunRules.Session == "" && oneOf(f.RunRules.Action, RunRulesHold, RunRulesLook, RunRulesRelease, RunTokensPut) {
		return fmt.Errorf("%w: run_rules %s requires a session", apperrs.ErrInvalid, f.RunRules.Action)
	}
	if f.RunRules.Action == RunTokensPut && (f.RunRules.Token == nil || f.RunRules.Token.ID == "" || f.RunRules.Token.Value == "") {
		return fmt.Errorf("%w: run_rules token_put requires a token", apperrs.ErrInvalid)
	}
	return nil
}

func plainName(id string) bool {
	return id != "" && len(id) <= 128 && strings.Trim(id, "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ-_") == ""
}

// ---- server side ----

// RunRules asks computerID's runner about the rules its agents are held to.
func (h *Handler) RunRules(ctx context.Context, computerID string, ask RunRules) (RunRules, error) {
	c, err := h.computerConn(ctx, computerID)
	if err != nil {
		return RunRules{}, err
	}
	if c.version == "" || !version.Newer(c.version, lastWithout0125) {
		return RunRules{}, ErrCannotHoldRules
	}
	if oneOf(ask.Action, RunTokensHelper, RunTokensPut, RunTokensKeep) && !KeepsRunTokens(c.version) {
		return RunRules{}, ErrCannotHoldRules
	}
	ask.Computer = computerID
	f, err := h.ask(ctx, c, Frame{Type: FrameRunRules, RunRules: &ask}, runRulesTimeout)
	if err != nil {
		return RunRules{}, fmt.Errorf("ask the runner of computer %s about a run's rules: %w", computerID, err)
	}
	if f.Error != "" {
		return RunRules{}, fmt.Errorf("%w: %s", apperrs.ErrConflict, f.Error)
	}
	if f.RunRules == nil {
		return RunRules{}, nil
	}
	return *f.RunRules, nil
}

// ---- runner side ----

func (c *Client) answerRunRules(ctx context.Context, conn *websocket.Conn, f Frame) {
	answer, err := c.runRules(ctx, *f.RunRules)
	if err != nil {
		c.log.Warn("a run's rules", "action", f.RunRules.Action, "error", err)
		c.sendFrame(ctx, conn, Frame{Type: FrameRunRulesResult, ID: f.ID, Error: err.Error()})
		return
	}
	c.sendFrame(ctx, conn, Frame{Type: FrameRunRulesResult, ID: f.ID, RunRules: &answer})
}

func (c *Client) runRules(ctx context.Context, ask RunRules) (RunRules, error) {
	if !c.cfg.Personal {
		return RunRules{}, errors.New("this runner is not a personal runner")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return RunRules{}, fmt.Errorf("find the home folder: %w", err)
	}
	held := heldRuns{dir: filepath.Join(home, ".nexul", "run-rules", ask.Computer)}
	tokens := runTokens{dir: filepath.Join(home, ".nexul", "run-tokens", ask.Computer)}
	answer := RunRules{Action: ask.Action, Session: ask.Session}
	switch ask.Action {
	case RunRulesHook:
		answer.Hook, answer.Shell, err = held.hook(runtime.GOOS)
	case RunRulesHold:
		err = held.hold(ask.Session, ask.Rules, ask.Fresh)
	case RunRulesLook:
		answer.Asked, answer.Refusals, err = held.look(ask.Session, ask.Seen)
	case RunRulesRelease:
		err = held.release(ask.Session)
	case RunRulesKeep:
		err = held.keep(ask.Sessions)
	case RunRulesForget:
		if err = errors.Join(leaveSettings(ctx, tokens.dir), os.RemoveAll(held.dir), os.RemoveAll(tokens.dir)); err != nil {
			err = fmt.Errorf("remove the rules and tokens of runs: %w", err)
		}
	case RunTokensHelper:
		if answer.Hook, err = tokens.helper(); err != nil {
			return answer, err
		}
		var kept error
		if answer.InSettings, kept = askInSettings(ctx, ask.URL, answer.Hook); kept != nil {
			c.log.Warn("runs go on a copy of the provider: Claude's settings could not ask for their headers", "error", kept)
		}
	case RunTokensPut:
		err = tokens.put(ask.Session, *ask.Token, ask.Tokens)
	case RunTokensKeep:
		err = tokens.keep(ask.Tokens)
	}
	return answer, err
}

// heldRuns is the folder a computer keeps the rules of the runs going there in: for each session its rules, and a log the
// hook adds to.
type heldRuns struct{ dir string }

func (h heldRuns) rules(session string) string {
	return filepath.Join(h.dir, session+".rules")
}

func (h heldRuns) log(session string) string {
	return filepath.Join(h.dir, session+".log")
}

// hook is the line Claude Code runs before each call, and the shell it is for. A thread with no rules file, a person's own or
// a run's that is over, passes without the app, so removing the app locks nobody out. With one, any exit but 0 becomes 2, the
// only code that stops a call, the app being gone included.
func (h heldRuns) hook(goos string) (line, shell string, err error) {
	exe, err := runnerExecutableFn()
	if err != nil {
		return "", "", fmt.Errorf("find the Nexul app's own binary: %w", err)
	}
	exe, dir := filepath.ToSlash(exe), filepath.ToSlash(h.dir)
	if strings.ContainsAny(exe+dir, "\"'$`\\!") {
		return "", "", errors.New("the Nexul app's folder has a character in its name a hook can't be given")
	}
	ask := `"` + exe + `" ` + HookCommand + ` "` + dir + `"`
	if goos == "windows" {
		return `if ([IO.File]::Exists("` + dir + `/$($env:T3CODE_THREAD_ID).rules")) { & ` + ask + `; if ($LASTEXITCODE -ne 0) { exit 2 } }`, "powershell", nil
	}
	return `[ ! -f "` + dir + `/$T3CODE_THREAD_ID.rules" ] || ` + ask + ` || exit 2`, "bash", nil
}

func (h heldRuns) hold(session string, rules []toolrules.Rule, fresh bool) error {
	if len(rules) == 0 {
		return errors.New("a hold needs rules")
	}
	raw, err := json.Marshal(rules)
	if err != nil {
		return fmt.Errorf("encode the rules: %w", err)
	}
	if err := os.MkdirAll(h.dir, 0o700); err != nil {
		return fmt.Errorf("make the rules folder: %w", err)
	}
	if fresh {
		if err := os.Remove(h.log(session)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("start the run's log: %w", err)
		}
	}
	// Written aside and moved in, so the hook never reads half a file.
	if err := osfile.WriteFile(h.rules(session), raw, 0o600); err != nil {
		return fmt.Errorf("write the rules: %w", err)
	}
	return nil
}

func (h heldRuns) release(session string) error {
	for _, name := range []string{h.rules(session), h.log(session)} {
		if err := os.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove a run's rules: %w", err)
		}
	}
	return nil
}

func (h heldRuns) keep(sessions []string) error {
	entries, err := os.ReadDir(h.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read the rules folder: %w", err)
	}
	for _, e := range entries {
		kept := slices.ContainsFunc(sessions, func(s string) bool {
			return e.Name() == filepath.Base(h.rules(s)) || e.Name() == filepath.Base(h.log(s))
		})
		if kept {
			continue
		}
		if err := os.Remove(filepath.Join(h.dir, e.Name())); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove an ended run's rules: %w", err)
		}
	}
	return nil
}

// look is whether the hook has run for the session since its hold, and what it refused after the first seen.
func (h heldRuns) look(session string, seen int) (bool, []Refusal, error) {
	if _, err := os.Stat(h.rules(session)); err != nil {
		return false, nil, fmt.Errorf("the run's rules are not on this computer any more: %w", err)
	}
	raw, err := os.ReadFile(h.log(session))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil, nil
	}
	if err != nil {
		return false, nil, fmt.Errorf("read what a run was refused: %w", err)
	}
	var out []Refusal
	lines := bufio.NewScanner(bytes.NewReader(raw))
	for lines.Scan() {
		var r Refusal
		if json.Unmarshal(lines.Bytes(), &r) == nil && r.Tool != "" {
			out = append(out, r)
		}
	}
	return true, out[min(max(seen, 0), len(out)):], lines.Err()
}

// ---- the hook ----

// opensAnotherAgent are T3 Code's tools that set an agent going on a thread of its own, which no rules would hold.
var opensAnotherAgent = []string{
	"delegate_task", "create_threads", "t3_thread_launch", "t3_thread_send", "t3_thread_send_attachments", "t3_thread_handoff", "t3_thread_configure",
	"t3_worktree_handoff", "schedule_task", "run_scheduled_task_now", "t3_mcp_server_update", "t3_queue",
}

// wakesLater are Claude Code's tools that start work once the turn is over, which T3 Code says nothing of, so nobody would
// know the rules are still needed.
var wakesLater = []string{"ScheduleWakeup", "CronCreate", "RemoteTrigger"}

type hookInput struct {
	Event string          `json:"hook_event_name"`
	Cwd   string          `json:"cwd"`
	Tool  string          `json:"tool_name"`
	Input json.RawMessage `json:"tool_input"`
}

// AnswerHook is Claude Code's hook: it reads the call on in and, when the session T3 Code started is held to rules under dir
// and the call breaks one, writes the refusal to out. A session with no rules there, a person's own, is let through unread.
// An error means the call must not run.
func AnswerHook(dir, session string, in io.Reader, out io.Writer) error {
	held := heldRuns{dir: dir}
	raw, err := os.ReadFile(held.rules(session))
	if !plainName(session) || errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("the rules this run is held to can't be read, so nothing runs: %w", err)
	}
	var rules []toolrules.Rule
	if err := json.Unmarshal(raw, &rules); err != nil || len(rules) == 0 {
		return errors.Join(errors.New("the rules this run is held to can't be read, so nothing runs"), err)
	}
	var call hookInput
	if err := json.NewDecoder(io.LimitReader(in, maxHookInput)).Decode(&call); err != nil {
		return fmt.Errorf("this call can't be checked against the rules this run is held to, so it doesn't run: %w", err)
	}
	if call.Event == "UserPromptSubmit" {
		return held.note(session, nil)
	}
	if call.Event != "PreToolUse" {
		return fmt.Errorf("this call can't be checked against the rules this run is held to, so it doesn't run: unknown event %q", call.Event)
	}
	broken, err := breaks(rules, dir, call)
	if err != nil {
		return fmt.Errorf("this call can't be checked against the rules this run is held to, so it doesn't run: %w", err)
	}
	if broken == "" {
		return held.note(session, nil)
	}
	refusal := Refusal{Tool: call.Tool, Rule: broken, What: refusedText(call.Input), At: time.Now().UTC()}
	// The refusal stands whether or not it could be written down.
	noteErr := held.note(session, &refusal)
	why := "Refused by a Nexul rule: " + broken + ". It did not run. Don't look for another way to do the same thing; " +
		"go on with what doesn't need it, and say in your reply what was refused."
	if broken == toolrules.Unread.Pattern {
		why = "Nexul can't read this command, so it can't check it against the rules this run is held to. It did not run. " +
			"Write it out plainly: no encoded text, and no commands nested deep inside others."
	}
	answer := map[string]any{"hookSpecificOutput": map[string]string{
		"hookEventName": "PreToolUse", "permissionDecision": "deny", "permissionDecisionReason": why,
	}}
	if err := json.NewEncoder(out).Encode(answer); err != nil {
		return errors.Join(err, noteErr)
	}
	return nil
}

// breaks names the rule a call breaks, "" for none. The folder the rules are in, and those above it, are always out of
// bounds, so a run that means to tidy up doesn't free itself.
func breaks(rules []toolrules.Rule, dir string, call hookInput) (string, error) {
	if name, ok := strings.CutPrefix(call.Tool, "mcp__t3-code__"); ok && slices.Contains(opensAnotherAgent, name) {
		return "no work handed to another T3 Code thread, which would not be held to the rules", nil
	}
	if slices.Contains(wakesLater, call.Tool) {
		return "no work set for later, which would run once the rules are gone", nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find the home folder: %w", err)
	}
	broken, err := toolrules.Check(rules, toolrules.Call{
		Tool: call.Tool, Input: call.Input, Cwd: call.Cwd, Home: home, Resolve: resolveLinks, Find: find, FoldCase: runtime.GOOS == "windows" || runtime.GOOS == "darwin",
		Keep: filepath.ToSlash(filepath.Dir(filepath.Dir(dir))),
	})
	if err != nil || broken == nil {
		return "", err
	}
	if broken == toolrules.Kept {
		return "no touching the rules this run is held to", nil
	}
	if broken == toolrules.Unread {
		return broken.Pattern, nil
	}
	return string(broken.Kind) + " " + broken.Pattern, nil
}

// find is filepath.Glob, whose only error is a pattern no file can have.
func find(pattern string) []string {
	names, err := filepath.Glob(pattern)
	if err != nil {
		return nil
	}
	return names
}

// resolveLinks follows a path's links, of its folder alone for a file that is not there yet.
func resolveLinks(name string) string {
	if real, err := filepath.EvalSymlinks(name); err == nil {
		return real
	}
	folder, err := filepath.EvalSymlinks(filepath.Dir(name))
	if err != nil {
		return ""
	}
	return filepath.Join(folder, filepath.Base(name))
}

// refusedText is what a refused call was about to do, masked before it leaves the computer.
func refusedText(input json.RawMessage) string {
	var in struct {
		Command  string `json:"command"`
		FilePath string `json:"file_path"`
		Notebook string `json:"notebook_path"`
		Path     string `json:"path"`
	}
	if err := json.Unmarshal(input, &in); err != nil {
		return ""
	}
	text := strings.Join(strings.Fields(redact.Tokens(in.Command)), " ")
	for _, name := range []string{in.FilePath, in.Notebook, in.Path} {
		if text == "" {
			text = name
		}
	}
	if r := []rune(text); len(r) > maxRefusedText {
		return string(r[:maxRefusedText]) + "…"
	}
	return text
}

// note adds to the session's log: a refusal, or an empty line, which says the hook ran.
func (h heldRuns) note(session string, r *Refusal) (err error) {
	if r == nil {
		if _, err := os.Stat(h.log(session)); err == nil {
			return nil
		}
	}
	line := []byte{}
	if r != nil {
		if line, err = json.Marshal(r); err != nil {
			return fmt.Errorf("encode a refusal: %w", err)
		}
	}
	if info, err := os.Stat(h.log(session)); err == nil && info.Size() > maxRefusals*maxRefusedText*4 {
		return nil
	}
	f, err := os.OpenFile(h.log(session), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("open the run's log: %w", err)
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	if _, err := f.Write(append(line, '\n')); err != nil {
		return fmt.Errorf("write the run's log: %w", err)
	}
	return nil
}
