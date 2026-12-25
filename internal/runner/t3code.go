package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/version"
	"github.com/otal-labs/nexul/internal/t3rpc"
)

// T3 Code's states as a personal runner finds them on its computer.
const (
	T3Answering   = "answering"
	T3NotRunning  = "not_running"
	T3Missing     = "missing"
	T3NotLoopback = "not_loopback"
	T3Installing  = "installing"
)

const (
	// T3InstallingMarker is the file `nexul install computer` keeps beside the credential while it installs T3 Code.
	T3InstallingMarker = "t3-installing"
	// t3InstallingFor bounds how long the marker counts, so one an interrupted install left behind runs out.
	t3InstallingFor = 30 * time.Minute
	// t3DesktopFolder is where T3 Code's Windows installer puts the desktop app, under %LOCALAPPDATA%\Programs.
	t3DesktopFolder = "t3code"
)

const (
	// factsInterval paces a personal runner's facts reports after the one it sends on connect.
	factsInterval = 6 * time.Hour
	// pairTokenTimeout bounds minting a pairing token: T3 Code's command starts a Node process on the computer.
	pairTokenTimeout = 30 * time.Second
	// t3ProbeInterval paces the probes that keep T3 Code's background service running.
	t3ProbeInterval = 30 * time.Second
	// t3MissesToRestart is how many probes in a row a background service misses before the runner restarts it.
	t3MissesToRestart = 2
	// t3RestartGap spaces restarts, so a T3 Code that cannot start is not restarted in a loop.
	t3RestartGap = 5 * time.Minute
	// t3RestartTimeout bounds `t3 service restart`, which stops the service and waits for it to start again.
	t3RestartTimeout = time.Minute
	// factCommandTimeout bounds each command a facts report reads a version or setting from.
	factCommandTimeout = 10 * time.Second
)

// How T3 Code is installed on the computer, as its runner tells.
const (
	T3InstallService     = "service"
	T3InstallCommandLine = "command_line"
	T3InstallDesktopApp  = "desktop_app"
)

// Facts is what a personal runner reports about its computer.
type Facts struct {
	Hostname      string       `json:"hostname,omitempty" jsonschema:"The computer's hostname."`
	OS            string       `json:"os,omitempty" jsonschema:"The computer's operating system as Go names it, for example linux, darwin or windows."`
	Arch          string       `json:"arch,omitempty" jsonschema:"The computer's architecture as Go names it, for example amd64 or arm64."`
	RunnerVersion string       `json:"runner_version,omitempty" jsonschema:"The personal runner's own version."`
	T3            T3Facts      `json:"t3"`
	Cloudflared   string       `json:"cloudflared,omitempty" jsonschema:"The version of cloudflared, sent only when it is installed."`
	GitName       string       `json:"git_name,omitempty" jsonschema:"git's global user.name for the person the runner runs as."`
	GitEmail      string       `json:"git_email,omitempty" jsonschema:"git's global user.email for the person the runner runs as."`
	GitHubSignIn  string       `json:"github_sign_in,omitempty" enum:"gh,helper,none" jsonschema:"How the person's own account can authenticate to GitHub for a push or a pull request: gh: the GitHub CLI is signed in; helper: a git credential helper is configured; none: neither. Absent from runners older than this report."`
	FreeDiskBytes int64        `json:"free_disk_bytes,omitempty" jsonschema:"Free disk space in the person's home folder, in bytes."`
	Docker        *DockerFacts `json:"docker,omitempty" jsonschema:"Docker as the person the runner runs as reaches it; absent from runners older than container logs."`
	Tools         []ToolFacts  `json:"tools,omitempty" jsonschema:"Each tool Nexul runs on the computer, found or not; absent from runners older than this report."`
	Shell         *ShellFacts  `json:"shell,omitempty" jsonschema:"Whether the computer lets its Nexul app run commands; absent from runners older than shell jobs."`
}

// DockerFacts is Docker on the computer as its runner found it.
type DockerFacts struct {
	Available bool   `json:"available" jsonschema:"Whether docker version reached a Docker daemon as the person the runner runs as."`
	Version   string `json:"version,omitempty" jsonschema:"The Docker daemon's version; sent while available."`
}

// ToolFacts is one command Nexul runs on the computer, as its runner finds it on the PATH a process started now gets.
type ToolFacts struct {
	Name    string   `json:"name" enum:"git,gh" jsonschema:"The command: git clones projects, gh pushes and opens pull requests."`
	Path    string   `json:"path,omitempty" jsonschema:"Where the command is installed; absent when it is not."`
	Version string   `json:"version,omitempty" jsonschema:"The version the command prints; sent while it is installed."`
	Install []string `json:"install,omitempty" jsonschema:"The command the Nexul app runs to install the tool when asked, as its arguments; sent while it is missing and the computer has a package manager Nexul installs it with."`
}

// requiredTools are the commands Nexul itself runs on a computer, in the order a report lists them.
var requiredTools = []string{"git", "gh"}

// How the person's own account signs in to GitHub, as its runner tells.
const (
	GitHubSignInCLI    = "gh"
	GitHubSignInHelper = "helper"
	GitHubSignInNone   = "none"
)

// T3Facts is T3 Code on the computer as its runner found it.
type T3Facts struct {
	State        string     `json:"state" enum:"answering,not_running,missing,not_loopback,installing" jsonschema:"answering: T3 Code answers on loopback; not_running: installed but nothing answers; missing: not installed; not_loopback: bound to an address the runner refuses to reach; installing: the Nexul installer is installing it."`
	Install      string     `json:"install,omitempty" enum:"service,command_line,desktop_app" jsonschema:"How T3 Code is installed: its background service, the command line, or the desktop app; absent when unknown."`
	Port         int        `json:"port,omitempty" jsonschema:"The loopback port T3 Code answers on; sent while answering."`
	Version      string     `json:"version,omitempty" jsonschema:"T3 Code's server version; sent while answering."`
	RestartedAt  *time.Time `json:"restarted_at,omitempty" jsonschema:"When the runner last restarted T3 Code's background service after it stopped answering."`
	RestartError string     `json:"restart_error,omitempty" jsonschema:"Why the runner could not restart T3 Code's background service, such as the person's user service manager not running; cleared once T3 Code answers."`
}

// ---- server side ----

// replyWaiter is a server request waiting on the answer of the runner it asked.
type replyWaiter struct {
	runnerID string
	result   chan Frame
}

// PairingToken asks computerID's connected personal runner for a one-time T3 Code pairing token minted on the computer.
func (h *Handler) PairingToken(ctx context.Context, computerID string) (string, error) {
	c, err := h.computerConn(ctx, computerID)
	if err != nil {
		return "", err
	}
	f, err := h.ask(ctx, c, Frame{Type: FrameT3PairTokenRequest}, pairTokenTimeout)
	if err != nil {
		return "", fmt.Errorf("ask the runner of computer %s for a pairing token: %w", computerID, err)
	}
	if f.Error != "" {
		return "", apperrs.Retryable(errors.New(f.Error))
	}
	return f.Token, nil
}

// errRunnerGone is a request whose connection dropped before its answer, which only comes over that connection.
var errRunnerGone = errors.New("its runner disconnected")

// ask sends c the request frame under a new id and waits up to timeout for the frame answering it, no longer than c lives.
func (h *Handler) ask(ctx context.Context, c *runnerConn, request Frame, timeout time.Duration) (Frame, error) {
	request.ID = ids.New()
	w := replyWaiter{runnerID: c.id, result: make(chan Frame, 1)}
	h.replyMu.Lock()
	h.replyWaiters[request.ID] = w
	h.replyMu.Unlock()
	defer func() {
		h.replyMu.Lock()
		delete(h.replyWaiters, request.ID)
		h.replyMu.Unlock()
	}()
	if err := h.sendFrame(ctx, c, request); err != nil {
		return Frame{}, apperrs.Retryable(err)
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case f := <-w.result:
		return f, nil
	case <-c.ctx.Done():
		select {
		case f := <-w.result:
			return f, nil // a runner that restarts answers first
		default:
			return Frame{}, apperrs.Retryable(errRunnerGone)
		}
	case <-timer.C:
		return Frame{}, apperrs.Retryable(fmt.Errorf("no answer within %s", timeout))
	case <-ctx.Done():
		return Frame{}, ctx.Err()
	}
}

// deliverAnswer hands a runner's answer to the request waiting on it, only if this runner was the one asked.
func (h *Handler) deliverAnswer(c *runnerConn, f Frame) {
	h.replyMu.Lock()
	w, ok := h.replyWaiters[f.ID]
	if ok && w.runnerID == c.id {
		delete(h.replyWaiters, f.ID)
	}
	h.replyMu.Unlock()
	if !ok || w.runnerID != c.id {
		h.log.Warn("runner answer refused", "runner_id", c.id, "type", f.Type, "id", f.ID)
		return
	}
	w.result <- f
}

// publishFacts hands a personal runner's report to the computer's owner's domain; a deploy runner's is dropped.
func (h *Handler) publishFacts(ctx context.Context, c *runnerConn, f Frame) error {
	if !c.personal {
		h.log.Warn("facts from a runner that is not personal", "runner_id", c.id)
		return nil
	}
	return h.bus.Publish(ctx, TopicFactsReported, FactsReportedEvent{
		RunnerID: c.id, ComputerID: c.record.ComputerID, UserID: c.record.OwnerUserID, Facts: *f.Facts, MembersOnly: true,
	})
}

// ---- runner side ----

// factsLoop reports the computer's facts on connect, every factsInterval, and at once when T3 Code's state changes,
// until the connection ends.
func (c *Client) factsLoop(ctx context.Context, conn *websocket.Conn) {
	ticker := time.NewTicker(factsInterval)
	defer ticker.Stop()
	for {
		select {
		case <-c.t3.changed: // the report about to go out already carries the change
		default:
		}
		c.sendFrame(ctx, conn, Frame{Type: FrameFacts, Facts: c.facts(ctx)})
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-c.t3.changed:
		}
	}
}

func (c *Client) facts(ctx context.Context) *Facts {
	hostname, err := os.Hostname()
	if err != nil {
		c.log.Warn("read hostname", "error", err)
	}
	f := &Facts{
		Hostname: hostname, OS: runtime.GOOS, Arch: runtime.GOARCH, RunnerVersion: version.Version, T3: c.t3.withRestart(c.t3Probe(ctx).facts),
		Cloudflared:  printedVersion(commandLine(ctx, "cloudflared", "--version")),
		GitName:      commandLine(ctx, "git", "config", "--global", "user.name"),
		GitEmail:     commandLine(ctx, "git", "config", "--global", "user.email"),
		GitHubSignIn: githubSignIn(ctx),
		Docker:       c.dockerFacts(ctx),
		Tools:        toolFacts(ctx),
		Shell:        &ShellFacts{Enabled: c.cfg.ShellEnabled},
	}
	c.dockerAvailable.Store(f.Docker.Available)
	if home, err := os.UserHomeDir(); err == nil {
		f.FreeDiskBytes, err = freeDisk(home)
		if err != nil {
			c.log.Warn("read free disk space", "error", err)
		}
	}
	return f
}

// dockerFacts asks the Docker daemon its version; a computer whose daemon does not answer has no Docker to offer.
func dockerFacts(ctx context.Context) *DockerFacts {
	v := commandLine(ctx, "docker", "version", "--format", "{{.Server.Version}}")
	return &DockerFacts{Available: v != "", Version: v}
}

// t3Install is how T3 Code is installed: run by its background service, the desktop app's launcher in home, or the
// command line; "" when nothing says.
func t3Install(serviceManaged bool, home, t3 string) string {
	if serviceManaged {
		return T3InstallService
	}
	if t3 == "" {
		return ""
	}
	if filepath.Dir(filepath.Clean(t3)) == filepath.Join(home, "bin") {
		return T3InstallDesktopApp
	}
	return T3InstallCommandLine
}

// githubSignIn is how plays on the computer can push and open pull requests: through the GitHub CLI's sign-in, through
// a git credential helper of any scope (Git for Windows and Xcode configure theirs system-wide), or not at all.
func githubSignIn(ctx context.Context) string {
	if _, ok := runCommand(ctx, "gh", "auth", "status", "--hostname", "github.com"); ok {
		return GitHubSignInCLI
	}
	if commandLine(ctx, "git", "config", "credential.helper") != "" {
		return GitHubSignInHelper
	}
	return GitHubSignInNone
}

// commandLine is the first line a command prints, "" when it is not installed or fails.
func commandLine(ctx context.Context, name string, args ...string) string {
	out, _ := runCommand(ctx, name, args...)
	line, _, _ := strings.Cut(strings.TrimSpace(out), "\n")
	return strings.TrimSpace(line)
}

// runCommand is what a command prints and whether it ran and exited 0, bounded by factCommandTimeout.
func runCommand(ctx context.Context, name string, args ...string) (string, bool) {
	path, err := lookTool(name)
	if err != nil {
		return "", false
	}
	ctx, cancel := context.WithTimeout(ctx, factCommandTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, args...).Output()
	return string(out), err == nil
}

// toolFacts finds each required tool and the version it prints.
func toolFacts(ctx context.Context) []ToolFacts {
	out := make([]ToolFacts, 0, len(requiredTools))
	for _, name := range requiredTools {
		path, err := lookTool(name)
		if err != nil {
			out = append(out, ToolFacts{Name: name, Install: installCommand(runtime.GOOS, name, isRoot())})
			continue
		}
		out = append(out, ToolFacts{Name: name, Path: path, Version: printedVersion(commandLine(ctx, path, "--version"))})
	}
	return out
}

// printedVersion is the version in a "<tool> version 2.47.1 (...)" line, as cloudflared, git and gh print it.
func printedVersion(line string) string {
	fields := strings.Fields(line)
	if len(fields) >= 3 && fields[1] == "version" {
		return fields[2]
	}
	return ""
}

// t3Probed is one look at T3 Code: what facts report, and whether its own background service runs it.
type t3Probed struct {
	facts          T3Facts
	serviceManaged bool
}

// t3Probe finds T3 Code: the port its runtime file names, whether it answers there, its command and how it is installed.
func (c *Client) t3Probe(ctx context.Context) t3Probed {
	t3 := c.findT3(c.cfg.T3Home)
	addr, serviceManaged, err := t3Runtime(c.cfg.T3Home, defaultT3Home())
	install := t3Install(serviceManaged, c.cfg.T3Home, t3)
	if errors.Is(err, errNotLoopback) {
		return t3Probed{facts: T3Facts{State: T3NotLoopback, Install: install}}
	}
	if err == nil {
		if version, err := c.probeT3(ctx, addr); err == nil {
			ap, _ := netip.ParseAddrPort(addr) //nolint:errcheck // t3Runtime joined a loopback IP and a valid port
			return t3Probed{facts: T3Facts{State: T3Answering, Install: install, Port: int(ap.Port()), Version: version}, serviceManaged: serviceManaged}
		}
	}
	state := T3NotRunning
	if t3 == "" {
		state, install = T3Missing, ""
	}
	if t3 == "" && c.findT3Desktop() {
		state, install = T3NotRunning, T3InstallDesktopApp
	}
	if c.t3Installing() {
		state = T3Installing
	}
	return t3Probed{facts: T3Facts{State: state, Install: install}}
}

// t3Installing reports the installer's marker beside the credential while it is fresh.
func (c *Client) t3Installing() bool {
	if c.cfg.T3InstallingFile == "" {
		return false
	}
	info, err := os.Stat(c.cfg.T3InstallingFile)
	return err == nil && time.Since(info.ModTime()) < t3InstallingFor
}

// findT3Desktop finds the Windows desktop app where its installer puts it, before its first launch writes the launcher.
func findT3Desktop() bool {
	if runtime.GOOS != "windows" {
		return false
	}
	for _, place := range [][2]string{{"LOCALAPPDATA", "Programs"}, {"ProgramFiles", ""}} {
		base := os.Getenv(place[0])
		if base == "" {
			continue
		}
		root := filepath.Join(base, place[1])
		if apps, _ := filepath.Glob(filepath.Join(root, t3DesktopFolder, "T3 Code*.exe")); len(apps) > 0 { //nolint:errcheck // a bad pattern is the only error, and this one is fixed
			return true
		}
	}
	return false
}

// t3Keeper probes T3 Code every t3ProbeInterval and restarts a background service that stopped answering. A T3 Code
// it never saw answering under its own service, such as the desktop app, is only reported.
type t3Keeper struct {
	probe   func(ctx context.Context) t3Probed
	restart func(ctx context.Context) error
	log     *slog.Logger
	// changed wakes the connection's facts loop to report a change at once.
	changed chan struct{}

	// supervised is set once at construction: a supervisor restarts T3 Code, so there is no service to restart.
	supervised bool

	// Only run's goroutine touches these.
	misses         int
	serviceManaged bool
	attemptedAt    time.Time

	mu sync.Mutex
	// probed is false until the first probe, whose state the report on connect already carries.
	probed      bool
	last        T3Facts
	restartedAt time.Time
	restartErr  string
}

func newT3Keeper(probe func(context.Context) t3Probed, restart func(context.Context) error, log *slog.Logger) *t3Keeper {
	return &t3Keeper{probe: probe, restart: restart, log: log, changed: make(chan struct{}, 1)}
}

func (k *t3Keeper) run(ctx context.Context) {
	ticker := time.NewTicker(t3ProbeInterval)
	defer ticker.Stop()
	for {
		k.check(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// check probes once, restarts the service when it is due, and signals changed when what facts report moved.
func (k *t3Keeper) check(ctx context.Context) {
	p := k.probe(ctx)
	k.misses++
	if p.facts.State != T3NotRunning {
		k.misses = 0
	}
	if p.facts.State == T3Answering {
		k.serviceManaged = p.serviceManaged
		k.mu.Lock()
		k.restartErr = ""
		k.mu.Unlock()
	}
	if k.misses >= t3MissesToRestart && k.serviceManaged && !k.supervised && (k.attemptedAt.IsZero() || time.Since(k.attemptedAt) >= t3RestartGap) {
		k.attemptedAt = time.Now()
		k.restartService(ctx)
	}
	k.mu.Lock()
	now := k.withRestartLocked(p.facts)
	moved := k.probed && !reflect.DeepEqual(now, k.last)
	k.last, k.probed = now, true
	k.mu.Unlock()
	if !moved {
		return
	}
	select {
	case k.changed <- struct{}{}:
	default:
	}
}

func (k *t3Keeper) restartService(ctx context.Context) {
	err := k.restart(ctx)
	k.mu.Lock()
	defer k.mu.Unlock()
	if err != nil {
		k.log.Warn("T3 Code's background service stopped answering and was not restarted", "error", err)
		k.restartErr = err.Error()
		return
	}
	k.log.Info("T3 Code's background service stopped answering; restarted it")
	k.restartedAt, k.restartErr = time.Now(), ""
}

// withRestart adds the last restart, or why it failed, to facts.
func (k *t3Keeper) withRestart(facts T3Facts) T3Facts {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.withRestartLocked(facts)
}

func (k *t3Keeper) withRestartLocked(facts T3Facts) T3Facts {
	if !k.restartedAt.IsZero() {
		at := k.restartedAt
		facts.RestartedAt = &at
	}
	facts.RestartError = k.restartErr
	return facts
}

// restartT3 runs `t3 service restart` for the runner's T3 Code home. On Linux the runner is a system service with no
// login session, so it reaches the person's user manager, which T3 Code's service lives in, at its runtime directory.
func (c *Client) restartT3(ctx context.Context) error {
	t3 := c.findT3(c.cfg.T3Home)
	if t3 == "" {
		return errors.New("T3 Code's t3 command is not installed on this computer")
	}
	env := append(os.Environ(), "T3CODE_HOME="+c.cfg.T3Home)
	if runtime.GOOS == "linux" {
		dir := os.Getenv("XDG_RUNTIME_DIR")
		if dir == "" {
			dir = "/run/user/" + strconv.Itoa(os.Getuid())
		}
		bus := filepath.Join(dir, "bus")
		if _, err := os.Stat(bus); err != nil {
			return fmt.Errorf("this account's user service manager isn't running (no %s), so T3 Code's service can't be restarted; turn on lingering with sudo loginctl enable-linger %s", bus, accountName())
		}
		env = append(env, "XDG_RUNTIME_DIR="+dir, "DBUS_SESSION_BUS_ADDRESS=unix:path="+bus)
	}
	ctx, cancel := context.WithTimeout(ctx, t3RestartTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, t3, "service", "restart")
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("t3 service restart failed (%w): %s", err, lastLine(out))
	}
	if strings.Contains(string(out), "not installed") {
		return fmt.Errorf("t3 service restart: %s", lastLine(out))
	}
	return nil
}

// accountName is the runner's own account name, for a command the person can run.
func accountName() string {
	if u, err := user.Current(); err == nil {
		return u.Username
	}
	return "$(id -un)"
}

// probeT3 reads T3 Code's version from its unauthenticated descriptor at addr, a loopback address, with no proxy.
func (c *Client) probeT3(ctx context.Context, addr string) (string, error) {
	client := &http.Client{Timeout: c.cfg.ConnectTimeout, Transport: &http.Transport{}}
	defer client.CloseIdleConnections()
	d, err := t3rpc.Describe(ctx, client, "http://"+addr)
	if err != nil {
		return "", err
	}
	return d.ServerVersion, nil
}

// answerPairToken mints a pairing token with T3 Code's own command and sends it back; the token is never logged.
func (c *Client) answerPairToken(ctx context.Context, conn *websocket.Conn, id string) {
	c.streams.Go(func() {
		defer c.recoverStream(id)
		token, err := c.mintPairToken(ctx)
		if err != nil {
			c.log.Warn("pairing token not minted", "runner", c.cfg.Name, "id", id, "error", err)
			c.sendFrame(ctx, conn, Frame{Type: FrameT3PairToken, ID: id, Error: err.Error()})
			return
		}
		c.sendFrame(ctx, conn, Frame{Type: FrameT3PairToken, ID: id, Token: token})
	})
}

func (c *Client) mintPairToken(ctx context.Context) (string, error) {
	if !c.cfg.Personal {
		return "", errors.New("this runner is not a personal runner")
	}
	t3 := c.findT3(c.cfg.T3Home)
	if t3 == "" {
		return "", errors.New("T3 Code's t3 command is not installed on this computer")
	}
	ctx, cancel := context.WithTimeout(ctx, pairTokenTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, t3, "auth", "pairing", "create", "--json", "--ttl", "5m", "--label", "Nexul")
	cmd.Env = append(os.Environ(), "T3CODE_HOME="+c.cfg.T3Home)
	out, err := cmd.Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return "", fmt.Errorf("t3 auth pairing create failed (%s): %s", exit.ProcessState, lastLine(exit.Stderr))
	}
	if err != nil {
		return "", fmt.Errorf("run t3 auth pairing create: %w", err)
	}
	var issued struct {
		Credential string `json:"credential"`
	}
	if err := json.Unmarshal(out, &issued); err != nil || issued.Credential == "" {
		return "", errors.New("t3 auth pairing create printed no token")
	}
	return issued.Credential, nil
}

// lastLine is the last non-empty line of a command's error output, which is where a CLI says what went wrong.
func lastLine(b []byte) string {
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	line := strings.TrimSpace(lines[len(lines)-1])
	if len(line) > 300 {
		line = strings.ToValidUTF8(line[:300], "")
	}
	return line
}

// findT3 is T3 Code's command: t3 on PATH, else the desktop app's launcher in home, else the command-line install.
func findT3(home string) string {
	if path, err := lookTool("t3"); err == nil {
		return path
	}
	launcher := "t3"
	if runtime.GOOS == "windows" {
		launcher = "t3.cmd"
	}
	candidates := []string{filepath.Join(home, "bin", launcher)}
	if userHome, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates, filepath.Join(userHome, ".local", "bin", launcher))
	}
	for _, path := range candidates {
		info, err := os.Stat(path)
		if err == nil && !info.IsDir() && (runtime.GOOS == "windows" || info.Mode()&0o111 != 0) { // Windows has no execute bit
			return path
		}
	}
	return ""
}
