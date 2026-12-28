package runner

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/otal-labs/nexul/internal/platform/backoff"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/secretref"
)

// ClientConfig wires the runner host binary's connection to the server.
type ClientConfig struct {
	// URL is the runner WebSocket endpoint.
	URL string
	// Credential is the runner's own credential; the server knows its id, name and machine from it.
	Credential string
	// Name is the runner's unit name, passed to `nexul uninstall runner` once the runner is removed.
	Name string
	// Version is the runner binary's stamped build version ("dev" for local
	// builds); the server persists it so the UI can flag stale runners.
	Version string
	// ReleaseKeys are the public keys an update's signature is checked with; without one every update is refused.
	ReleaseKeys       []ed25519.PublicKey
	Logger            *slog.Logger
	Executor          Executor
	HeartbeatInterval time.Duration
	ConnectTimeout    time.Duration
	WriteTimeout      time.Duration
	BackoffBase       time.Duration
	BackoffMax        time.Duration
	// Personal runs this runner for one person's computer (ADR 0146): it opens streams to T3 Code and refuses deploy work.
	Personal bool
	// StreamURL is the ws(s) base a stream opens under, as <StreamURL>/<id>.
	StreamURL string
	// T3Home is T3 Code's base directory, whose runtime file names the port it listens on.
	T3Home string
	// T3InstallingFile is the marker `nexul install computer` keeps while it installs T3 Code; empty for none.
	T3InstallingFile string
	// T3Supervised means a supervisor on the computer restarts T3 Code, so the runner never does.
	T3Supervised bool
	// ShellEnabled lets the runner run shell jobs: its computer's or machine's own opt-in (RunnerConfig.ShellAllowed).
	ShellEnabled bool
	// RunnerLog is a personal runner's own log file, which a logs_request for the runner reads; nil serves none.
	RunnerLog *RunnerLog
	// Containers is how a machine runner reads its host's containers; nil, and any personal runner, watches none.
	Containers *ContainerWatch
	// Host reads a machine runner's disk and memory once a minute; nil, and any personal runner, samples nothing.
	Host func() (HostSample, error)
	// Logs queues this runner's own log records for the server to relay to the log store; only a machine's runner
	// sets it, and a personal runner never ships even when it is set.
	Logs *logging.Queue
	// Managers is the secrets managers this runner holds a token for, opened at start and reported on every connect; nil
	// for none, and a personal runner never reports any.
	Managers *secretref.Managers
	// SecretCheck re-reads the secrets of the stacks this runner deployed and reports the ones that changed; nil for none.
	SecretCheck *SecretCheck
}

// Client connects a runner over WS, executes assigned jobs, and reconnects with exponential backoff.
type Client struct {
	cfg ClientConfig
	log *slog.Logger
	hb  time.Duration

	mu sync.Mutex
	// job is the newest job, of the stack jobSlug, until it has answered or returned.
	job                         *jobStop
	jobID, jobSlug, jobStrategy string
	// jobDone closes once the newest job has returned, which a cancelled one does some time after its cancel.
	jobDone chan struct{}
	// stackDone is jobDone of the newest job of each stack, by slug.
	stackDone map[string]chan struct{}
	// pendingUpdate holds an update frame until it has replaced the binary. updateMu is held while one is downloaded and
	// applied, under life, which is Run's: an update must not end with the connection whose job it waited for.
	pendingUpdate *Frame
	updateMu      sync.Mutex
	life          context.Context
	// writeMu serializes writes: a websocket.Conn allows only one writer at a time.
	writeMu sync.Mutex
	// statesMu keeps a report of containers whole from its read to its write, so one read earlier is never sent after a later one.
	statesMu sync.Mutex
	// logsMu/logs hold the cancel of every open container log stream, keyed by stream id.
	logsMu sync.Mutex
	logs   map[string]context.CancelFunc
	// shellMu/shells hold the cancel of every running shell job, keyed by job id.
	shellMu sync.Mutex
	shells  map[string]context.CancelFunc
	// containerRuns is shells for the commands running inside containers, which have a limit of their own.
	containerRuns map[string]context.CancelFunc
	// containerShells is the open terminals inside containers, by id, which an update waits for as it does for a command.
	containerShells map[string]struct{}
	// dumps is the work on a stack's database going on, by the stack's slug, closed once it is over: one at a time, and an update
	// waits for it.
	dumps map[string]chan struct{}
	// imageBuilds holds the cancel of each build for another machine and imageSends where it hears that its images are wanted,
	// both by deploy; imageWaits the deploys here that wait for images; imageTurn is held by the one build that runs. mu guards the maps.
	imageBuilds map[string]context.CancelFunc
	imageSends  map[string]chan Frame
	imageWaits  map[string]chan Frame
	imageTurn   chan struct{}
	// planTurn is held by the one build plan that runs.
	planTurn chan struct{}
	// scan is the scan of images that runs, nil for none; mu guards it.
	scan *runningScan
	// streams joins every stream, openStreams counts them against maxStreams, and dial reaches T3 Code.
	streams     sync.WaitGroup
	openStreams atomic.Int32
	// terminals counts the open terminals against shelljob.TerminalsAtOnce.
	terminals atomic.Int32
	dial      func(ctx context.Context, network, address string) (net.Conn, error)
	// findT3 locates T3 Code's command for a home, "" when it is not installed.
	findT3 func(home string) string
	// findT3Desktop finds a Windows desktop app that has not been opened yet, so it has no launcher.
	findT3Desktop func() bool
	// t3 keeps a personal runner's T3 Code background service running.
	t3 *t3Keeper
	// dockerFacts reads Docker on the computer; dockerAvailable is what the last facts report said.
	dockerFacts     func(ctx context.Context) *DockerFacts
	dockerAvailable atomic.Bool
	// logEvery is how often queued log records go to the server.
	logEvery time.Duration
	// requestEvery is how often a proxy gateway's request counters are read.
	requestEvery time.Duration
	// routesSettle is how long a stop waits for the gateway to act on the routes sent before it.
	routesSettle time.Duration
}

// NewClient wires the runner client with sane defaults for unset durations.
func NewClient(cfg ClientConfig) *Client {
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.HeartbeatInterval <= 0 {
		cfg.HeartbeatInterval = 10 * time.Second
	}
	if cfg.ConnectTimeout <= 0 {
		cfg.ConnectTimeout = 10 * time.Second
	}
	if cfg.WriteTimeout <= 0 {
		cfg.WriteTimeout = 10 * time.Second
	}
	if cfg.BackoffBase <= 0 {
		cfg.BackoffBase = time.Second
	}
	if cfg.BackoffMax <= 0 {
		cfg.BackoffMax = 30 * time.Second
	}
	c := &Client{cfg: cfg, log: cfg.Logger, hb: cfg.HeartbeatInterval, life: context.Background(), logs: map[string]context.CancelFunc{}, shells: map[string]context.CancelFunc{}, containerRuns: map[string]context.CancelFunc{}, containerShells: map[string]struct{}{}, dumps: map[string]chan struct{}{}, stackDone: map[string]chan struct{}{}, imageBuilds: map[string]context.CancelFunc{}, imageSends: map[string]chan Frame{}, imageWaits: map[string]chan Frame{}, imageTurn: make(chan struct{}, 1), planTurn: make(chan struct{}, 1), dial: (&net.Dialer{}).DialContext, findT3: findT3, findT3Desktop: findT3Desktop, dockerFacts: dockerFacts, logEvery: logFlushEvery, requestEvery: requestCountsEvery, routesSettle: routesSettle}
	c.t3 = newT3Keeper(c.t3Probe, c.restartT3, cfg.Logger)
	c.t3.supervised = cfg.T3Supervised
	return c
}

// logFlushEvery is how often queued log records go to the server.
const logFlushEvery = 2 * time.Second

// errRemoved ends the connection loop: the server removed this runner, so reconnecting can never succeed.
var errRemoved = errors.New("runner removed")

// Run dials the server and keeps the runner connected; a dropped connection retries with exponential backoff.
// A removed runner uninstalls its own service and returns instead.
func (c *Client) Run(ctx context.Context) error {
	ctx, stopStreams := context.WithCancel(ctx)
	defer c.streams.Wait()
	defer stopStreams()
	c.life = ctx
	c.cleanupOldBinary()
	c.log.Info("runner starting", "runner", c.cfg.Name, "server", c.cfg.URL)
	if c.cfg.Personal {
		c.streams.Go(func() {
			defer logging.Recover(c.log, "runner loop")
			c.t3.run(ctx)
		})
	}
	if c.managers() != nil {
		c.cfg.Managers.Start(ctx, &c.streams)
	}
	if c.cfg.SecretCheck != nil && !c.cfg.Personal {
		c.streams.Go(func() {
			defer logging.Recover(c.log, "runner loop")
			c.cfg.SecretCheck.run(ctx)
		})
	}
	wait := backoff.Backoff{Base: c.cfg.BackoffBase, Max: c.cfg.BackoffMax}
	attempt := 0
	for {
		connected, err := c.runOnce(ctx)
		if errors.Is(err, errRemoved) {
			c.uninstall(ctx)
			return nil
		}
		if ctx.Err() != nil {
			return nil
		}
		// A drop after a connection that came up starts the backoff over; only failed dials in a row grow it.
		if connected {
			attempt = 0
		}
		attempt++
		c.log.Warn("runner connection lost; reconnecting", "error", err, "attempt", attempt)
		if !wait.Wait(ctx, attempt) {
			return nil
		}
	}
}

// runOnce maintains one connection: heartbeats on a ticker, assigns run in goroutines, cancels abort the job.
// connected reports whether the dial succeeded, whatever ended the connection afterwards.
func (c *Client) runOnce(ctx context.Context) (connected bool, err error) {
	// Taken before the report is read, so a state that changes in between still ends this connection.
	managersChanged := c.managersChanged()
	dialCtx, cancel := context.WithTimeout(ctx, c.cfg.ConnectTimeout)
	conn, resp, dialErr := websocket.Dial(dialCtx, c.wsURL(), &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": {"Bearer " + c.cfg.Credential}},
	})
	cancel()
	if dialErr != nil {
		if refusedAsRemoved(resp) {
			return false, errRemoved
		}
		return false, fmt.Errorf("dial %s: %w", c.cfg.URL, dialErr)
	}
	connected = true
	defer func() {
		err = errors.Join(err, conn.CloseNow())
	}()
	// A gateway_routes frame grows with the exposures; the library's 32KiB default would drop it.
	conn.SetReadLimit(1 << 20)
	c.log.Info("runner connected", "runner", c.cfg.Name)

	streamCtx := ctx
	var loops sync.WaitGroup
	defer loops.Wait() // after cancel: a facts report still reading the computer must not outlive its connection
	ctx, cancel = context.WithCancel(ctx)
	defer cancel()

	loops.Go(func() {
		defer logging.Recover(c.log, "runner loop")
		select {
		case <-managersChanged:
			c.log.Info("secrets manager state changed; reconnecting to report it", "runner", c.cfg.Name)
			cancel()
		case <-ctx.Done():
		}
	})
	loops.Go(func() {
		defer logging.Recover(c.log, "runner loop")
		c.heartbeatLoop(ctx, conn)
	})
	loops.Go(func() {
		defer logging.Recover(c.log, "runner loop")
		c.pingLoop(ctx, conn)
	})
	if c.cfg.Personal {
		loops.Go(func() {
			defer logging.Recover(c.log, "runner loop")
			c.factsLoop(ctx, conn)
		})
	}
	c.startMachineLoops(ctx, conn, &loops)
	sampling := false

	for {
		var raw json.RawMessage
		if err := wsjson.Read(ctx, conn, &raw); err != nil {
			return true, err
		}
		frame, err := ParseFrame(raw)
		if err != nil {
			c.log.Warn("invalid frame from server", "runner", c.cfg.Name, "error", err)
			continue
		}
		if frame.Type == FrameUninstall {
			return true, errRemoved
		}
		if frame.Type == FrameMetricsWanted {
			sampling = c.startMetrics(ctx, conn, &loops, sampling, *frame)
			continue
		}
		c.handleFrame(streamCtx, ctx, conn, *frame)
	}
}

// startMachineLoops starts what only a machine's runner reports on a connection: its host's containers and proxy
// counters, its own log records and what its secret check found. Disk and memory wait for the server's metrics_wanted.
func (c *Client) startMachineLoops(ctx context.Context, conn *websocket.Conn, loops *sync.WaitGroup) {
	if c.cfg.Personal {
		return
	}
	if c.cfg.Containers != nil {
		loops.Go(func() {
			defer logging.Recover(c.log, "runner loop")
			c.watchContainers(ctx, conn)
		})
		if c.cfg.Containers.Fetch != nil {
			loops.Go(func() {
				defer logging.Recover(c.log, "runner loop")
				c.watchRequests(ctx, conn)
			})
		}
	}
	if c.cfg.Logs != nil {
		loops.Go(func() {
			defer logging.Recover(c.log, "runner loop")
			c.logLoop(ctx, conn)
		})
	}
	if c.cfg.SecretCheck != nil {
		loops.Go(func() {
			defer logging.Recover(c.log, "runner loop")
			c.reportSecrets(ctx, conn)
		})
	}
}

// handleFrame acts on one server frame; streamCtx outlives this connection, ctx does not.
func (c *Client) handleFrame(streamCtx, ctx context.Context, conn *websocket.Conn, frame Frame) {
	if reply, refused := refusal(frame); refused && c.cfg.Personal && !c.servesDocker(frame) {
		c.log.Warn("personal runner refused a frame", "runner", c.cfg.Name, "type", frame.Type)
		c.sendFrame(ctx, conn, reply)
		return
	}
	switch frame.Type {
	case FrameAssignBuild, FrameAssignDeploy, FrameAssignUpgrade:
		c.startJob(ctx, conn, frame)
	case FrameCancel:
		c.cancelJob(frame.ID)
	case FrameDiscover:
		go c.handleDiscover(ctx, conn, frame)
	case FrameJoinNetworks:
		go c.joinNetworks(ctx, conn, frame)
	case FrameGatewayRoutes:
		// Inline, not a goroutine: two changes in a row must land in the order they were sent.
		c.setRoutes(ctx, conn, frame)
	case FrameStackTeardown, FrameStackSleep, FrameStackWake, FrameStackStop, FrameDatabaseDump:
		c.changeStack(ctx, conn, frame)
	case FrameUpdate:
		go c.handleUpdate(frame)
	case FrameLogsRequest:
		c.startLogs(ctx, conn, frame)
	case FrameLogsCancel:
		c.stopLogs(frame.ID)
	case FrameHarnessDial, FrameTerminalOpen, FrameContainerTerminal:
		c.openStream(streamCtx, ctx, conn, frame)
	case FrameT3PairTokenRequest, FrameGitClone, FrameRestart, FrameInstallTool, FrameGitIdentity, FrameShellRun, FrameShellCancel, FrameContainerRun, FrameRunRules:
		c.answerForComputer(ctx, conn, frame)
	default:
		c.handleImage(ctx, conn, frame)
	}
}

// changeStack starts what the server asks of a stack's containers, or of the database in one, outside a deploy.
func (c *Client) changeStack(ctx context.Context, conn *websocket.Conn, f Frame) {
	if f.Type == FrameDatabaseDump {
		c.startDump(ctx, f, c.answerDump(ctx, conn, f.ID))
		return
	}
	if f.Type == FrameStackTeardown {
		c.startTeardown(ctx, conn, f)
		return
	}
	if f.Type == FrameStackStop {
		c.startStackStop(ctx, conn, f)
		return
	}
	c.startSleepOrWake(ctx, f, c.answerSleepOrWake(ctx, conn, f))
}

// startJob cancels any running job and launches the assigned one once that has returned, since both may work in the same
// checkout; a connection drop aborts execution.
func (c *Client) startJob(ctx context.Context, conn *websocket.Conn, f Frame) {
	jobCtx, stop := withJobStop(ctx)
	c.mu.Lock()
	if c.job != nil {
		c.job.supersede()
	}
	stop.say = func(line string) {
		logging.Go(c.log, "deploy log line", func() { c.sendFrame(ctx, conn, deployLine(f.ID, line)) })
	}
	c.job, c.jobID, c.jobSlug, c.jobStrategy = stop, f.ID, f.StackSlug, f.Strategy
	scan := c.yieldScan()
	own, last, done := c.stackDone[f.StackSlug], c.jobDone, make(chan struct{})
	c.jobDone = done
	c.stackDone[f.StackSlug] = done
	c.mu.Unlock()
	run := func(job func()) {
		c.work("runner job", done, func() {
			defer c.jobFinished(f.ID)
			awaitJob(scan)
			awaitJob(last)
			awaitJob(own)
			job()
		})
	}

	if f.Type == FrameAssignUpgrade {
		send := func(fr Frame) error {
			c.sendFrame(ctx, conn, fr)
			if fr.Type == FrameUpgradeResult {
				c.jobFinished(fr.ID)
			}
			return nil
		}
		// sendFrame logs and swallows write failures rather than returning them, so Upgrade always runs to its
		// terminal frame; the error return exists for Upgrade's own early-return control flow, not for this call.
		run(func() {
			defer c.contained(f, func(msg string) { _ = send(upgradeFailed(f, msg)) }) //nolint:errcheck // send logs a write it loses
			_ = c.cfg.Executor.Upgrade(jobCtx, f, send)                                //nolint:errcheck // Upgrade reports its outcome in its own terminal frame
		})
		return
	}

	// Every run-strategy field the executor reads must be copied here; a field left out silently never reaches docker.
	req := DeployRequestedEvent{
		ID:               f.ID,
		Repo:             f.Repo,
		Ref:              f.Ref,
		Steps:            f.Steps,
		Service:          f.Service,
		Image:            f.Image,
		Env:              f.Env,
		Strategy:         f.Strategy,
		Network:          f.Network,
		Ports:            f.Ports,
		Mounts:           f.Mounts,
		Command:          f.Command,
		GitToken:         f.GitToken,
		ContainerEnv:     f.ContainerEnv,
		GitURL:           f.GitURL,
		GitCACert:        f.GitCACert,
		NoClone:          f.NoClone,
		Dockerfile:       f.Dockerfile,
		Railpack:         f.Railpack,
		ComposePath:      f.ComposePath,
		ComposeFile:      f.ComposeFile,
		NewVolumes:       f.NewVolumes,
		StackID:          f.StackID,
		KeepImages:       f.KeepImages,
		ReuseImage:       f.ReuseImage,
		StackSlug:        f.StackSlug,
		StackRoot:        f.StackRoot,
		GatewayContainer: f.GatewayContainer,
		JoinNetworks:     f.JoinNetworks,
		SwapServices:     f.SwapServices,
		OwnContainers:    f.OwnContainers,
	}
	// deploy_result is the job terminal even for a build (build_result is only a phase terminal, per
	// handler.go's dispatchFrame comment): there the client goes idle.
	answered := false
	send := func(fr Frame) {
		if fr.Type != FrameDeployResult {
			c.sendFrame(ctx, conn, fr)
			return
		}
		answered = true
		for _, out := range stop.answer(fr) {
			c.sendFrame(ctx, conn, out)
		}
		c.jobFinished(fr.ID)
	}
	// The server keeps a cancelled deploy on this runner until its result, so every stopped job sends one.
	runDeploy := func(job func()) {
		run(func() {
			defer stop.end()
			job()
			if stop.wasEnded() && !answered {
				send(Frame{Type: FrameDeployResult, ID: f.ID, Status: DeployStatusFailed, Error: DeployErrorCancelled})
			}
			c.reportAfterDeploy(ctx, conn)
		})
	}
	switch f.Type {
	case FrameAssignBuild:
		req.Kind, req.BuildOn = RequestBuild, f.BuildOn
		if f.BuildOn != "" {
			req.remote = c.buildElsewhere(conn, f.ID)
		}
		runDeploy(func() { c.cfg.Executor.Build(jobCtx, req, send) })
	case FrameAssignDeploy:
		req.Kind = RequestDeploy
		runDeploy(func() { c.cfg.Executor.Deploy(jobCtx, req, send) })
	}
}

func (c *Client) joinNetworks(ctx context.Context, conn *websocket.Conn, f Frame) {
	defer c.contained(f, func(msg string) {
		c.sendFrame(ctx, conn, Frame{Type: FrameJoinNetworksResult, GatewayContainer: f.GatewayContainer, Status: BuildStatusFailed, Error: msg})
	})
	c.cfg.Executor.JoinNetworks(ctx, f.GatewayContainer, f.JoinNetworks, func(fr Frame) { c.sendFrame(ctx, conn, fr) })
}

func (c *Client) setRoutes(ctx context.Context, conn *websocket.Conn, f Frame) {
	defer c.contained(f, func(msg string) {
		c.sendFrame(ctx, conn, Frame{Type: FrameGatewayRoutesResult, GatewayContainer: f.GatewayContainer, Status: BuildStatusFailed, Error: msg})
	})
	ctx, cancel := context.WithTimeout(ctx, setRoutesTimeout)
	defer cancel()
	c.cfg.Executor.SetRoutes(ctx, f.GatewayContainer, f.GatewayRoutes, func(fr Frame) { c.sendFrame(ctx, conn, fr) })
}

// startTeardown removes a deleted stack's containers once the stack's own job has returned, or that job could start one
// after them. The next job waits for the teardown, since its stack may reuse the slug. It outlives the connection: the
// server sends a teardown once.
func (c *Client) startTeardown(ctx context.Context, conn *websocket.Conn, f Frame) {
	c.mu.Lock()
	// A deploy of the other kind is a new stack's that has the name now: it goes on, and the teardown leaves its containers.
	if c.job != nil && c.jobSlug == f.StackSlug && sameKind(c.jobStrategy, f.Strategy) {
		c.job.endAs(DeployErrorCancelled) // its containers go anyway
	}
	own, last, done := c.stackDone[f.StackSlug], c.jobDone, make(chan struct{})
	c.jobDone = done
	c.stackDone[f.StackSlug] = done
	c.mu.Unlock()
	c.work("runner teardown", done, func() {
		awaitJob(own)
		c.teardownStack(ctx, conn, f)
		awaitJob(last)
	})
}

// work runs fn in the background, closes done once it returned, and then applies an update that waited for it.
func (c *Client) work(name string, done chan struct{}, fn func()) {
	logging.Go(c.log, name, func() {
		defer c.applyDeferredUpdate()
		defer close(done)
		fn()
	})
}

func awaitJob(done chan struct{}) {
	if done != nil {
		<-done
	}
}

func (c *Client) teardownStack(ctx context.Context, conn *websocket.Conn, f Frame) {
	defer c.contained(f, func(msg string) {
		c.sendFrame(ctx, conn, Frame{Type: FrameStackTeardownResult, StackSlug: f.StackSlug, Status: BuildStatusFailed, Error: msg})
	})
	work, cancel := context.WithTimeout(context.WithoutCancel(ctx), stackTeardownTimeout)
	defer cancel()
	c.cfg.Executor.Teardown(work, f, func(fr Frame) {
		// A runner that is stopped takes its commands along. Unanswered, the server asks again as it comes back.
		if ctx.Err() != nil && fr.Status == BuildStatusFailed {
			return
		}
		c.sendFrame(ctx, conn, fr)
	})
}

// contained is deferred first in a goroutine the client starts: a panic there is logged and answered with reply
// (nil when no one waits), because it would otherwise end the whole runner and every stream on it.
func (c *Client) contained(f Frame, reply func(msg string)) {
	r := recover()
	if r == nil {
		return
	}
	c.log.Error("runner goroutine panicked", "runner", c.cfg.Name, "id", f.ID, "type", f.Type, "panic", r)
	if reply != nil {
		reply(fmt.Sprint("the runner hit an unexpected error: ", r))
	}
}

// cancelJob passes a cancel to the job with that id; the job stays the runner's until it has answered.
func (c *Client) cancelJob(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.job != nil && c.jobID == id {
		c.job.stop()
	}
}

func (c *Client) heartbeatLoop(ctx context.Context, conn *websocket.Conn) {
	send := func() {
		c.sendFrame(ctx, conn, Frame{Type: FrameHeartbeat, TS: time.Now().Unix()})
	}
	send()
	ticker := time.NewTicker(c.hb)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			send()
		}
	}
}

// pingMisses is how many heartbeat intervals a ping waits for its pong before the connection counts as dead.
const pingMisses = 3

// pingLoop ends a connection whose server stopped answering, such as one a sleeping host left half open: nothing else
// arrives to time the read out, so without it the runner would wait on a dead socket forever.
func (c *Client) pingLoop(ctx context.Context, conn *websocket.Conn) {
	ticker := time.NewTicker(c.hb)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		pingCtx, cancel := context.WithTimeout(ctx, pingMisses*c.hb)
		err := conn.Ping(pingCtx)
		cancel()
		if err == nil || ctx.Err() != nil {
			continue
		}
		c.log.Warn("runner connection dead: the server stopped answering pings; reconnecting", "runner", c.cfg.Name, "waited", (pingMisses * c.hb).String(), "error", err)
		_ = conn.CloseNow() //nolint:errcheck // ends the read in runOnce, whose loop dials again
		return
	}
}

// logLoop sends the queued log records on connect, which is how a reconnect replays what piled up, and every
// logEvery after.
func (c *Client) logLoop(ctx context.Context, conn *websocket.Conn) {
	ticker := time.NewTicker(c.logEvery)
	defer ticker.Stop()
	for {
		c.flushLogs(ctx, conn)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// flushLogs sends batches until the queue is empty or one fails; a failed batch stays queued and is not logged,
// since the lost connection is.
func (c *Client) flushLogs(ctx context.Context, conn *websocket.Conn) {
	for {
		recs, next, dropped := c.cfg.Logs.Peek(logging.MaxBatch, logging.MaxBatchBytes)
		if len(recs) == 0 {
			return
		}
		if err := c.writeFrame(ctx, conn, Frame{Type: FrameLog, Records: recs}); err != nil {
			return
		}
		c.cfg.Logs.Ack(next, dropped)
	}
}

// sendFrame logs write failures instead of failing the caller; the connection drop surfaces on the next read.
func (c *Client) sendFrame(ctx context.Context, conn *websocket.Conn, f Frame) {
	if err := c.writeFrame(ctx, conn, f); err != nil {
		c.log.Warn("frame send failed", "runner", c.cfg.Name, "type", f.Type, "error", err)
	}
}

// writeFrame writes f in its own time, from its turn on: a context that ends during a write closes the whole connection, and
// the caller's may be one piece of work's, such as a teardown that has just run out of time.
func (c *Client) writeFrame(ctx context.Context, conn *websocket.Conn, f Frame) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.cfg.WriteTimeout)
	defer cancel()
	raw, err := json.Marshal(f)
	if err == nil && len(raw) > maxFrameBytes {
		raw, err = json.Marshal(f.shortened())
	}
	if err != nil {
		return err
	}
	return conn.Write(ctx, websocket.MessageText, raw)
}

// wsURL carries what the server needs to offer an update: this build's version and platform.
func (c *Client) wsURL() string {
	q := url.Values{}
	if c.cfg.Version != "" {
		q.Set("version", c.cfg.Version)
	}
	q.Set("os", runtime.GOOS)
	q.Set("arch", runtime.GOARCH)
	q.Set("cancel", cancelAnswered)
	q.Set("shell", ShellOff)
	if c.cfg.ShellEnabled {
		q.Set("shell", ShellOn)
	}
	if m := c.managers(); m != nil {
		if raw := encodeManagers(m.States()); raw != "" {
			q.Set("managers", raw)
		}
	}
	return c.cfg.URL + "?" + q.Encode()
}

// managers is the secrets managers this runner reports; none from a personal runner.
func (c *Client) managers() *secretref.Managers {
	if c.cfg.Personal {
		return nil
	}
	return c.cfg.Managers
}

// managersChanged is closed when a reported state next changes; never for a runner with no managers.
func (c *Client) managersChanged() <-chan struct{} {
	if m := c.managers(); m != nil {
		return m.Changed()
	}
	return nil
}

// refusedAsRemoved reports whether a failed handshake was the server saying this runner was removed.
func refusedAsRemoved(resp *http.Response) bool {
	if resp == nil || resp.StatusCode != http.StatusUnauthorized || resp.Body == nil {
		return false
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1024))
	return err == nil && strings.Contains(string(body), `"runner_removed"`)
}

// uninstall asks `nexul` to remove this runner's service from outside it; the service stopping ends this process.
func (c *Client) uninstall(ctx context.Context) {
	c.log.Warn("runner was removed from the instance; uninstalling", "runner", c.cfg.Name)
	kind, name := "runner", c.cfg.Name
	if c.cfg.Personal {
		kind, name = "computer", ""
		c.revokeNexulSessions(ctx)
	}
	if err := c.cfg.Executor.Uninstall(ctx, kind, name); err != nil {
		c.log.Error("uninstall failed; remove the service by hand", "runner", c.cfg.Name, "error", err)
	}
}

// cleanupOldBinary best-effort removes the previous binary a completed update left behind.
func (c *Client) cleanupOldBinary() {
	exe, err := runnerExecutable()
	if err != nil {
		return
	}
	if err := os.Remove(exe + ".old"); err != nil && !os.IsNotExist(err) {
		c.log.Warn("remove old runner binary failed", "path", exe+".old", "error", err)
	}
}
