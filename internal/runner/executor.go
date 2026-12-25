package runner

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/otal-labs/nexul/internal/platform/secretref"
)

// maxLogLen caps the log tail carried in a progress frame so a chatty step can't balloon it unbounded.
const maxLogLen = 4096

// CommandRunner executes one command and streams combined output to logf.
type CommandRunner func(ctx context.Context, dir string, logf func(string), name string, args ...string) error

// ShellCommandRunner streams stdout+stderr through logf; a non-zero exit carries the output tail in its error.
// A cancel ends it with everything it started.
func ShellCommandRunner(ctx context.Context, dir string, logf func(string), name string, args ...string) error {
	return runStoppable(ctx, commandStopWait, dir, logf, name, args...)
}

// stdoutAloneKey marks a command whose output is parsed: what it warns of on stderr goes into its error, not into the output.
type stdoutAloneKey struct{}

// extraEnvKey carries variables only the one command gets, so that a secret is neither in its arguments nor on the disk.
type extraEnvKey struct{}

// maskKey carries what hides a command's secrets, for the one text that is cut before the caller sees it: the tail of what a
// failed command printed.
type maskKey struct{}

func withMask(ctx context.Context, mask *strings.Replacer) context.Context {
	if mask == nil {
		return ctx
	}
	outer := maskIn(ctx)
	return context.WithValue(ctx, maskKey{}, func(s string) string { return outer(mask.Replace(s)) })
}

func maskIn(ctx context.Context) func(string) string {
	if mask, ok := ctx.Value(maskKey{}).(func(string) string); ok {
		return mask
	}
	return func(s string) string { return s }
}

// commandStopWait is how long a cancelled command may take to stop, and a child of a finished one to let go of its output:
// the next job waits for this one, so neither may take forever.
const commandStopWait = 10 * time.Second

func runStoppable(ctx context.Context, stopWait time.Duration, dir string, logf func(string), name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	if extra, ok := ctx.Value(extraEnvKey{}).([]string); ok {
		cmd.Env = append(os.Environ(), extra...)
	}
	killTree(cmd)
	if name == "git" {
		stopGit(cmd)
	}
	cmd.WaitDelay = stopWait
	var buf, warned bytes.Buffer
	lines := &lineWriter{linef: logf, buf: &buf}
	cmd.Stdout = lines
	cmd.Stderr = cmd.Stdout
	if ctx.Value(stdoutAloneKey{}) != nil {
		cmd.Stderr = &warned
	}
	err := cmd.Run()
	lines.flush()
	// It ended well, and only something it left behind still holds its output.
	if errors.Is(err, exec.ErrWaitDelay) && ctx.Err() == nil {
		return nil
	}
	if err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("cancelled: %w", ctx.Err())
		}
		tail := tailString(maskIn(ctx)(buf.String()+warned.String()), maxLogLen)
		// A binary that never ran (missing docker, bad path) produces no output; the exec error is all there is.
		if strings.TrimSpace(tail) == "" {
			tail = err.Error()
		}
		return fmt.Errorf("%s: %s", cmdString(name, args), tail)
	}
	return nil
}

// stopGit asks git to stop instead of killing it, so it takes its lock files along, and a clone its half-made directory,
// save a piece a child of it was still writing, which fetchStep builds on;
// after WaitDelay it is killed. Windows has no such signal and kills it at once.
func stopGit(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		if cmd.Process.Signal(syscall.SIGTERM) == nil {
			return nil
		}
		return cmd.Process.Kill()
	}
}

// Executor runs an assigned job; every method must honor ctx cancellation (a cancel frame aborts the job).
type Executor interface {
	Build(ctx context.Context, req DeployRequestedEvent, send func(Frame))
	Deploy(ctx context.Context, req DeployRequestedEvent, send func(Frame))
	// Discover scans the host's containers and networks for the import wizard (spec §3, §8).
	Discover(ctx context.Context) (DiscoverReport, error)
	// JoinNetworks handles a standalone join_networks request (network.go).
	JoinNetworks(ctx context.Context, gatewayContainer string, networks []string, send func(Frame))
	// SetRoutes handles a gateway_routes request (gatewayroutes.go).
	SetRoutes(ctx context.Context, gatewayContainer, routes string, send func(Frame))
	// Teardown removes a deleted managed stack's containers (teardown.go).
	Teardown(ctx context.Context, root, slug, strategy string, send func(Frame))
	// Upgrade starts `nexul upgrade` on the host for req.Version; send's error return reports a transport failure.
	Upgrade(ctx context.Context, req Frame, send func(Frame) error) error
	// Uninstall starts `nexul uninstall <kind> [name]` on the host, outside this runner's own service.
	Uninstall(ctx context.Context, kind, name string) error
	// Logs streams one logs_request's container output, ending with logs_end (containerlogs.go).
	Logs(ctx context.Context, req Frame, send func(Frame))
	// DockerID is which Docker this is, and StopLeft stops what a stack that moved away left running here (leftstop.go).
	DockerID(ctx context.Context) (string, error)
	StopLeft(ctx context.Context, f Frame) (said string, err error)
	// SleepStack stops a branch copy's containers and WakeStack starts them again (stacksleep.go).
	SleepStack(ctx context.Context, slug, strategy string) error
	WakeStack(ctx context.Context, req Frame) error
	// BuildImages builds a deploy's images for another machine and SaveImages writes them to w (imagebuild.go).
	BuildImages(ctx context.Context, req DeployRequestedEvent, platform string, send func(Frame)) ([]ImageTag, error)
	SaveImages(ctx context.Context, images []ImageTag, w io.Writer) error
	DropImages(ctx context.Context, images []ImageTag)
	// PlanBuild says how a repository would be built without a Dockerfile, and builds nothing (railpack.go).
	PlanBuild(ctx context.Context, req DeployRequestedEvent) (*RailpackPlan, error)
	// RunInContainer runs one container_run and returns its shell_result (containerrun.go).
	RunInContainer(ctx context.Context, req Frame, send func(Frame)) Frame
	// Database does one database_dump that needs no stream; SendDump and ReceiveDump are the two that do (databasedump.go).
	Database(ctx context.Context, req Frame) Frame
	SendDump(req Frame, stream io.ReadWriter) error
	ReceiveDump(req Frame, stream io.ReadWriter) error
	// ScanImages looks the containers' images up in the list of known vulnerabilities and ClearScanner removes the scanner,
	// its list and what a killed scan left (imagescan.go).
	ScanImages(ctx context.Context, containers []string) (ScanReport, error)
	ClearScanner(ctx context.Context)
}

// ExecutorConfig is the host executor's view of the runner's environment.
type ExecutorConfig struct {
	// GitToken authenticates private clones and never leaves the host.
	GitToken string
	// StackRoot is the checkout root a job falls back to when it names none.
	StackRoot string
	// Ctl is the `nexul` command upgrades and uninstalls go through.
	Ctl string
	// Streams runs `docker logs` with separate stdout and stderr; nil means ShellStreamRunner.
	Streams StreamRunner
	// Registry is the resolvers a deploy's secret references go through, read at each deploy because a manager can open
	// after start; nil means this runner holds no manager.
	Registry func() secretref.Registry
	// Fingerprints keeps what each deploy resolved for the secret check; nil keeps nothing.
	Fingerprints *Fingerprints
	// UnfinishedBuilds is this runner's own folder for notes of the builds it has under way (unfinished.go); "" keeps none.
	UnfinishedBuilds string
	// UnfinishedSwaps is the same for the compose swaps it has under way (swapnote.go).
	UnfinishedSwaps string
	// StateDir is where the runner keeps its files, shared by the runners of a machine; "" for one with none.
	StateDir string
}

// ShellExecutor runs builds and deploys on the host (ADR 0032).
type ShellExecutor struct {
	cmd CommandRunner
	// rawCmd hands its callback unmasked output, for callers that parse it; its errors are masked like cmd's.
	rawCmd  CommandRunner
	streams StreamRunner
	pipe    pipeRunner
	// feed runs a command with an input, its output and what it complains of apart.
	feed      feedRunner
	gitToken  string
	stackRoot string
	ctl       string
	// tempDir holds upgrade report files; reportPoll is how often a running upgrade's report is checked.
	tempDir    string
	reportPoll time.Duration
	// healthyTimeout and healthyPoll bound how long and how often a swap waits for its new container's healthcheck.
	healthyTimeout time.Duration
	healthyPoll    time.Duration
	log            *slog.Logger
	registry       func() secretref.Registry
	// fingerprints is shared with the secret check, so a copy of the executor made per deploy still writes the same files.
	fingerprints *Fingerprints
	unfinished   unfinishedBuilds
	// unfinishedSwaps is the folder of this runner's swap notes; "" keeps none.
	unfinishedSwaps string
	stateDir        string
	scans           scanHost
}

// NewShellExecutor wires the host executor; a nil cmd falls back to the real shell runner.
func NewShellExecutor(cmd CommandRunner, cfg ExecutorConfig, log *slog.Logger) *ShellExecutor {
	if cmd == nil {
		cmd = ShellCommandRunner
	}
	cmd = bounded(cmd)
	streams := cfg.Streams
	if streams == nil {
		streams = ShellStreamRunner
	}
	return &ShellExecutor{
		cmd: cmd, rawCmd: cmd, streams: streams, pipe: shellPipe, feed: shellFeed, gitToken: cfg.GitToken, stackRoot: cfg.StackRoot, ctl: cfg.Ctl,
		tempDir: os.TempDir(), reportPoll: 2 * time.Second, healthyTimeout: healthyTimeout, healthyPoll: healthyPoll, log: log, registry: cfg.Registry,
		fingerprints: cfg.Fingerprints, unfinished: unfinishedBuilds{dir: cfg.UnfinishedBuilds, log: log},
		unfinishedSwaps: cfg.UnfinishedSwaps, stateDir: cfg.StateDir, scans: realScanHost(),
	}
}

// Discover scans this host's docker containers and networks (spec §3); selfID (os.Hostname()) excludes the
// runner's own container and its compose project from the report.
func (e *ShellExecutor) Discover(ctx context.Context) (DiscoverReport, error) {
	selfID, _ := os.Hostname() //nolint:errcheck // without a hostname the report also lists the runner's own container, which is harmless
	return discoverHost(ctx, e.cmd, selfID)
}

// Build executes an assigned build job; a repo-driven request also deploys the result, no registry hop in v1.
func (e *ShellExecutor) Build(ctx context.Context, req DeployRequestedEvent, send func(Frame)) {
	defer e.recoverAndReport(send, Frame{Type: FrameDeployResult, ID: req.ID})
	if req.Repo != "" {
		e.repoBuildAndDeploy(ctx, req, send)
		return
	}
	e.stepBuild(ctx, req, send)
}

// repoBuildAndDeploy: a cancelled build reports only build_result; the cancel frame owns the terminal deploy state.
func (e *ShellExecutor) repoBuildAndDeploy(ctx context.Context, req DeployRequestedEvent, send func(Frame)) {
	var commit, builtWith string
	send = stampBuild(send, &commit, &builtWith)
	logs := newLogStream(req.ID, send)
	defer logs.close()
	e, req, send, err := e.withSecrets(ctx, req, send, logs)
	if err != nil {
		e.failBuild(req, send, err)
		return
	}
	req = withPort(req)
	checkout, err := e.checkoutPath(req)
	if err != nil {
		e.failBuild(req, send, err)
		return
	}

	tag := e.imageTag(req)
	var steps []buildStep
	if e.reuseImage(ctx, req, tag, logs) {
		commit = req.Ref
	}
	if commit == "" && req.NoClone != "" {
		e.failBuild(req, send, fmt.Errorf("the image to go back to is gone from this machine, and its commit can't be built again now: %s. What runs is untouched; try again later", req.NoClone))
		return
	}
	if commit == "" {
		steps, err = e.buildSteps(req, checkout, tag)
	}
	if err != nil {
		e.failBuild(req, send, err)
		return
	}
	for i, st := range steps {
		if ctx.Err() != nil {
			send(Frame{Type: FrameBuildResult, ID: req.ID, Status: BuildStatusFailed, Error: "cancelled"})
			return
		}
		send(Frame{Type: FrameBuildProgress, ID: req.ID, Step: i + 1, Total: len(steps), Log: st.label})
		var buf bytes.Buffer
		stream := logs.step(st.phase, st.label)
		logStep := func(s string) {
			_, _ = buf.WriteString(s)
			stream(s)
		}
		stepErr := st.run(ctx, logStep)
		logs.flush()
		log := tailString(buf.String(), maxLogLen)
		if stepErr != nil {
			e.log.Warn("build step failed", "id", req.ID, "step", st.label, "error", stepErr)
			send(Frame{Type: FrameBuildProgress, ID: req.ID, Step: i + 1, Total: len(steps), Log: log})
			send(Frame{Type: FrameBuildResult, ID: req.ID, Status: BuildStatusFailed, Error: stepErr.Error()})
			send(Frame{Type: FrameDeployResult, ID: req.ID, Status: DeployStatusFailed, Error: stepErr.Error()})
			return
		}
		send(Frame{Type: FrameBuildProgress, ID: req.ID, Step: i + 1, Total: len(steps), Log: log})
		if st.phase == LogPhaseCheckout {
			commit, builtWith = e.headCommit(ctx, checkout), builderOf(req, checkout)
		}
	}
	send(Frame{Type: FrameBuildResult, ID: req.ID, Status: BuildStatusSuccess, Artifacts: []string{tag}})

	e.deployBuilt(ctx, req, tag, checkout, send, logs)
}

// stampBuild puts the checkout's commit on every deploy_result so a retry rebuilds it, not the branch's newer tip, and what
// built it.
func stampBuild(send func(Frame), commit, builtWith *string) func(Frame) {
	return func(f Frame) {
		if f.Type == FrameDeployResult {
			f.Commit, f.BuiltWith = *commit, *builtWith
		}
		send(f)
	}
}

// headCommit is the checkout's HEAD; empty when git cannot say, which leaves the deploy without a recorded commit.
func (e *ShellExecutor) headCommit(ctx context.Context, checkout string) string {
	out, err := e.outputIn(ctx, checkout, "git", "rev-parse", "HEAD")
	if err != nil {
		return ""
	}
	return out
}

// checkoutPath resolves the persistent checkout dir for a repo-driven request: "<stack_root>/stacks/<slug>/repo",
// cloned once and refreshed in place on every later build, never deleted by a deploy (spec §4 step 1). A job
// without a stack root uses the runner's own.
func (e *ShellExecutor) checkoutPath(req DeployRequestedEvent) (string, error) {
	root := req.StackRoot
	if root == "" {
		root = e.stackRoot
	}
	if root == "" || req.StackSlug == "" {
		return "", fmt.Errorf("stack_root and stack_slug are required for a repo-driven deploy")
	}
	return filepath.Join(root, "stacks", req.StackSlug, "repo"), nil
}

// buildSteps: the checkout, then the image build; compose builds every service from the repo's compose file
// as its own step so the build output streams like the run strategy's, with `up` left to the deploy phase.
func (e *ShellExecutor) buildSteps(req DeployRequestedEvent, checkout, tag string) ([]buildStep, error) {
	if err := os.MkdirAll(filepath.Dir(checkout), 0o755); err != nil {
		return nil, fmt.Errorf("create stack root: %w", err)
	}
	steps := []buildStep{e.checkoutStep(req, checkout)}
	if req.Railpack != nil {
		steps[0] = refuseCompose(steps[0], checkout)
	}
	if req.BuildOn != "" && req.remote != nil {
		return append(steps, e.remoteStep(req, checkout)), nil
	}
	if req.Railpack != nil {
		return append(steps, e.railpackStep(req, checkout, tag)), nil
	}
	switch req.Strategy {
	case "compose":
		args := composeArgs(req, "build")
		steps = append(steps, buildStep{
			phase: LogPhaseBuild,
			label: cmdString("docker", args),
			run: func(ctx context.Context, logf func(string)) error {
				// The .env must exist before build, not just up: compose interpolates build args from it too.
				if err := writeComposeEnv(checkout, req); err != nil {
					return err
				}
				return e.cmd(ctx, checkout, logf, "docker", args...)
			},
		})
	case "run", "":
		steps = append(steps, buildStep{
			phase: LogPhaseBuild,
			label: "docker build " + tag,
			run: func(ctx context.Context, logf func(string)) error {
				return e.buildDockerfile(ctx, req, checkout, tag, logf)
			},
		})
	default:
		return nil, fmt.Errorf("unsupported build strategy %q", req.Strategy)
	}
	return steps, nil
}

func (e *ShellExecutor) buildDockerfile(ctx context.Context, req DeployRequestedEvent, checkout, tag string, logf func(string)) error {
	args := []string{"build"}
	dockerfile := "Dockerfile"
	if req.Dockerfile != "" {
		args = append(args, "-f", req.Dockerfile)
		dockerfile = req.Dockerfile
	}
	args = append(args, buildArgs(filepath.Join(checkout, dockerfile), req.Env)...)
	if req.StackID != "" {
		args = append(args, "--label", builtForLabel+"="+req.StackID)
	}
	args = append(args, "-t", tag, ".")
	return e.cmd(ctx, checkout, logf, "docker", args...)
}

// buildArgs passes the stack's value for each ARG the Dockerfile declares, as a compose build reads them from its
// .env; a value the Dockerfile does not declare, a secret among them, never reaches the build.
func buildArgs(dockerfile string, env map[string]string) []string {
	data, err := os.ReadFile(dockerfile)
	if err != nil {
		return nil // docker build reports a missing Dockerfile itself.
	}
	var args []string
	passed := map[string]bool{}
	for line := range strings.Lines(string(data)) {
		fields := strings.Fields(line)
		if len(fields) < 2 || !strings.EqualFold(fields[0], "ARG") {
			continue
		}
		for _, f := range fields[1:] {
			name, _, _ := strings.Cut(f, "=")
			value, ok := env[name]
			if !ok || passed[name] {
				continue
			}
			passed[name] = true
			args = append(args, "--build-arg", name+"="+value)
		}
	}
	return args
}

// checkoutStep clones once, then fetches and force-checks out the ref in place on every later build — the
// persistent checkout is never deleted by a deploy (spec §4 step 1).
func (e *ShellExecutor) checkoutStep(req DeployRequestedEvent, checkout string) buildStep {
	if _, err := os.Stat(filepath.Join(checkout, ".git")); err == nil {
		return e.fetchStep(req, checkout)
	}
	return e.cloneStep(req, checkout)
}

// gitAuth is the flags a clone or fetch authenticates with, and what clears them away. The server's per-job token wins;
// the runner's own, GitHub's, is the fallback and never goes to a connected host.
func (e *ShellExecutor) gitAuth(req DeployRequestedEvent) ([]string, func(), error) {
	if req.GitURL != "" {
		return hostGitAuth(req.GitURL, req.GitToken, req.GitCACert)
	}
	token := cmp.Or(req.GitToken, e.gitToken)
	if token == "" {
		return nil, func() {}, nil
	}
	return []string{"-c", "http.extraheader=" + basicAuthHeader(token)}, func() {}, nil
}

// hostGitAuth keeps a connected host's token, which outlives the job and may open more than one repository, in a file
// only this user reads rather than on the command line, sends it to url alone, and follows no redirect with it.
func hostGitAuth(url, token, caCert string) ([]string, func(), error) {
	dropOldGitAuth(time.Now())
	dir, err := os.MkdirTemp("", gitAuthDir)
	if err != nil {
		return nil, nil, fmt.Errorf("keep the git credentials: %w", err)
	}
	done := func() { _ = os.RemoveAll(dir) } //nolint:errcheck // left behind, it is still this user's alone
	config := "[http]\n\tfollowRedirects = false\n[http " + gitQuote(url) + "]\n\textraheader = " + gitQuote(basicAuthHeader(token)) + "\n"
	if caCert != "" {
		ca := filepath.Join(dir, "ca.pem")
		if err := os.WriteFile(ca, []byte(caCert), 0o600); err != nil {
			done()
			return nil, nil, fmt.Errorf("keep the git host's certificate: %w", err)
		}
		config += "\tsslCAInfo = " + gitQuote(filepath.ToSlash(ca)) + "\n"
	}
	path := filepath.Join(dir, "config")
	if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
		done()
		return nil, nil, fmt.Errorf("keep the git credentials: %w", err)
	}
	return []string{"-c", "include.path=" + filepath.ToSlash(path)}, done, nil
}

// gitAuthDir names the folders hostGitAuth makes in the system's temporary one.
const gitAuthDir = "nexul-git-"

// dropOldGitAuth removes what a runner killed during a clone left behind; no clone takes a day.
func dropOldGitAuth(now time.Time) {
	dirs, _ := filepath.Glob(filepath.Join(os.TempDir(), gitAuthDir+"*")) //nolint:errcheck // the pattern is well formed
	for _, dir := range dirs {
		if info, err := os.Lstat(dir); err == nil && info.IsDir() && now.Sub(info.ModTime()) > 24*time.Hour {
			_ = os.RemoveAll(dir) //nolint:errcheck // another user's stays, which this runner did not leave
		}
	}
}

// gitQuote writes s as a git config value or subsection.
func gitQuote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", "").Replace(s) + `"`
}

// basicAuthHeader is the header git sends GitHub to clone with an App or connector token.
func basicAuthHeader(token string) string {
	return "Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+token))
}

// cloneStep injects the git token via http.extraheader, never the URL, so it can't leak into process listings.
func (e *ShellExecutor) cloneStep(req DeployRequestedEvent, checkout string) buildStep {
	return buildStep{
		phase: LogPhaseCheckout,
		label: "clone " + req.Repo + "@" + req.Ref,
		run: func(ctx context.Context, logf func(string)) error {
			auth, done, err := e.gitAuth(req)
			if err != nil {
				return err
			}
			defer done()
			url := cloneURL(req)
			if commitID.MatchString(req.Ref) {
				return e.cloneCommit(ctx, req, auth, url, checkout, logf)
			}
			args := append(auth, "clone", "--depth", "1", "--branch", req.Ref, url, checkout)
			return e.cmd(ctx, "", logf, "git", args...)
		},
	}
}

func cloneURL(req DeployRequestedEvent) string {
	if req.GitURL != "" {
		return req.GitURL
	}
	return "https://github.com/" + req.Repo + ".git"
}

// commitID matches a full commit id, which `git clone --branch` cannot take.
var commitID = regexp.MustCompile(`^[0-9a-f]{40}$`)

func (e *ShellExecutor) cloneCommit(ctx context.Context, req DeployRequestedEvent, auth []string, url, checkout string, logf func(string)) error {
	clone := append(slices.Clone(auth), "clone", "--depth", "1", "--no-checkout", url, checkout)
	if err := e.cmd(ctx, "", logf, "git", clone...); err != nil {
		return err
	}
	fetch := append(slices.Clone(auth), "fetch", "--depth", "1", "origin", req.Ref)
	if err := e.cmd(ctx, checkout, logf, "git", fetch...); err != nil {
		return err
	}
	return e.cmd(ctx, checkout, logf, "git", "checkout", "--detach", req.Ref)
}

// fetchStep refreshes an existing persistent checkout in place: fetch the ref, then force-checkout it (spec §4). A git
// killed in here before, by a power cut say, may have left locks, or a clone that never got to its remote or its first
// files; the client runs one job at a time, so no lock found now is in use.
func (e *ShellExecutor) fetchStep(req DeployRequestedEvent, checkout string) buildStep {
	return buildStep{
		phase: LogPhaseCheckout,
		label: "fetch " + req.Repo + "@" + req.Ref,
		run: func(ctx context.Context, logf func(string)) error {
			clearGitLocks(filepath.Join(checkout, ".git"))
			if err := e.rawCmd(ctx, checkout, func(string) {}, "git", "init", "--quiet"); err != nil {
				return err
			}
			auth, done, err := e.gitAuth(req)
			if err != nil {
				return err
			}
			defer done()
			args := append(auth, "fetch", "--depth", "1", cloneURL(req), req.Ref)
			if err := e.cmd(ctx, checkout, logf, "git", args...); err != nil {
				return err
			}
			if err := e.cmd(ctx, checkout, logf, "git", "checkout", "--force", "FETCH_HEAD"); err != nil {
				return err
			}
			return e.dropOldVariables(checkout)
		},
	}
}

// dropOldVariables takes what earlier deploys left in the checkout's .env files before it is built: an image that copies the
// folder would hold the stack's variables, once it builds a Dockerfile or its compose file moved, or a token that still
// works. A compose build writes its own .env again, and git has just given back one the repository ships.
func (e *ShellExecutor) dropOldVariables(checkout string) error {
	if err := e.eachEnvFile(checkout, forgetVariables); err != nil {
		return fmt.Errorf("remove an earlier deploy's variables: %w", err)
	}
	return nil
}

// clearGitLocks removes every lock file git keeps outside its object store. One that stays makes the next git command
// fail and name it, so nothing is reported here.
func clearGitLocks(gitDir string) {
	_ = filepath.WalkDir(gitDir, func(path string, d fs.DirEntry, err error) error { //nolint:errcheck // see above
		if err != nil {
			return nil //nolint:nilerr // a folder that cannot be read is left to git to report
		}
		if d.IsDir() && path == filepath.Join(gitDir, "objects") {
			return filepath.SkipDir
		}
		if !d.IsDir() && strings.HasSuffix(path, ".lock") {
			_ = os.Remove(path) //nolint:errcheck // see above
		}
		return nil
	})
}

// deployBuilt starts the locally-built image on this runner; no registry hop.
func (e *ShellExecutor) deployBuilt(ctx context.Context, req DeployRequestedEvent, tag, checkout string, send func(Frame), logs *logStream) {
	req.Image = tag
	send(Frame{Type: FrameDeployProgress, ID: req.ID, Phase: DeployPhaseStarting})
	err := addContainerEnv(checkout, &req)
	if err == nil {
		err = e.startBuilt(ctx, req, checkout, logs)
	}
	if err != nil {
		e.log.Warn("deploy start failed", "id", req.ID, "error", err)
		send(Frame{Type: FrameDeployResult, ID: req.ID, Status: DeployStatusFailed, Error: err.Error()})
		return
	}
	send(Frame{Type: FrameDeployProgress, ID: req.ID, Phase: DeployPhaseHealthy})
	if req.GatewayContainer != "" {
		e.joinGatewayNetworks(ctx, req, logs)
	}
	services, whole := e.observe(ctx, req)
	e.removeOldImages(ctx, req, logs)
	send(Frame{Type: FrameDeployResult, ID: req.ID, Status: DeployStatusHealthy, Address: primaryAddress(services, req.Network), Services: services, ServicesPartial: !whole})
}

// startBuilt runs the freshly checked-out stack: compose as a named project from the checkout directory (so
// bind mounts resolve against it), or a run-strategy container named after the slug (spec §4 step 2).
func (e *ShellExecutor) startBuilt(ctx context.Context, req DeployRequestedEvent, checkout string, logs *logStream) error {
	switch req.Strategy {
	case "compose":
		return e.composeUp(ctx, req, checkout, logs)
	case "run", "":
		return e.runContainer(ctx, req, logs)
	default:
		return fmt.Errorf("unsupported deploy strategy %q", req.Strategy)
	}
}

// composeArgs renders `compose -p <slug> [-f <path>] <verb...>`, the project flags every compose call shares.
func composeArgs(req DeployRequestedEvent, verb ...string) []string {
	args := []string{"compose", "-p", req.StackSlug}
	if req.ComposePath != "" {
		args = append(args, "-f", req.ComposePath)
	}
	return append(args, verb...)
}

// replaceContainer replaces the slug's previous container with a fresh `docker run`; only the run itself is
// streamed, since the rm and network probes are expected to fail on a first deploy and say nothing useful.
// The label names the container and image but never the args: env values ride `-e` and are secrets.
func (e *ShellExecutor) replaceContainer(ctx context.Context, req DeployRequestedEvent, leftovers []string, logs *logStream) error {
	if err := takeOver(ctx); err != nil {
		return err
	}
	// The leftovers of a swap the runner died in would otherwise keep running beside it.
	_ = e.cmd(ctx, "", discardLog, "docker", append([]string{"rm", "-f", req.StackSlug}, leftovers...)...) //nolint:errcheck // a missing container is the normal answer
	e.ensureNetwork(ctx, req.Network)
	label := "docker run --name " + req.StackSlug + " " + req.Image
	if err := e.runStreamed(ctx, "", logs, label, "docker", runArgsNamed(req, req.StackSlug)...); err != nil {
		return err
	}
	return e.waitUp(ctx, req, logs)
}

// runStreamed runs one deploy-phase command with its output streamed under label, flushing when it ends.
func (e *ShellExecutor) runStreamed(ctx context.Context, dir string, logs *logStream, label, name string, args ...string) error {
	defer logs.flush()
	return e.cmd(ctx, dir, logs.step(LogPhaseDeploy, label), name, args...)
}

// ensureNetwork creates the run stack's docker network when it does not exist yet: a fresh run stack names its
// own `<slug>_default`, and `docker run --network` refuses a name it cannot find. "already exists" is the
// normal answer on every later deploy, so the error is ignored; a real failure surfaces at `docker run`.
func (e *ShellExecutor) ensureNetwork(ctx context.Context, network string) {
	if network == "" {
		return
	}
	_ = e.cmd(ctx, "", discardLog, "docker", "network", "create", network) //nolint:errcheck // already exists is the normal answer; a real failure surfaces at docker run
}

// envMark is the first line of a .env that Nexul wrote, which tells it from one the repository ships or a person made.
const envMark = "# Written by Nexul from the stack's environment\n"

// writeComposeEnv puts the stack's env values in a .env file beside the compose file, which is where compose
// reads `${VAR}` interpolation from and what an `env_file: .env` entry points at. With no env set, a .env of the
// repository or of a person stays as it is, and one Nexul wrote, for values taken away since or for a deleted stack of
// the name, is emptied, as a missing one is made, so `env_file: .env` never fails the start; when values are set, Nexul's win.
func writeComposeEnv(checkout string, req DeployRequestedEvent) error {
	dir := filepath.Join(checkout, filepath.Dir(req.ComposePath))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create compose dir: %w", err)
	}
	path := filepath.Join(dir, ".env")
	if len(req.Env) > 0 {
		return writeSecretFile(path, envMark+envLines(req.Env))
	}
	if info, err := os.Stat(path); err == nil && !writtenByNexul(path) {
		if !info.Mode().IsRegular() {
			return nil
		}
		return dropContainerEnv(path)
	}
	return writeSecretFile(path, "")
}

func envLines(env map[string]string) string {
	var b strings.Builder
	for _, k := range slices.Sorted(maps.Keys(env)) {
		b.WriteString(k + "=" + env[k] + "\n")
	}
	return b.String()
}

func writeSecretFile(path, text string) error {
	// A file that is there keeps its mode, and git gives one the repository ships to everybody on the machine.
	_ = os.Chmod(path, 0o600) //nolint:errcheck // most often there is none; the write reports a file it cannot have
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		return fmt.Errorf("write compose env: %w", err)
	}
	return nil
}

// containerEnvMark starts the lines a deploy adds to .env for its containers alone.
const containerEnvMark = "# Added by Nexul for this deploy's containers\n"

// dropContainerEnv takes a deploy's added lines out of a .env that is otherwise the repository's, so that neither a build
// whose image copies the folder nor the next stack of the name holds them.
func dropContainerEnv(path string) error {
	text, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrPermission) {
		return nil // not one Nexul wrote to
	}
	if err != nil {
		return fmt.Errorf("read compose env: %w", err)
	}
	kept, _, added := strings.Cut(string(text), containerEnvMark)
	if !added {
		return nil
	}
	return writeSecretFile(path, kept)
}

// withContainerEnv is the env a deploy's containers start with. Only what starts them asks for it.
func withContainerEnv(req DeployRequestedEvent) map[string]string {
	if len(req.ContainerEnv) == 0 {
		return req.Env
	}
	env := make(map[string]string, len(req.Env)+len(req.ContainerEnv))
	maps.Copy(env, req.Env)
	maps.Copy(env, req.ContainerEnv)
	return env
}

// addContainerEnv gives a built stack its containers' own variables once the build is over: a run stack in its env, a
// compose stack at the end of its .env, where the last line for a name wins.
func addContainerEnv(checkout string, req *DeployRequestedEvent) error {
	if len(req.ContainerEnv) == 0 {
		return nil
	}
	req.Env = withContainerEnv(*req)
	if req.Strategy != "compose" {
		return nil
	}
	path := filepath.Join(checkout, filepath.Dir(req.ComposePath), ".env")
	text, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("read compose env: %w", err)
	}
	kept, _, _ := strings.Cut(string(text), containerEnvMark)
	if kept != "" && !strings.HasSuffix(kept, "\n") {
		kept += "\n"
	}
	return writeSecretFile(path, kept+containerEnvMark+envLines(req.ContainerEnv))
}

func writtenByNexul(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }() //nolint:errcheck // only read
	first := make([]byte, len(envMark))
	_, err = io.ReadFull(f, first)
	return err == nil && string(first) == envMark
}

// removeEnvFiles removes each .env Nexul wrote in a deleted stack's checkout, and what a deploy added to one it did not. A
// service template's stays, in a folder of its own: its values were made up by Nexul, and the volumes that stay may open
// with nothing else.
func (e *ShellExecutor) removeEnvFiles(root, slug string) {
	checkout, err := e.checkoutPath(DeployRequestedEvent{StackRoot: root, StackSlug: slug})
	if err != nil {
		return // a runner that knows no root has checked nothing out
	}
	err = e.eachEnvFile(checkout, forgetVariables)
	if err != nil {
		e.log.Warn("variables of a deleted stack not removed", "stack", slug, "error", err)
	}
}

// forgetVariables removes a .env Nexul wrote, and takes what a deploy added out of any other.
func forgetVariables(path string) error {
	if writtenByNexul(path) {
		return os.Remove(path)
	}
	return dropContainerEnv(path)
}

// eachEnvFile runs do on every .env file in checkout. A folder or a file the runner may not read is passed by: a container
// made it for itself, Nexul wrote nothing there, and a build run by the same user can't read it either. So is one that a
// container deletes meanwhile.
func (e *ShellExecutor) eachEnvFile(checkout string, do func(path string) error) error {
	return filepath.WalkDir(checkout, func(path string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission) && d != nil {
			return nil
		}
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		if !d.Type().IsRegular() || d.Name() != ".env" {
			return nil
		}
		f, err := os.Open(path)
		if errors.Is(err, fs.ErrPermission) {
			e.log.Warn("passed by a .env this runner may not read", "path", path)
			return nil
		}
		if err == nil {
			_ = f.Close() //nolint:errcheck // only opened to see that it can be
			err = do(path)
		}
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	})
}

// imageTag stays on the runner (no registry address needed); the deploy id makes each build distinct for rollback.
func (e *ShellExecutor) imageTag(req DeployRequestedEvent) string {
	name := sanitizeImageName(req.StackSlug)
	if name == "" {
		name = "service"
	}
	return name + ":" + req.ID
}

// sanitizeImageName maps characters Docker image names reject onto dashes.
func sanitizeImageName(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '.' || r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	return b.String()
}

func (e *ShellExecutor) failBuild(req DeployRequestedEvent, send func(Frame), err error) {
	send(Frame{Type: FrameBuildResult, ID: req.ID, Status: BuildStatusFailed, Error: err.Error()})
	send(Frame{Type: FrameDeployResult, ID: req.ID, Status: DeployStatusFailed, Error: err.Error()})
}

// buildStep is one ordered command in a build phase, labelled for progress frames and the deploy log.
type buildStep struct {
	phase string
	label string
	run   func(ctx context.Context, logf func(string)) error
}

// stepBuild is the legacy steps-driven build path: each step is a shell command in an ephemeral temp dir.
func (e *ShellExecutor) stepBuild(ctx context.Context, req DeployRequestedEvent, send func(Frame)) {
	defer e.recoverAndReport(send, Frame{Type: FrameBuildResult, ID: req.ID})
	if len(req.Steps) == 0 {
		send(Frame{Type: FrameBuildResult, ID: req.ID, Status: BuildStatusSuccess})
		return
	}
	workdir, err := os.MkdirTemp("", "nexul-build-*")
	if err != nil {
		send(Frame{Type: FrameBuildResult, ID: req.ID, Status: BuildStatusFailed, Error: err.Error()})
		return
	}
	defer func() {
		if rerr := os.RemoveAll(workdir); rerr != nil {
			e.log.Debug("remove build workdir", "workdir", workdir, "error", rerr)
		}
	}()

	logs := newLogStream(req.ID, send)
	defer logs.close()
	for i, step := range req.Steps {
		if ctx.Err() != nil {
			send(Frame{Type: FrameBuildResult, ID: req.ID, Status: BuildStatusFailed, Error: "cancelled"})
			return
		}
		send(Frame{Type: FrameBuildProgress, ID: req.ID, Step: i + 1, Total: len(req.Steps)})
		var buf bytes.Buffer
		stream := logs.step(LogPhaseBuild, step)
		logStep := func(s string) {
			_, _ = buf.WriteString(s)
			stream(s)
		}
		stepErr := e.cmd(ctx, workdir, logStep, "sh", "-c", step)
		logs.flush()
		progress := Frame{Type: FrameBuildProgress, ID: req.ID, Step: i + 1, Total: len(req.Steps), Log: tailString(buf.String(), maxLogLen)}
		send(progress)
		if stepErr != nil {
			e.log.Warn("build step failed", "id", req.ID, "step", i+1, "error", stepErr)
			send(Frame{Type: FrameBuildResult, ID: req.ID, Status: BuildStatusFailed, Error: stepErr.Error()})
			return
		}
	}
	send(Frame{Type: FrameBuildResult, ID: req.ID, Status: BuildStatusSuccess})
}

// Deploy pulls the image (or takes the machine's own copy), starts the service, then reports the phases and a terminal deploy_result.
func (e *ShellExecutor) Deploy(ctx context.Context, req DeployRequestedEvent, send func(Frame)) {
	defer e.recoverAndReport(send, Frame{Type: FrameDeployResult, ID: req.ID})
	logs := newLogStream(req.ID, send)
	defer logs.close()
	e, req, send, err := e.withSecrets(ctx, req, send, logs)
	if err != nil {
		e.log.Warn("deploy secrets not resolved", "id", req.ID, "error", err)
		send(Frame{Type: FrameDeployResult, ID: req.ID, Status: DeployStatusFailed, Error: err.Error()})
		return
	}
	if req.ComposeFile != "" {
		e.deployComposeFile(ctx, req, send, logs)
		return
	}
	req = withPort(req)
	send(Frame{Type: FrameDeployProgress, ID: req.ID, Phase: DeployPhasePulling})
	if err := e.pull(ctx, req.Image, logs); err != nil {
		e.log.Warn("deploy pull failed", "id", req.ID, "error", err)
		send(Frame{Type: FrameDeployResult, ID: req.ID, Status: DeployStatusFailed, Error: err.Error()})
		return
	}
	send(Frame{Type: FrameDeployProgress, ID: req.ID, Phase: DeployPhaseStarting})
	req.Env = withContainerEnv(req)
	if err := e.start(ctx, req, logs); err != nil {
		e.log.Warn("deploy start failed", "id", req.ID, "error", err)
		send(Frame{Type: FrameDeployResult, ID: req.ID, Status: DeployStatusFailed, Error: err.Error()})
		return
	}
	send(Frame{Type: FrameDeployProgress, ID: req.ID, Phase: DeployPhaseHealthy})
	if req.GatewayContainer != "" {
		e.joinGatewayNetworks(ctx, req, logs)
	}
	services, whole := e.observe(ctx, req)
	send(Frame{Type: FrameDeployResult, ID: req.ID, Status: DeployStatusHealthy, Address: primaryAddress(services, req.Network), Services: services, ServicesPartial: !whole})
}

// claimVolumes refuses a stack's first deploy here when a volume it would make already exists, before anything is written or
// started: a deleted stack leaves its volumes under its name, and they may hold another project's data. The folder keeps
// the id of the stack that made them, so a first deploy that failed can be tried again.
func (e *ShellExecutor) claimVolumes(ctx context.Context, req DeployRequestedEvent, dir string) error {
	owner := filepath.Join(dir, "stack-id")
	if id, err := os.ReadFile(owner); len(req.NewVolumes) == 0 || (err == nil && string(id) == req.StackID) {
		return nil
	}
	out, err := e.output(ctx, "docker", "volume", "ls", "--format", "{{.Name}}")
	if err != nil {
		return fmt.Errorf("look for volumes another stack left: %w", err)
	}
	there := strings.Fields(out)
	for _, v := range req.NewVolumes {
		if slices.Contains(there, v) {
			return fmt.Errorf("the volume %s is already on this machine, left by a deleted stack of the same name or made by hand, and may hold another project's data. Make the stack again under another name, or have someone who knows the data is not needed run docker volume rm %s on the machine, then deploy again", v, v)
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create the stack's folder: %w", err)
	}
	if err := os.WriteFile(owner, []byte(req.StackID), 0o600); err != nil {
		return fmt.Errorf("note whose volumes these are: %w", err)
	}
	return nil
}

// deployComposeFile deploys a compose file that came with the job, from a folder of its own beside where a checkout goes.
func (e *ShellExecutor) deployComposeFile(ctx context.Context, req DeployRequestedEvent, send func(Frame), logs *logStream) {
	checkout, err := e.checkoutPath(req)
	dir := filepath.Join(filepath.Dir(checkout), "template")
	req.ComposePath = "compose.yaml"
	if err == nil {
		err = e.claimVolumes(ctx, req, dir)
	}
	if err == nil {
		err = writeComposeEnv(dir, req)
	}
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, req.ComposePath), []byte(req.ComposeFile), 0o600)
	}
	if err != nil {
		e.log.Warn("deploy compose file not written", "id", req.ID, "error", err)
		send(Frame{Type: FrameDeployResult, ID: req.ID, Status: DeployStatusFailed, Error: err.Error()})
		return
	}
	e.deployBuilt(ctx, req, "", dir, send, logs)
}

// pull fetches the image fresh from its registry. An image built on this machine has no registry to come from, so when
// its pull fails the copy already here starts; one that came from a registry still fails, so a registry outage never
// starts a stale copy.
func (e *ShellExecutor) pull(ctx context.Context, image string, logs *logStream) error {
	err := e.runStreamed(ctx, "", logs, "docker pull "+image, "docker", "pull", image)
	if err == nil {
		return nil
	}
	if !e.builtHere(ctx, image) {
		return err
	}
	logs.step(LogPhaseDeploy, "no registry gave "+image+"; it was built on this machine, and that copy starts")
	return nil
}

// primaryAddress keeps deploy_result.address populated from the observation report, for consumers that haven't
// moved onto Services yet; an empty network takes the first reported network, matching the old runAddress.
func primaryAddress(services []ObservedService, network string) string {
	if len(services) == 0 {
		return ""
	}
	nets := services[0].Networks
	if network != "" {
		for _, n := range nets {
			if n.Name == network {
				return n.Address
			}
		}
		return ""
	}
	if len(nets) == 0 {
		return ""
	}
	return nets[0].Address
}

// output runs a command through the same CommandRunner seam as everything else, collecting stdout instead of streaming it.
func (e *ShellExecutor) output(ctx context.Context, name string, args ...string) (string, error) {
	return e.outputIn(ctx, "", name, args...)
}

// outputIn is what a command run in dir prints on stdout, for callers that parse it.
func (e *ShellExecutor) outputIn(ctx context.Context, dir, name string, args ...string) (string, error) {
	var buf bytes.Buffer
	if err := e.rawCmd(context.WithValue(ctx, stdoutAloneKey{}, true), dir, func(s string) { buf.WriteString(s) }, name, args...); err != nil {
		return "", err
	}
	return strings.TrimSpace(buf.String()), nil
}

// runArgsNamed builds `docker run` for the run strategy, naming the container name: the stack's slug, or a swap's new container.
// The container survives a host reboot on its own (unless-stopped: a deliberate stop stays stopped); compose
// stacks carry their own restart policy.
func runArgsNamed(req DeployRequestedEvent, name string) []string {
	// host.docker.internal is how a container reaches a service on the host, such as a native Nexul server.
	args := []string{"run", "-d", "--restart", "unless-stopped", "--name", name, "--label", stackLabel + "=" + req.StackSlug, "--add-host", "host.docker.internal:host-gateway"}
	if req.Network != "" {
		args = append(args, "--network", req.Network)
	}
	for _, p := range req.Ports {
		args = append(args, "-p", p)
	}
	if req.Railpack != nil {
		// Its image names no port, and the stack's page and its hostnames go by what the container exposes.
		args = append(args, "--expose", strconv.Itoa(req.Railpack.Port))
	}
	for _, m := range req.Mounts {
		args = append(args, "-v", m)
	}
	for _, k := range slices.Sorted(maps.Keys(req.Env)) {
		args = append(args, "-e", k+"="+req.Env[k])
	}
	return append(append(args, req.Image), req.Command...)
}

// start runs a pre-built image directly (no repo, no checkout). Compose always needs its repo's compose file, so
// a plain (non-repo-driven) deploy only ever supports the run strategy; compose goes through Build.
func (e *ShellExecutor) start(ctx context.Context, req DeployRequestedEvent, logs *logStream) error {
	switch req.Strategy {
	case "run", "":
		return e.runContainer(ctx, req, logs)
	default:
		return fmt.Errorf("unsupported deploy strategy %q", req.Strategy)
	}
}

// Upgrade hands the upgrade to `nexul upgrade --detach`, which outlives this runner's connection while the
// server restarts, and reports started (ADR 0069). It then waits on the upgrade's report file, so an upgrade that
// dies before the restart reports failed at once instead of when the server's resolve window runs out.
func (e *ShellExecutor) Upgrade(ctx context.Context, req Frame, send func(Frame) error) error {
	report := filepath.Join(e.tempDir, "nexul-upgrade-"+req.ID+".report")
	if _, err := e.output(ctx, e.ctl, "upgrade", "--detach", "--version", req.Version, "--report", report); err != nil {
		return send(upgradeFailed(req, err.Error()))
	}
	if err := send(Frame{Type: FrameUpgradeProgress, ID: req.ID, Log: "started nexul upgrade --version " + req.Version}); err != nil {
		return err
	}
	if err := send(Frame{Type: FrameUpgradeResult, ID: req.ID, Status: UpgradeStatusStarted, Log: "nexul upgrade"}); err != nil {
		return err
	}
	msg := e.awaitUpgradeReport(ctx, report)
	if msg == "" {
		return nil
	}
	return send(upgradeFailed(req, msg))
}

// awaitUpgradeReport returns the error a detached upgrade wrote to its report, or "" once it succeeded, the
// connection dropped for the restart, or upgradeResolveWindow passed.
func (e *ShellExecutor) awaitUpgradeReport(ctx context.Context, path string) string {
	ticker := time.NewTicker(e.reportPoll)
	defer ticker.Stop()
	deadline := time.After(upgradeResolveWindow)
	for {
		if data, err := os.ReadFile(path); err == nil {
			if err := os.Remove(path); err != nil {
				e.log.Warn("upgrade report cleanup failed", "path", path, "error", err)
			}
			return strings.TrimSpace(string(data))
		}
		select {
		case <-ctx.Done():
			return ""
		case <-deadline:
			return ""
		case <-ticker.C:
		}
	}
}

// Uninstall hands removal to `nexul uninstall <kind> [name] --detach`, which stops this runner's service from outside
// it; a computer's runner is the one unit of its kind for its user, so it has no name to give.
func (e *ShellExecutor) Uninstall(ctx context.Context, kind, name string) error {
	args := []string{"uninstall", kind}
	if name != "" {
		args = append(args, name)
	}
	_, err := e.output(ctx, e.ctl, append(args, "--detach")...)
	return err
}

// upgradeFailed builds the terminal frame for an update that could not be started.
func upgradeFailed(req Frame, msg string) Frame {
	return Frame{Type: FrameUpgradeResult, ID: req.ID, Status: UpgradeStatusFailed, Error: msg}
}

// recoverAndReport converts an executor panic into a failed result frame so a buggy step cannot hang the job silently.
func (e *ShellExecutor) recoverAndReport(send func(Frame), result Frame) {
	if r := recover(); r != nil {
		e.log.Error("executor panic", "id", result.ID, "panic", r)
		result.Status = BuildStatusFailed
		send(result)
	}
}

// lineWriter passes on whole lines: a read of a command's output can end anywhere, and half a secret is not masked. A line over
// maxHeldLine goes on in pieces, cut at a space where it has one.
type lineWriter struct {
	linef func(string)
	buf   *bytes.Buffer
	held  []byte
}

const maxHeldLine = 64 << 10

func (w *lineWriter) Write(p []byte) (int, error) {
	n, err := w.buf.Write(p)
	if err != nil {
		return n, err
	}
	w.held = append(w.held, p...)
	for {
		end := bytes.IndexByte(w.held, '\n') + 1
		if end == 0 && len(w.held) > maxHeldLine {
			end = cmp.Or(bytes.LastIndexByte(w.held, ' ')+1, len(w.held))
		}
		if end == 0 {
			return n, nil
		}
		w.linef(string(w.held[:end]))
		w.held = w.held[end:]
	}
}

// flush passes on a last line that no newline ends.
func (w *lineWriter) flush() {
	if len(w.held) > 0 {
		w.linef(string(w.held))
		w.held = nil
	}
}

func discardLog(string) {}

func tailString(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) <= max {
		return s
	}
	return "…" + strings.ToValidUTF8(s[len(s)-max:], "")
}

// headString is tailString for a text whose start says what it is about.
func headString(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return strings.ToValidUTF8(s[:max], "") + "…"
}

// cmdString renders a command for errors and logs; any argument carrying credentials is masked so a failed clone never echoes its token.
func cmdString(name string, args []string) string {
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, name)
	for _, a := range args {
		if strings.Contains(a, "Authorization:") || strings.Contains(a, "x-access-token") {
			a = "http.extraheader=Authorization: <redacted>"
		}
		parts = append(parts, a)
	}
	return strings.Join(parts, " ")
}
