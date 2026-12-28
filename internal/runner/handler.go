package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/netguard"
	"github.com/otal-labs/nexul/internal/platform/release"
	"github.com/otal-labs/nexul/internal/platform/repohost"
	"github.com/otal-labs/nexul/internal/platform/secretref"
	"github.com/otal-labs/nexul/internal/platform/version"
	"github.com/otal-labs/nexul/internal/platform/wake"
)

// Bus is the slice of the event bus the handler needs (ADR 0019).
type Bus interface {
	Publish(ctx context.Context, topic string, payload any) error
	Subscribe(ctx context.Context, topic string, h eventbus.Handler) error
}

// GitTokenLookup resolves clone credentials and whether a missing token permits the pre-key runner fallback.
type GitTokenLookup interface {
	RepoToken(ctx context.Context, repo string) (CloneCredentials, error)
}

// CloneCredentials explicitly permits the pre-key runner credential fallback; App authorization never does.
type CloneCredentials struct {
	Token         string `json:"-"`
	AllowFallback bool
	// URL and CACert are set for a repository on a connected host: what to clone, and the authority its server is checked against.
	URL    string
	CACert string `json:"-"`
}

// EnvLookup resolves a deploy's real env values at dispatch time; deploy.requested only carries redacted keys.
type EnvLookup interface {
	ResolveEnv(ctx context.Context, deployID string) (map[string]string, error)
}

// ContainerEnvLookup makes what a deploy's containers get beside the stack's env, new for each job sent.
type ContainerEnvLookup interface {
	ContainerEnv(ctx context.Context, deployID string) (map[string]string, error)
}

// HandlerConfig wires the server-side runner WS handler.
type HandlerConfig struct {
	Bus Bus
	// Repo tracks runner presence (heartbeat, connected state).
	Repo Repo
	// Envs is optional; nil means every assign frame carries an empty env.
	Envs EnvLookup
	// ContainerEnvs is optional; nil means no deploy's containers get anything beside the stack's env.
	ContainerEnvs ContainerEnvLookup
	// MaskHealth hides a stack's values in what a healthcheck of its container printed, so none is in an event the server may
	// store; nil, or an answer of "", drops the output.
	MaskHealth func(ctx context.Context, machine, project, container, output string) string
	// GitTokens is optional; nil means a build clones with whatever token the runner's own env provides.
	GitTokens GitTokenLookup
	// Machines is optional; nil means the handshake skips machine resolution and an assign frame's stack_root
	// stays empty (issue 05).
	Machines MachineRepo
	// Upgrades is optional; nil means an upgrade_progress/upgrade_result frame and a disconnect while pending
	// are logged but never persisted.
	Upgrades UpgradeRepo
	// Teardowns keeps the stack teardowns waiting for a machine's runner; nil means a teardown with no runner to take it is dropped.
	Teardowns TeardownRepo
	// Logger for lifecycle and failure logs. Defaults to slog.Default().
	Logger *slog.Logger
	// Metrics asks each machine runner for its once-a-minute disk and memory sample; set where the samples are stored.
	Metrics bool
	// Logs relays the log frames a machine's runner sends to the log store; nil drops them.
	Logs *logging.Relay
	// HeartbeatInterval is the expected beat cadence. Defaults to 10s.
	HeartbeatInterval time.Duration
	// MissedHeartbeats disconnects a runner after this many missed beats. Defaults to 3.
	MissedHeartbeats int
	// ReconnectGrace is how long a dropped personal runner shows as reconnecting before it is offline. Defaults to 60s.
	ReconnectGrace time.Duration
	// UpdateRetry is how long after a release could not be looked up a runner that is behind is told of it again, doubling up
	// to an hour. Defaults to 1m.
	UpdateRetry time.Duration
	// WriteTimeout bounds each frame write to a runner. Defaults to 10s.
	WriteTimeout time.Duration
	// ReadLimit caps a single inbound frame. Defaults to maxListFrameBytes.
	ReadLimit int64
	// Now stamps the moment a job is assigned to a runner. Defaults to time.Now.
	Now func() time.Time
}

// Handler is the server-side WebSocket endpoint for runners.
type Handler struct {
	log  *slog.Logger
	bus  Bus
	repo Repo
	cfg  HandlerConfig

	mu    sync.Mutex
	conns map[string]*runnerConn
	// joining are the connections whose runner record is still being checked: a removal finds them, nothing else does.
	joining map[*runnerConn]bool
	// joined counts connections, so an older one that took longer to check never replaces a newer one.
	joined uint64
	// pending are the deploys no runner has. A deploy stays here while a runner's frame for it is built, until claim.
	pending []DeployRequestedEvent
	// preparing are the pending deploys some connection is building the frame for, so another takes the next one.
	preparing map[string]bool
	// teardowns are the stack teardowns no runner has answered (teardown.go).
	teardowns map[teardownKey]*heldTeardown
	// deleting are the slugs whose stack's end is being handled.
	deleting map[teardownKey]bool
	// renames are the names machines had until a moment ago: an event written just before a rename is handled just after it.
	renames map[string]rename
	// ended holds when each deploy that ended in the last endKept was reported: none is reported twice within endedFor, and a
	// late teardown spares the containers of one whose end is not recorded yet.
	ended map[string]time.Time
	// cancelled holds the deploys a cancel reached before the handler had them, so their request never runs.
	// shortcut: an entry stays until its request arrives or the server restarts; a cancel for a deploy that already
	// ended leaves one behind, which is fine while cancels are rare.
	cancelled map[string]bool

	// logsMu/logSubs route logs_chunk and logs_end frames to the viewer's feed, keyed by stream id.
	logsMu  sync.Mutex
	logSubs map[string]logSub

	// shellMu/shellSubs route shell_output and shell_result frames to the job waiting on them, keyed by job id.
	shellMu   sync.Mutex
	shellSubs map[string]shellSub

	// streamsMu guards the stream ids waiting for their runner and each runner's open streams (streams.go).
	streamsMu     sync.Mutex
	streamWaiters map[string]*streamWaiter
	openStreams   map[string]map[string]context.CancelFunc

	// replyMu/replyWaiters correlate a request with the runner asked for it, such as a pairing token (t3code.go).
	replyMu      sync.Mutex
	replyWaiters map[string]replyWaiter

	// graceMu guards the personal runners waiting out their reconnect grace (reconnect.go).
	graceMu     sync.Mutex
	grace       map[string]*graceHold
	graceClosed bool

	// updateMu guards updateSettings/updateRelease: set once by SetUpdateSource after runnerSvc (and its release
	// client) exist, since that happens after the handler is constructed in server/cmd/workers.go.
	updateMu       sync.Mutex
	updateSettings SettingsReader
	updateRelease  *release.Client
}

type runnerConn struct {
	id   string
	name string
	// machine is its machine's name as the connection opened; on() is what the machine is called now, which dispatch pools on.
	machine   string
	renamed   atomic.Pointer[string]
	machineID string
	// personal marks a person's computer runner (ADR 0146): dispatch and machine lookups never pick it, and its
	// changes reach only its owner.
	personal bool
	// version is the build the runner reported when it connected.
	version string
	// managers is the secrets managers' states it reported on connect; none for a personal runner.
	managers []ManagerState
	// shell is ShellOn or ShellOff as the runner's own switch reported it on connect; empty from a runner older than it.
	shell string
	// answersCancel is a runner that reports how a cancelled deploy ended, so the deploy stays its job until it does.
	answersCancel bool
	record        *Runner
	ws            *websocket.Conn
	ctx           context.Context
	cancel        context.CancelFunc
	writeMu       sync.Mutex
	hbMu          sync.Mutex
	lastHeartbeat time.Time
	// beatStored is when a beat was last written to the database; zero has the next one written.
	beatStored time.Time
	// sampledMinute is the minute of the last machine_metrics frame taken; only the read loop touches it.
	sampledMinute time.Time
	jobMu         sync.Mutex
	job           *DeployRequestedEvent
	jobStartedAt  time.Time
	// relay ends the build on another machine that job waits for.
	relay context.CancelFunc
	// cancelAsked is a cancel sent for job and not answered yet.
	cancelAsked bool
	// wake holds one waiting call to look for a deploy, answered by the connection's own dispatch goroutine.
	wake chan struct{}
	// order is where this connection stands among all of them.
	order     uint64
	upgradeMu sync.Mutex
	// upgradeID is the instance_upgrades record this connection is running, mirroring job for the busy check; empty when idle.
	upgradeID string
}

// NewHandler wires the server-side runner WS handler.
func NewHandler(cfg HandlerConfig) *Handler {
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.HeartbeatInterval <= 0 {
		cfg.HeartbeatInterval = 10 * time.Second
	}
	if cfg.MissedHeartbeats <= 0 {
		cfg.MissedHeartbeats = 3
	}
	if cfg.ReconnectGrace <= 0 {
		cfg.ReconnectGrace = 60 * time.Second
	}
	if cfg.UpdateRetry <= 0 {
		cfg.UpdateRetry = time.Minute
	}
	if cfg.WriteTimeout <= 0 {
		cfg.WriteTimeout = 10 * time.Second
	}
	if cfg.ReadLimit <= 0 {
		cfg.ReadLimit = maxListFrameBytes
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Handler{
		log:           cfg.Logger,
		bus:           cfg.Bus,
		repo:          cfg.Repo,
		cfg:           cfg,
		conns:         make(map[string]*runnerConn),
		joining:       map[*runnerConn]bool{},
		cancelled:     map[string]bool{},
		ended:         map[string]time.Time{},
		preparing:     map[string]bool{},
		teardowns:     map[teardownKey]*heldTeardown{},
		deleting:      map[teardownKey]bool{},
		renames:       map[string]rename{},
		logSubs:       make(map[string]logSub),
		shellSubs:     make(map[string]shellSub),
		streamWaiters: make(map[string]*streamWaiter),
		openStreams:   make(map[string]map[string]context.CancelFunc),
		replyWaiters:  make(map[string]replyWaiter),
		grace:         make(map[string]*graceHold),
	}
}

// SetUpdateSource wires the settings reader and release client an "update" frame needs; called once runnerSvc
// (and its release client) exist, since the wiring order in server/cmd/workers.go builds this handler first.
func (h *Handler) SetUpdateSource(settings SettingsReader, rel *release.Client) {
	h.updateMu.Lock()
	h.updateSettings = settings
	h.updateRelease = rel
	h.updateMu.Unlock()
}

// Subscribe listens for deploy.requested, deploy.cancel_requested, stack.deleted and instance upgrades. It runs before
// the outbox relay starts, so a request relayed at boot never reaches an empty topic.
func (h *Handler) Subscribe(ctx context.Context) error {
	if err := h.bus.Subscribe(ctx, TopicDeployRequested, h.handleRequest); err != nil {
		return fmt.Errorf("subscribe %s: %w", TopicDeployRequested, err)
	}
	if err := h.bus.Subscribe(ctx, TopicDeployCancelRequested, h.handleCancelRequest); err != nil {
		return fmt.Errorf("subscribe %s: %w", TopicDeployCancelRequested, err)
	}
	if err := h.bus.Subscribe(ctx, TopicStackDeleted, h.handleStackDeleted); err != nil {
		return fmt.Errorf("subscribe %s: %w", TopicStackDeleted, err)
	}
	if err := h.bus.Subscribe(ctx, TopicInstanceUpgradeRequested, h.handleUpgradeRequest); err != nil {
		return fmt.Errorf("subscribe %s: %w", TopicInstanceUpgradeRequested, err)
	}
	return nil
}

// Run serves until ctx is cancelled, then closes every runner connection.
func (h *Handler) Run(ctx context.Context) error {
	<-ctx.Done()
	h.closeAll("shutdown")
	return nil
}

// ServeHTTP authenticates a runner by its credential and upgrades the connection, then owns it until disconnect.
// Identity, name and machine come from the runner's record; the query only reports version, os and arch.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rn, machine, ok := h.admit(w, r)
	if !ok {
		return
	}
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		h.log.Warn("websocket upgrade failed", "error", err)
		return
	}
	conn.SetReadLimit(h.cfg.ReadLimit)
	q := r.URL.Query()
	c := &runnerConn{id: rn.ID, name: rn.Name, machine: machine, machineID: rn.MachineID, personal: rn.Personal(), version: q.Get("version"), answersCancel: q.Get("cancel") == cancelAnswered, record: rn, ws: conn}
	h.handleConn(r.Context(), c, connectInfo{version: q.Get("version"), os: q.Get("os"), arch: q.Get("arch"), managers: parseManagers(q.Get("managers")), shell: parseShell(q.Get("shell"))})
}

// admit resolves the bearer credential to its runner and machine, writing the refusal itself when it fails: a
// removed runner is told so, so it uninstalls itself rather than retrying forever.
func (h *Handler) admit(w http.ResponseWriter, r *http.Request) (rn *Runner, machine string, ok bool) {
	cred, err := authenticate(r.Context(), h.repo, bearerToken(r))
	if errors.Is(err, apperrs.ErrUnauthorized) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return nil, "", false
	}
	if err != nil {
		h.log.Error("runner credential lookup failed", "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return nil, "", false
	}
	if cred.Revoked {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(RemovedRefusal)) //nolint:errcheck // the status alone already refuses; the body is the reason
		return nil, "", false
	}
	rn, err = h.repo.GetByID(r.Context(), cred.RunnerID)
	if err != nil {
		h.log.Error("runner record lookup failed", "runner_id", cred.RunnerID, "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return nil, "", false
	}
	return rn, h.machineName(r.Context(), rn.MachineID), true
}

// machineName resolves the runner's machine for dispatch pooling; empty when machines aren't wired or unknown.
func (h *Handler) machineName(ctx context.Context, machineID string) string {
	if h.cfg.Machines == nil || machineID == "" {
		return ""
	}
	m, err := h.cfg.Machines.Get(ctx, machineID)
	if err != nil {
		h.log.Warn("runner machine lookup failed", "machine_id", machineID, "error", err)
		return ""
	}
	return m.Name
}

func bearerToken(r *http.Request) string {
	return strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
}

// connectInfo is what a runner reports about its build in its connection URL.
type connectInfo struct {
	version, os, arch, shell string
	managers                 []ManagerState
}

// parseShell keeps a connect query's shell only when it is a state the runner can report.
func parseShell(raw string) string {
	if raw == ShellOn || raw == ShellOff {
		return raw
	}
	return ""
}

func (h *Handler) handleConn(ctx context.Context, c *runnerConn, info connectInfo) {
	ctx, cancel := context.WithCancel(ctx)
	c.ctx, c.cancel = ctx, cancel
	c.touchHeartbeat()
	if c.personal {
		info.managers = nil
	}
	c.managers = info.managers
	c.shell = info.shell
	c.wake = make(chan struct{}, 1)

	if !h.join(ctx, c) {
		cancel()
		return
	}

	h.log.Info("runner connected", "runner_id", c.id, "name", c.name, "version", info.version, "machine", c.on())
	if err := h.registerRunner(ctx, c, info); err != nil {
		h.log.Warn("runner repo register failed", "runner_id", c.id, "error", err)
	}
	if !h.sendUpdateIfNeeded(ctx, c, info) {
		logging.Go(h.log, "runner update again", func() { h.keepSendingUpdate(ctx, c, info) })
	}
	h.askForMetrics(ctx, c)
	h.touchMachine(ctx, c)
	h.publishPresence(ctx, c, true)

	h.flushTeardowns(ctx, c)
	logging.Go(h.log, "runner dispatch", func() { h.dispatchOnWake(ctx, c) })
	h.wake(c)

	logging.Go(h.log, "runner watchdog", func() { h.watchdog(c) })
	h.readLoop(ctx, c)
}

// join puts c in the live set, unless its runner was removed since its credential was checked, which it then hears, or has
// a newer connection already. A removal before the record is read again is seen there; one after it takes c out of joining.
func (h *Handler) join(ctx context.Context, c *runnerConn) bool {
	h.mu.Lock()
	h.joined++
	c.order = h.joined
	h.joining[c] = true
	h.mu.Unlock()
	_, err := h.repo.GetByID(ctx, c.id)
	if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		h.log.Warn("runner record check failed", "runner_id", c.id, "error", err)
	}
	// Renamed since admit read it, before c was in joining; a rename from here on finds c there, and its name wins.
	if name := h.machineName(ctx, c.machineID); name != "" {
		c.renamed.CompareAndSwap(nil, &name)
	}

	h.mu.Lock()
	removed := !h.joining[c] || errors.Is(err, apperrs.ErrNotFound)
	delete(h.joining, c)
	old := h.conns[c.id]
	stale := old != nil && old.order > c.order
	if !removed && !stale {
		h.conns[c.id] = c
		delete(h.renames, c.on()) // a machine has that name again
	}
	h.mu.Unlock()

	if removed {
		h.log.Info("runner removed while it connected", "runner_id", c.id, "name", c.name)
		h.sendOff(ctx, c)
		return false
	}
	if stale {
		old = c
	}
	if old != nil {
		old.cancel()
		_ = old.ws.Close(websocket.StatusGoingAway, "replaced by new connection") //nolint:errcheck // the replaced connection's read loop sees the close and ends it
	}
	return !stale
}

// sendUpdateIfNeeded pushes an "update" frame when this is a release build and the connecting runner reports a
// different, real version; best-effort like resolveMachine — a lookup failure never blocks or fails the
// connection. False is a runner that is behind while this server could not read or trust its own release just now.
func (h *Handler) sendUpdateIfNeeded(ctx context.Context, c *runnerConn, info connectInfo) bool {
	if !version.IsRelease() || info.version == "" || info.version == "dev" || info.version == version.Version {
		return true
	}
	h.updateMu.Lock()
	settings, rel := h.updateSettings, h.updateRelease
	h.updateMu.Unlock()
	if settings == nil || rel == nil {
		return true
	}
	target := info.os + "-" + info.arch
	assetName, ok := AssetName(target)
	if !ok {
		return true
	}
	instanceURL, err := settings.GetInstanceURL(ctx)
	if err != nil || instanceURL == "" {
		h.log.Warn("runner update instance url lookup failed", "runner_id", c.id, "error", err)
		return err == nil
	}
	downloads, ok := installDownloadURL(instanceURL)
	if !ok {
		h.log.Warn("runner update has no address to download from", "runner_id", c.id)
		return true
	}
	downloadURL := fmt.Sprintf("%s/%s?version=%s", downloads, target, url.QueryEscape(version.Version))
	sha := h.updateChecksum(ctx, rel, c.id, assetName)
	if sha == "" && !release.Signed(info.version) {
		return false // a runner from before signing checks nothing but this sum, and would install the download unchecked
	}
	if err := h.sendFrame(ctx, c, Frame{Type: FrameUpdate, Version: version.Version, URL: downloadURL, Sha256: sha}); err != nil {
		h.log.Warn("update frame send failed", "runner_id", c.id, "error", err)
	}
	return sha != "" // a runner that reads the release through this server got no more of it than this
}

// keepSendingUpdate tells a runner of its update again until this server's release checks out. Runners all connect right after
// an upgrade, and one that missed its update then would stay behind until it connects again, which may take months.
func (h *Handler) keepSendingUpdate(ctx context.Context, c *runnerConn, info connectInfo) {
	for wait := h.cfg.UpdateRetry; wake.Sleep(ctx, wait, nil); wait = min(2*wait, time.Hour) {
		if h.sendUpdateIfNeeded(ctx, c, info) {
			return
		}
	}
}

// updateChecksum looks up this server's own release's sha256 for assetName; any lookup failure logs at warn and
// returns "", which a runner that checks the release's signature itself does not need.
func (h *Handler) updateChecksum(ctx context.Context, rel *release.Client, runnerID, assetName string) string {
	rl, err := rel.ByTag(ctx, version.Version)
	if err != nil {
		h.log.Warn("runner update release lookup failed", "runner_id", runnerID, "version", version.Version, "error", err)
		return ""
	}
	sums, err := rel.Checksums(ctx, rl)
	if err != nil {
		h.log.Warn("runner update checksum lookup failed", "runner_id", runnerID, "version", version.Version, "error", err)
		return ""
	}
	return sums[assetName]
}

// registerRunner marks the enrolled runner connected and records the build version and managers it reported on this
// connect; a personal runner's managers are never stored.
func (h *Handler) registerRunner(ctx context.Context, c *runnerConn, info connectInfo) error {
	if err := h.repo.SetVersion(ctx, c.id, info.version); err != nil {
		return err
	}
	if !c.personal {
		if err := h.repo.SetManagers(ctx, c.id, info.managers, rejectedEvents(c, info.managers)); err != nil {
			return err
		}
	}
	return h.repo.SetConnected(ctx, c.id, true)
}

// rejectedEvents is the outbox event for each manager whose token turned rejected against what the runner reported before.
func rejectedEvents(c *runnerConn, managers []ManagerState) func(prev []ManagerState) []eventbus.OutboxEvent {
	return func(prev []ManagerState) []eventbus.OutboxEvent {
		var out []eventbus.OutboxEvent
		for _, m := range secretref.NewlyRejected(prev, managers) {
			out = append(out, eventbus.OutboxEvent{ID: ids.New(), Topic: secretref.TopicTokenRejected, Payload: secretref.TokenRejectedEvent{
				Source: secretref.SourceRunner, Name: c.name, Machine: c.on(), Manager: m.Manager,
			}})
		}
		return out
	}
}

// handleRequest is the deploy.requested consumer; a malformed payload is fatal (dead-lettered).
func (h *Handler) handleRequest(ctx context.Context, ev eventbus.Event) error {
	var req DeployRequestedEvent
	if err := json.Unmarshal(ev.Payload, &req); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse deploy.requested: %w", err))
	}
	if _, err := req.toFrame(nil); err != nil {
		return apperrs.Fatal(fmt.Errorf("deploy.requested %s: %w", req.ID, err))
	}
	h.queue(req)
	// Its stack may have been deleted just before, and with no runner connected nothing else would look at it.
	if _, err := h.resolveEnv(ctx, req); errors.Is(err, apperrs.ErrFatal) {
		h.prepareFailed(ctx, req, err)
	}
	h.wakeIdle(req.Target)
	return nil
}

// handleCancelRequest is the deploy.cancel_requested consumer.
func (h *Handler) handleCancelRequest(ctx context.Context, ev eventbus.Event) error {
	var p DeployCancelRequestedEvent
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse deploy.cancel_requested: %w", err))
	}
	return h.Cancel(ctx, p.ID)
}

// idleConnected returns one connected runner with no running job that req fits, or nil when none is free.
func (h *Handler) idleConnected(req DeployRequestedEvent) *runnerConn {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, c := range h.conns {
		if c.idle() && req.fits(c) {
			return c
		}
	}
	return nil
}

// queue appends a request to the pending list, unless a cancel for it came first, which already reported its end. The bus
// may deliver a request twice, so one that waits, runs or just ended is left alone.
func (h *Handler) queue(req DeployRequestedEvent) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.cancelled[req.ID] {
		delete(h.cancelled, req.ID)
		return
	}
	if h.queuedAt(req.ID) >= 0 || h.runningOn(req.ID) != nil || h.justEnded(req.ID) {
		return
	}
	req.Target, req.BuildOn = h.nameNow(req.Target), h.nameNow(req.BuildOn)
	h.pending = append(h.pending, req)
}

// runningOn returns the connection whose job is the deploy id, or nil. Callers hold h.mu.
func (h *Handler) runningOn(id string) *runnerConn {
	for _, c := range h.conns {
		if job := c.jobSnapshot(); job != nil && job.ID == id {
			return c
		}
	}
	return nil
}

// justEnded reports whether the deploy's end was published within endedFor. Callers hold h.mu.
func (h *Handler) justEnded(id string) bool {
	at, ok := h.ended[id]
	return ok && h.cfg.Now().Sub(at) <= endedFor
}

// unqueue drops the pending deploy id and reports whether it was still there. Callers hold h.mu.
func (h *Handler) unqueue(id string) bool {
	i := h.queuedAt(id)
	if i < 0 {
		return false
	}
	h.pending = slices.Delete(h.pending, i, i+1)
	return true
}

func (h *Handler) queuedAt(id string) int {
	return slices.IndexFunc(h.pending, func(r DeployRequestedEvent) bool { return r.ID == id })
}

// endedFor is how long a deploy that ended is not ended again: longer than the end mostly takes to reach the deploy domain,
// and short enough that a cancel can still end a deploy whose end never got there.
const endedFor = time.Minute

// endKept is how long an end is remembered: far longer than a busy server takes to record it.
const endKept = 24 * time.Hour

// endDeploy publishes a deploy's end, once: a cancel and the runner's own result can come together, and only the first
// counts. It outlives ctx, since a deploy whose end is lost blocks its stack for good, and the connection that brought
// the end may close while it is published.
func (h *Handler) endDeploy(ctx context.Context, ev DeployStatusChangedEvent) error {
	h.mu.Lock()
	if h.justEnded(ev.ID) {
		h.mu.Unlock()
		return nil
	}
	now := h.cfg.Now()
	maps.DeleteFunc(h.ended, func(_ string, at time.Time) bool { return now.Sub(at) > endKept })
	h.ended[ev.ID] = now
	h.mu.Unlock()
	return h.bus.Publish(context.WithoutCancel(ctx), TopicDeployStatusChanged, ev)
}

// failDeploy is endDeploy for an end the handler decides itself.
func (h *Handler) failDeploy(ctx context.Context, id, reason string) {
	if err := h.endDeploy(ctx, DeployStatusChangedEvent{ID: id, Status: DeployStatusFailed, Error: reason}); err != nil {
		h.log.Warn("deploy end not published", "id", id, "error", err)
	}
}

// failUnstarted fails a deploy no runner was given, so the old version runs on.
func (h *Handler) failUnstarted(ctx context.Context, id, reason string) {
	if err := h.endDeploy(ctx, DeployStatusChangedEvent{ID: id, Status: DeployStatusFailed, Error: reason, OldServes: true}); err != nil {
		h.log.Warn("deploy end not published", "id", id, "error", err)
	}
}

// preparePatience is how long a deploy whose environment or clone token cannot be read is tried again. Tries come with
// every heartbeat; a longer gap than prepareGap is time in which nothing was tried, as during another job, and not counted,
// nor is a wait the other end asked for. prepareLimit ends a deploy whose every try fails however far apart they are.
const (
	preparePatience = 15 * time.Minute
	prepareGap      = 2 * time.Minute
	prepareLimit    = 6 * time.Hour
)

// prepareFailed leaves a deploy that could not be prepared in the queue for the next try, or ends it when the error is
// final or has lasted preparePatience: its stack refuses every other deploy meanwhile.
func (h *Handler) prepareFailed(ctx context.Context, req DeployRequestedEvent, err error) {
	if ctx.Err() != nil {
		return
	}
	h.mu.Lock()
	i := h.queuedAt(req.ID)
	if i < 0 {
		h.mu.Unlock()
		return
	}
	waiting, now := &h.pending[i], h.cfg.Now()
	if gap := now.Sub(waiting.failedAt); gap <= prepareGap && waiting.retryAt.IsZero() {
		waiting.failingFor += gap
	}
	waiting.failedAt = now
	if waiting.failingSince.IsZero() {
		waiting.failingSince = now
	}
	waiting.retryAt = time.Time{}
	retry := "Trying again every few seconds."
	var limited *apperrs.RetryAfterError
	if errors.As(err, &limited) && limited.Wait > 0 {
		waiting.retryAt = earlier(now.Add(limited.Wait), waiting.failingSince.Add(prepareLimit))
		retry = "Trying again as soon as it allows."
		// A short wait comes again and again, and naming each time would fill the log.
		if limited.Wait > preparePatience {
			retry = "Trying again at " + waiting.retryAt.UTC().Format("15:04:05 MST") + "."
		}
	}
	final := errors.Is(err, apperrs.ErrFatal) || waiting.failingFor >= preparePatience || now.Sub(waiting.failingSince) >= prepareLimit
	if final {
		h.unqueue(req.ID)
	}
	h.mu.Unlock()
	h.log.Warn("deploy could not be prepared", "id", req.ID, "final", final, "error", err)
	if !final {
		h.sayWaiting(ctx, req, "Not ready to deploy yet: "+whyNotReady(err)+".\n"+retry)
		return
	}
	reason := whyNotReady(err)
	if req.Kind == RequestBuild {
		h.publish(context.WithoutCancel(ctx), TopicDeployBuildCompleted, BuildCompletedEvent{ID: req.ID, Status: BuildStatusFailed, Error: reason})
	}
	h.failUnstarted(ctx, req.ID, reason)
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// notReadyError is a passing failure to prepare a deploy, with what failed in words for the deploy's page.
type notReadyError struct {
	what string
	err  error
}

func (e *notReadyError) Error() string { return e.what + ": " + e.err.Error() }
func (e *notReadyError) Unwrap() error { return e.err }

// whyNotReady is what a deploy's page may say of a failure to prepare it. A final refusal is worded for people; the text of
// a passing one names this server's own addresses and changes with every try, so only its kind is said.
func whyNotReady(err error) string {
	if errors.Is(err, apperrs.ErrFatal) {
		return strings.TrimPrefix(err.Error(), apperrs.ErrFatal.Error()+": ")
	}
	what := "it could not be prepared"
	var failed *notReadyError
	if errors.As(err, &failed) {
		what = failed.what
	}
	var limited *apperrs.RetryAfterError
	if errors.As(err, &limited) {
		return what + ", and asked to wait"
	}
	if errors.Is(err, netguard.ErrRefused) {
		return what + ": this server may not connect to its address"
	}
	var network net.Error
	if !errors.As(err, &network) {
		return what
	}
	if network.Timeout() {
		return what + ": no answer in time"
	}
	return what + ": it could not be reached"
}

// sayWaiting writes what a pending deploy waits for in its log, once until it waits for something else: its page has
// nothing else to show, and would say it waits for a runner.
func (h *Handler) sayWaiting(ctx context.Context, req DeployRequestedEvent, text string) {
	h.mu.Lock()
	i := h.queuedAt(req.ID)
	if i < 0 || h.pending[i].said == text {
		h.mu.Unlock()
		return
	}
	h.pending[i].said = text
	h.mu.Unlock()
	phase := LogPhaseDeploy
	if req.Kind == RequestBuild {
		phase = LogPhaseCheckout
	}
	h.publish(ctx, TopicDeployLog, DeployLogEvent{ID: req.ID, Phase: phase, Log: text + "\n", TS: h.cfg.Now().UnixMilli()})
}

// dispatchOne assigns a pending request to a runner that looked free. The request stays pending when it cannot be
// prepared, when the runner is not free any more, or when the runner cannot be reached.
func (h *Handler) dispatchOne(ctx context.Context, c *runnerConn, req DeployRequestedEvent, env map[string]string) {
	if req.ComposeFile != "" && !takesComposeFile(c.version) {
		h.prepareFailed(ctx, req, apperrs.Fatal(fmt.Errorf("the runner %s is too old to deploy a template; it updates itself, then deploy again", c.name)))
		return
	}
	if req.Railpack != nil && !takesRailpack(c.version) {
		h.prepareFailed(ctx, req, apperrs.Fatal(fmt.Errorf("the runner %s: %w", c.name, errRailpackTooOld)))
		return
	}
	if req.BuildOn != "" && !takesBuildOn(c.version) {
		h.sayWaiting(ctx, req, fmt.Sprintf("The runner on %s is too old to take an image %s built, so this build runs here.", c.on(), req.BuildOn))
	}
	frame, err := h.buildFrame(ctx, req, env, c.version)
	if err != nil {
		h.prepareFailed(ctx, req, err)
		return
	}
	frame.StackRoot = h.stackRootOf(ctx, c)
	if err := h.dropReplaced(ctx, c.on(), req); err != nil {
		h.prepareFailed(ctx, req, err)
		return
	}
	// Last, so that a token made for this job has the shortest life when the job does not go out.
	if frame.ContainerEnv, err = h.containerEnv(ctx, c, req); err != nil {
		h.prepareFailed(ctx, req, err)
		return
	}
	if !h.claim(c, req) {
		return
	}
	// A cancel may take the job before its frame goes out, and the runner may get its next one first: a frame sent after
	// that would replace the wrong job.
	sent, err := h.sendFrameIf(ctx, c, frame, func() bool { return c.wants(req.ID) })
	if err != nil {
		h.log.Warn("assign frame send failed", "runner_id", c.id, "id", req.ID, "error", err)
		sent = h.takeBack(c, req)
	}
	if !sent && c.clearJob(req.ID) {
		h.failUnstarted(ctx, req.ID, DeployErrorCancelled)
	}
}

// lastWithoutContainerEnv is the newest release whose runner ignores container_env, and would start a stack without its token.
const lastWithoutContainerEnv = lastWithout0125

func takesContainerEnv(v string) bool { return v != "" && version.Newer(v, lastWithoutContainerEnv) }

// containerEnv is what req's containers get beside the stack's env, refused for a runner that would not hand it on.
func (h *Handler) containerEnv(ctx context.Context, c *runnerConn, req DeployRequestedEvent) (map[string]string, error) {
	if h.cfg.ContainerEnvs == nil {
		return nil, nil
	}
	env, err := h.cfg.ContainerEnvs.ContainerEnv(ctx, req.ID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, apperrs.Fatal(fmt.Errorf("the stack was deleted: %w", err))
	}
	if err != nil {
		return nil, &notReadyError{"its Nexul token could not be made", err}
	}
	if len(env) > 0 && !takesContainerEnv(c.version) {
		return nil, apperrs.Fatal(fmt.Errorf("the runner %s is too old to hand the stack its Nexul token; it updates itself, then deploy again", c.name))
	}
	return env, nil
}

// lastWithoutComposeFile is the newest release whose runner drops a deploy with a compose file and no image, unanswered.
const lastWithoutComposeFile = lastWithout0124

func takesComposeFile(v string) bool { return v != "" && version.Newer(v, lastWithoutComposeFile) }

// claim moves a pending deploy to c under h.mu, so a cancel sees it in one place or the other. Building the frame can
// take a minute, so both are looked at again here: c may have taken other work or gone away, the deploy been cancelled or
// taken by another runner.
func (h *Handler) claim(c *runnerConn, req DeployRequestedEvent) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if i := h.queuedAt(req.ID); i >= 0 {
		w := &h.pending[i]
		w.failingFor, w.failedAt, w.failingSince, w.retryAt = 0, time.Time{}, time.Time{}, time.Time{}
	}
	// A frame made while its machine was renamed was made without the machine's stack root, so it is made again.
	if i := h.queuedAt(req.ID); i >= 0 && (h.pending[i].Target != req.Target || h.pending[i].BuildOn != req.BuildOn) {
		return false
	}
	if !h.free(c) || h.holds(c, req) || !h.unqueue(req.ID) {
		return false
	}
	c.setJob(&req, h.cfg.Now().UTC())
	return true
}

// takeBack puts a deploy its runner never got at the front of the queue, unless a cancel or the connection's end already
// settled it. It reports false for one whose cancel still waits for an answer the runner will never give.
func (h *Handler) takeBack(c *runnerConn, req DeployRequestedEvent) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !c.wants(req.ID) {
		return false
	}
	job := c.jobSnapshot()
	if c.clearJob(req.ID) {
		h.pending = append([]DeployRequestedEvent{*job}, h.pending...)
	}
	return true
}

// free reports whether c is still its runner's connection and has no work. Callers hold h.mu.
func (h *Handler) free(c *runnerConn) bool {
	return h.conns[c.id] == c && c.idle()
}

// buildFrame adds what a job needs at dispatch time to its resolved env: for builds, a clone token.
func (h *Handler) buildFrame(ctx context.Context, req DeployRequestedEvent, env map[string]string, runnerVersion string) (Frame, error) {
	frame, err := req.toFrame(env)
	if err != nil {
		return Frame{}, err
	}
	if req.Kind == RequestBuild && h.cfg.GitTokens != nil {
		if req.failingSince.IsZero() {
			h.sayWaiting(ctx, req, "Getting a clone token for "+req.Repo+".")
		}
		if err := h.addClone(ctx, &frame, runnerVersion); err != nil {
			// A rollback may need no clone, and is pressed when things are down: the runner looks for its image first.
			if ctx.Err() != nil || req.ReuseImage == "" || !knowsReuseImage(runnerVersion) {
				return Frame{}, err
			}
			frame.NoClone = whyNotReady(err)
		}
		// The token can take a minute, in which the stack may go and another one deploy under its name.
		if _, err := h.resolveEnv(ctx, req); err != nil {
			return Frame{}, err
		}
	}
	return frame, nil
}

// lastWithoutGitHosts is the newest release whose runner clones every repository from github.com, whatever git_url says.
// It names a release of its own: one too old here sends a host's token to github.com.
const lastWithoutGitHosts = "v0.3.124-beta"

// addClone puts what f.Repo is cloned with on f, for a runner of the given version. A runner too old for a connected
// host would hand the host's token to github.com, so it gets neither.
func (h *Handler) addClone(ctx context.Context, f *Frame, runnerVersion string) error {
	if repohost.ConnectorOf(f.Repo) == repohost.Connector && (runnerVersion == "" || !version.Newer(runnerVersion, lastWithoutGitHosts)) {
		return apperrs.Fatal(errors.New("the runner is too old to clone from a git host other than GitHub; it updates itself, then deploy again"))
	}
	credentials, err := h.cloneCredentials(ctx, f.Repo)
	f.GitToken, f.GitURL, f.GitCACert = credentials.Token, credentials.URL, credentials.CACert
	return err
}

func (h *Handler) cloneCredentials(ctx context.Context, repo string) (CloneCredentials, error) {
	credentials, err := h.cfg.GitTokens.RepoToken(ctx, repo)
	if credentials.AllowFallback {
		if err != nil {
			h.log.Warn("legacy clone uses runner credentials", "repo", repo, "error", err)
		}
		return credentials, nil
	}
	if err != nil {
		if errors.Is(err, apperrs.ErrNotFound) || errors.Is(err, apperrs.ErrForbidden) || errors.Is(err, apperrs.ErrUnauthorized) || errors.Is(err, apperrs.ErrInvalid) || errors.Is(err, apperrs.ErrConflict) {
			return CloneCredentials{}, apperrs.Fatal(fmt.Errorf("authorize repository clone: %w", err))
		}
		return CloneCredentials{}, &notReadyError{"GitHub gave no clone token", err}
	}
	if credentials.Token == "" {
		return CloneCredentials{}, apperrs.Fatal(fmt.Errorf("%w: the App returned no clone credential", apperrs.ErrUnauthorized))
	}
	return credentials, nil
}

// stackRootFor looks up the target machine's stack root at dispatch time (spec §2/§4); empty when Machines
// isn't wired, the job has no target machine, or the lookup fails (the runner falls back to its own default).
func (h *Handler) stackRootFor(ctx context.Context, machine string) string {
	if h.cfg.Machines == nil || machine == "" {
		return ""
	}
	m, err := h.cfg.Machines.GetByName(ctx, machine)
	if err != nil {
		h.log.Warn("stack root lookup failed", "machine", machine, "error", err)
		return ""
	}
	return m.StackRoot
}

// stackRootOf is stackRootFor the machine c runs on, by its id: a name may be another machine's by now, or nobody's.
func (h *Handler) stackRootOf(ctx context.Context, c *runnerConn) string {
	if h.cfg.Machines == nil || c.machineID == "" {
		return h.stackRootFor(ctx, c.on())
	}
	m, err := h.cfg.Machines.Get(ctx, c.machineID)
	if err != nil {
		h.log.Warn("stack root lookup failed", "machine_id", c.machineID, "error", err)
		return ""
	}
	return m.StackRoot
}

// resolveEnv fetches real env values for dispatch; never logged, never republished.
func (h *Handler) resolveEnv(ctx context.Context, req DeployRequestedEvent) (map[string]string, error) {
	if h.cfg.Envs == nil {
		return nil, nil
	}
	if req.ID == "" {
		return nil, fmt.Errorf("%w: resolve env for a deploy without an id", apperrs.ErrInvalid)
	}
	env, err := h.cfg.Envs.ResolveEnv(ctx, req.ID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, apperrs.Fatal(fmt.Errorf("the stack was deleted: %w", err))
	}
	if err != nil {
		return nil, &notReadyError{"its environment could not be read", fmt.Errorf("resolve env for deploy %s of %s: %w", req.ID, req.Service, err)}
	}
	return env, nil
}

// wake asks for a look at the queue on c's behalf. It never blocks: a look reads a clone token over the network, which
// must hold up neither the read loop, whose heartbeats keep the connection, nor the one consumer of every cancel.
func (h *Handler) wake(c *runnerConn) {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// wakeIdle wakes every idle connection a deploy to machine could go to; an empty machine is any.
func (h *Handler) wakeIdle(machine string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, c := range h.conns {
		if c.idle() && !c.personal && (machine == "" || c.on() == machine) {
			h.wake(c)
		}
	}
}

// MachineRenamed carries a machine's new name to its connections and to all that waits or runs under the old one, then has
// its runners look at the queue again. Its callers give the renames in the order they were stored.
func (h *Handler) MachineRenamed(id, from, to string) {
	h.mu.Lock()
	delete(h.renames, to)
	h.renames[from] = rename{to: to, at: h.cfg.Now()}
	for key := range h.deleting {
		if key.machine == from {
			delete(h.deleting, key)
			h.deleting[teardownKey{to, key.slug}] = true
		}
	}
	for _, c := range slices.Concat(slices.Collect(maps.Values(h.conns)), slices.Collect(maps.Keys(h.joining))) {
		if c.machineID == id {
			c.renamed.Store(&to)
			c.storedBeat(time.Time{}) // its next beat stores the new name as what the machine reports
		}
		c.renameInJob(from, to)
	}
	for i := range h.pending {
		h.pending[i].renameMachine(from, to)
	}
	for key, held := range h.teardowns {
		if key.machine == from {
			delete(h.teardowns, key)
			h.teardowns[teardownKey{to, key.slug}] = held
		}
	}
	h.mu.Unlock()
	h.wakeIdle(to)
}

// rename is a machine's next name and when it took it.
type rename struct {
	to string
	at time.Time
}

// renameLate is how long after a rename an event may still come with the old name. It is short, since another machine may be
// given that name.
const renameLate = time.Minute

// nameNow is the name of the machine an event calls name. Callers hold h.mu.
func (h *Handler) nameNow(name string) string {
	for range h.renames {
		r, ok := h.renames[name]
		if !ok || h.cfg.Now().Sub(r.at) > renameLate {
			break
		}
		name = r.to
	}
	return name
}

func (r *DeployRequestedEvent) renameMachine(from, to string) {
	if r.Target == from {
		r.Target = to
	}
	if r.BuildOn == from {
		r.BuildOn = to
	}
}

func (h *Handler) dispatchOnWake(ctx context.Context, c *runnerConn) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.wake:
			h.dispatchPending(ctx, c)
		}
	}
}

// dispatchPending gives a free runner the first pending deploy that can be sent, trying each at most once, so one that
// cannot be prepared holds up none behind it.
func (h *Handler) dispatchPending(ctx context.Context, c *runnerConn) {
	tried := map[string]bool{}
	for {
		req, env, ok := h.nextFitting(ctx, c, tried)
		if !ok {
			h.sayHeld(ctx, c)
			return
		}
		h.dispatchOne(ctx, c, req, env)
		h.prepared(c, req)
	}
}

// nextFitting returns the first pending job not yet tried that fits c, with the env it will be sent, and marks it as being
// prepared until prepared. A job fits on the managers of its env as it is now, not as it was when requested.
func (h *Handler) nextFitting(ctx context.Context, c *runnerConn, tried map[string]bool) (DeployRequestedEvent, map[string]string, bool) {
	for {
		req, ok := h.nextFor(c, tried)
		if !ok {
			return DeployRequestedEvent{}, nil, false
		}
		tried[req.ID] = true
		env, err := h.resolveEnv(ctx, req)
		if err != nil {
			h.prepareFailed(ctx, req, err)
			h.prepared(c, req)
			continue
		}
		req.SecretManagers = secretref.Schemes(env)
		if req.fits(c) {
			return req, env, true
		}
		h.prepared(c, req)
	}
}

// nextFor picks the first pending deploy for c's machine that is not tried and that no other connection is preparing;
// none when c is not free.
func (h *Handler) nextFor(c *runnerConn, tried map[string]bool) (DeployRequestedEvent, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.free(c) || c.personal {
		return DeployRequestedEvent{}, false
	}
	i := slices.IndexFunc(h.pending, func(r DeployRequestedEvent) bool {
		return !tried[r.ID] && !h.preparing[r.ID] && !h.cfg.Now().Before(r.retryAt) && (r.Target == "" || r.Target == c.on()) && !h.holds(c, r)
	})
	if i < 0 {
		return DeployRequestedEvent{}, false
	}
	h.preparing[h.pending[i].ID] = true
	return h.pending[i], true
}

// prepared lets other connections at the deploy again, and wakes them when it still waits because c took other work or
// went away meanwhile.
func (h *Handler) prepared(c *runnerConn, req DeployRequestedEvent) {
	h.mu.Lock()
	delete(h.preparing, req.ID)
	lost := h.queuedAt(req.ID) >= 0 && !h.free(c)
	h.mu.Unlock()
	if lost {
		h.wakeIdle(req.Target)
	}
}

// endJobOf fails the deploy a lost connection's runner had. What runs after an unanswered cancel nobody can say.
func (h *Handler) endJobOf(ctx context.Context, c *runnerConn) {
	job := c.jobSnapshot()
	if job == nil {
		return
	}
	reason := "runner disconnected"
	if !c.wants(job.ID) {
		reason = "cancelled, and the runner disconnected before it answered"
	}
	if c.clearJob(job.ID) {
		h.failDeploy(ctx, job.ID, reason)
	}
}

// readLoop drains inbound frames until close; a dropped mid-job runner fails the job, never requeues it.
func (h *Handler) readLoop(ctx context.Context, c *runnerConn) {
	defer func() {
		c.cancel()
		// c.cancel() just ended ctx; SQLite refuses a cancelled ctx, so the teardown writes get one that outlives it.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), h.cfg.WriteTimeout)
		defer cancel()
		// Close last: its handshake waits up to 5s on a peer that stopped reading, and the writes below must not.
		defer func() { _ = c.ws.Close(websocket.StatusNormalClosure, "") }() //nolint:errcheck // the connection is over either way
		current := h.removeConn(c)
		h.endLogSubs(c)
		h.endShellSubs(c)
		h.endJobOf(ctx, c)
		if id := c.upgradeSnapshot(); id != "" {
			h.failPendingUpgrade(ctx, id, "runner disconnected")
		}
		// A connection its runner already replaced must not mark the new one offline.
		if !current {
			return
		}
		// A removed runner's row is already gone, so there is nothing to mark disconnected.
		if err := h.repo.SetConnected(ctx, c.id, false); err != nil && !errors.Is(err, apperrs.ErrNotFound) {
			h.log.Warn("runner disconnect repo update failed", "runner_id", c.id, "error", err)
		}
		if h.backAgain(ctx, c.id) {
			return
		}
		h.leaveMachine(ctx, c)
		h.publishPresence(ctx, c, false)
	}()
	for {
		var raw json.RawMessage
		if err := wsjson.Read(ctx, c.ws, &raw); err != nil {
			return
		}
		frame, err := ParseFrame(raw)
		if errors.Is(err, ErrUnknownFrame) {
			h.log.Warn("unknown frame from runner skipped", "runner_id", c.id, "error", err)
			continue
		}
		if err != nil {
			h.log.Warn("invalid frame from runner", "runner_id", c.id, "error", err)
			_ = c.ws.Close(websocket.StatusPolicyViolation, "invalid frame") //nolint:errcheck // the close frame is a courtesy; the connection ends either way
			return
		}
		if err := h.dispatchFrame(ctx, c, *frame); err != nil {
			h.log.Warn("frame dispatch failed", "runner_id", c.id, "type", frame.Type, "error", err)
		}
	}
}

// backAgain reports whether the runner of a connection that has just ended has connected anew meanwhile, as when a busy
// database held up the end of the old one, and puts right that it was marked as gone.
func (h *Handler) backAgain(ctx context.Context, id string) bool {
	h.mu.Lock()
	back := h.conns[id]
	h.mu.Unlock()
	if back == nil {
		return false
	}
	if err := h.repo.SetConnected(ctx, id, true); err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		h.log.Warn("runner reconnect repo update failed", "runner_id", id, "error", err)
		back.storedBeat(time.Time{})
	}
	return true
}

// dispatchFrame translates a runner frame into a bus event; a terminal result frees the runner.
func (h *Handler) dispatchFrame(ctx context.Context, c *runnerConn, f Frame) error {
	switch f.Type {
	case FrameHeartbeat:
		return h.heartbeat(ctx, c, f)
	case FrameBuildProgress:
		if f.Step == 1 {
			return h.bus.Publish(ctx, TopicDeployBuildStarted, BuildStartedEvent{ID: f.ID, Total: f.Total, Log: f.Log})
		}
		return h.bus.Publish(ctx, TopicDeployBuildProgress, BuildProgressEvent{ID: f.ID, Step: f.Step, Total: f.Total, Log: f.Log})
	case FrameBuildResult:
		// build_result is a phase terminal, not a job terminal: the runner deploys next, freed by deploy_result.
		return h.bus.Publish(ctx, TopicDeployBuildCompleted, BuildCompletedEvent{ID: f.ID, Status: f.Status, Artifacts: f.Artifacts, Error: f.Error})
	case FrameDeployProgress:
		return h.bus.Publish(ctx, TopicDeployDeployProgress, DeployProgressEvent{ID: f.ID, Phase: f.Phase, Log: f.Log})
	case FrameDeployLog:
		return h.bus.Publish(ctx, TopicDeployLog, DeployLogEvent{ID: f.ID, Phase: f.Phase, Log: f.Log, TS: f.TS})
	case FrameDeployResult:
		err := h.endDeploy(ctx, DeployStatusChangedEvent{
			ID: f.ID, Status: f.Status, Error: f.Error, Address: f.Address, Commit: f.Commit, BuiltWith: f.BuiltWith, Services: f.Services, ServicesPartial: f.ServicesPartial, OldServes: f.OldServes,
		})
		c.clearJob(f.ID)
		h.wake(c)
		return err
	case FrameDiscoverResult, FrameLogsChunk, FrameLogsEnd, FrameHarnessDialRefused, FrameT3PairToken, FrameGitCloneResult, FrameRestartResult, FrameInstallToolResult, FrameGitIdentityResult, FrameStackSleepResult, FrameStackStopResult, FrameImageBuilt, FrameRunRulesResult, FrameImageScanResult, FrameDatabaseDumpResult, FrameBuildPlanned, FrameShellOutput, FrameShellResult:
		h.deliverReply(c, f)
		return nil
	case FrameImageRequest:
		h.startRelay(c, f)
		return nil
	case FrameFacts:
		return h.publishFacts(ctx, c, f)
	case FrameContainerEvent, FrameContainerStates, FrameLog, FrameRequestCounts, FrameSecretsChanged, FrameMachineMetrics:
		return h.machineFrame(ctx, c, f)
	case FrameJoinNetworksResult, FrameGatewayRoutesResult, FrameStackTeardownResult:
		h.dockerAnswered(ctx, c, f)
		return nil
	case FrameUpgradeProgress:
		h.log.Info("instance upgrade progress", "runner_id", c.id, "upgrade_id", f.ID, "log", f.Log)
		return nil
	case FrameUpgradeResult:
		return h.handleUpgradeResult(ctx, c, f)
	default:
		return nil
	}
}

// dockerAnswered logs a request on the machine's Docker that failed; only a teardown has something waiting on its answer.
func (h *Handler) dockerAnswered(ctx context.Context, c *runnerConn, f Frame) {
	if f.Status == BuildStatusFailed {
		h.log.Warn("request failed on runner", "frame", f.Type, "runner_id", c.id, "gateway_container", f.GatewayContainer, "slug", f.StackSlug, "error", f.Error)
	}
	if f.Type == FrameStackTeardownResult {
		if f.Log != "" {
			h.log.Warn("a deleted stack's name still has containers on its machine", "machine", c.on(), "slug", f.StackSlug, "runner_said", f.Log)
		}
		h.teardownAnswered(ctx, c, f.StackSlug)
	}
}

// machineFrame routes what only a machine runner sends: its Docker events, request counts and its own log records.
func (h *Handler) machineFrame(ctx context.Context, c *runnerConn, f Frame) error {
	if f.Type == FrameLog {
		h.relayLogs(ctx, c, f)
		return nil
	}
	if f.Type == FrameRequestCounts {
		return h.publishRequestCounts(ctx, c, f)
	}
	if f.Type == FrameSecretsChanged {
		return h.publishSecretsChanged(ctx, c, f)
	}
	if f.Type == FrameMachineMetrics {
		return h.publishMetrics(ctx, c, f)
	}
	return h.publishContainers(ctx, c, f)
}

// askForMetrics asks a machine's runner for its once-a-minute sample with its containers' stats; a runner that predates
// the frame skips it, and one that predates stats_wanted sends the sample alone.
func (h *Handler) askForMetrics(ctx context.Context, c *runnerConn) {
	if !h.cfg.Metrics || c.personal || c.machineID == "" {
		return
	}
	if err := h.sendFrame(ctx, c, Frame{Type: FrameMetricsWanted, StatsWanted: true}); err != nil {
		h.log.Warn("asking for metrics failed", "runner_id", c.id, "error", err)
	}
}

// publishMetrics hands a machine runner's host sample to the use-case, stamped with the machine its connection
// belongs to; a personal runner never sends one.
func (h *Handler) publishMetrics(ctx context.Context, c *runnerConn, f Frame) error {
	if c.personal || c.machineID == "" {
		h.log.Warn("machine_metrics from a runner on no machine", "runner_id", c.id)
		return nil
	}
	// Each sample costs a write and a live frame to everyone who sees the machine, so a connection gets one a minute.
	minute := h.cfg.Now().UTC().Truncate(time.Minute)
	if !minute.After(c.sampledMinute) {
		return nil
	}
	c.sampledMinute = minute
	return h.bus.Publish(ctx, TopicMachineMetrics, MachineMetricsEvent{MachineID: c.machineID, Machine: c.on(), Sample: *f.Metrics, Stats: f.Stats})
}

// publishRequestCounts hands a machine runner's proxy counts to the deploy domain, stamped with the machine its
// connection belongs to; a personal runner never sends them.
func (h *Handler) publishRequestCounts(ctx context.Context, c *runnerConn, f Frame) error {
	if c.personal {
		h.log.Warn("request counts from a personal runner", "runner_id", c.id)
		return nil
	}
	return h.bus.Publish(ctx, TopicRequestCounts, RequestCountsEvent{Machine: c.on(), Counts: f.Counts, Partial: f.Partial})
}

// publishSecretsChanged hands a machine runner's secret check to the deploy domain, stamped with the machine its
// connection belongs to; a personal runner never sends one.
func (h *Handler) publishSecretsChanged(ctx context.Context, c *runnerConn, f Frame) error {
	if c.personal {
		h.log.Warn("secrets_changed from a personal runner", "runner_id", c.id)
		return nil
	}
	return h.bus.Publish(ctx, TopicSecretsChanged, SecretsChangedReport{Machine: c.on(), Changes: f.SecretChanges})
}

// publishContainers hands a machine runner's Docker events to the deploy domain, which knows whose containers they are;
// a personal runner never sends them.
func (h *Handler) publishContainers(ctx context.Context, c *runnerConn, f Frame) error {
	if c.personal {
		h.log.Warn("container frame from a personal runner", "runner_id", c.id, "type", f.Type)
		return nil
	}
	if f.Type == FrameContainerStates {
		for i, st := range f.States {
			if st.HealthOutput != "" {
				f.States[i].HealthOutput = h.maskHealth(ctx, c, st)
			}
		}
		return h.bus.Publish(ctx, TopicContainerStates, ContainerStatesEvent{Machine: c.on(), States: f.States, Step: f.Step, Total: f.Total})
	}
	return h.bus.Publish(ctx, TopicContainerEvent, ContainerEvent{
		Machine: c.on(), Container: f.Container, Project: f.Project, Service: f.Service, Action: f.Action, ExitCode: f.ExitCode, Done: f.Done, At: f.TS,
	})
}

func (h *Handler) maskHealth(ctx context.Context, c *runnerConn, st ContainerState) string {
	if h.cfg.MaskHealth == nil {
		return ""
	}
	return h.cfg.MaskHealth(ctx, c.on(), st.Project, st.Container, st.HealthOutput)
}

// relayLogs writes a machine runner's records to the log store, stamped from its connection; a personal runner's
// logs stay on its computer, so a frame from one is dropped.
func (h *Handler) relayLogs(ctx context.Context, c *runnerConn, f Frame) {
	if c.personal {
		return
	}
	machine := c.on()
	if machine == "" {
		machine = c.machineID
	}
	h.cfg.Logs.Emit(ctx, logging.Stamp{Source: "runner", Name: c.name, ID: c.id, Machine: machine, Version: c.version}, f.Records)
}

// storeBeatEvery is how often a runner's beats reach the database. A disconnect stores when it was last there.
const storeBeatEvery = time.Minute

// storeBeat writes the runner's beat and its machine's. One that fails is made again with the next beat, since it also
// puts right a runner marked as gone while it is here.
func (h *Handler) storeBeat(ctx context.Context, c *runnerConn, at time.Time) error {
	if !c.beatDue() {
		return nil
	}
	now := time.Now()
	c.storedBeat(now) // before the write, so a rename or a mark meanwhile still has the next one written
	if err := h.repo.Heartbeat(ctx, c.id, at); err != nil {
		c.storedBeat(time.Time{})
		return fmt.Errorf("runner heartbeat repo: %w", err)
	}
	if !h.touchMachine(ctx, c) {
		c.storedBeat(time.Time{})
	}
	return nil
}

// heartbeat records a runner's beat; a personal runner's is never published, since the topic reaches automations.
func (h *Handler) heartbeat(ctx context.Context, c *runnerConn, f Frame) error {
	c.touchHeartbeat()
	if err := h.storeBeat(ctx, c, time.Unix(f.TS, 0).UTC()); err != nil {
		return err
	}
	if c.personal {
		return nil
	}
	// A deploy put back while this runner was idle, after a failed token lookup say, has nothing else to wake it.
	h.wake(c)
	return h.bus.Publish(ctx, TopicRunnerHeartbeat, RunnerHeartbeatEvent{RunnerID: c.id, TS: f.TS})
}

// deliverReply routes a frame answering a server request to whoever waits on its id.
func (h *Handler) deliverReply(c *runnerConn, f Frame) {
	switch f.Type {
	case FrameLogsChunk, FrameLogsEnd:
		h.deliverLogs(f)
	case FrameHarnessDialRefused:
		h.deliverRefusal(c, f)
	case FrameT3PairToken, FrameGitCloneResult, FrameRestartResult, FrameInstallToolResult, FrameGitIdentityResult, FrameStackSleepResult, FrameStackStopResult, FrameImageBuilt, FrameRunRulesResult, FrameDatabaseDumpResult, FrameImageScanResult, FrameBuildPlanned, FrameDiscoverResult:
		h.deliverAnswer(c, f)
	case FrameShellOutput, FrameShellResult:
		h.deliverShell(c, f)
	}
}

// handleUpgradeRequest is the instance.upgrade_requested consumer (TopicInstanceUpgradeRequested's own doc
// comment explains the bus-topic choice): it dispatches assign_upgrade to the connected runner named instance.
// RequestUpgrade already checked the runner was free, but a deploy may have taken it since, which fails the upgrade: the
// runner drops the job it has for the one it is sent. A disconnect since that check is not an error here, as
// UpgradeStatus's lazy resolution fails the record after upgradeResolveWindow either way.
func (h *Handler) handleUpgradeRequest(ctx context.Context, ev eventbus.Event) error {
	var req InstanceUpgradeRequestedEvent
	if err := json.Unmarshal(ev.Payload, &req); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse instance.upgrade_requested: %w", err))
	}
	c := h.connNamed(instanceRunnerName)
	if c == nil {
		h.log.Warn("instance upgrade requested but the instance runner is not connected", "upgrade_id", req.ID)
		return nil
	}
	if !h.claimUpgrade(c, req.ID) {
		h.failPendingUpgrade(ctx, req.ID, "instance runner is busy")
		return nil
	}
	frame := Frame{Type: FrameAssignUpgrade, ID: req.ID, Version: req.Version}
	if err := h.sendFrame(ctx, c, frame); err != nil {
		h.log.Warn("assign_upgrade send failed", "upgrade_id", req.ID, "error", err)
		c.clearUpgrade(req.ID)
	}
	return nil
}

// claimUpgrade gives c the upgrade under h.mu, as claim gives it a deploy, so one never lands on the other.
func (h *Handler) claimUpgrade(c *runnerConn, id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.free(c) {
		return false
	}
	c.setUpgrade(id)
	return true
}

// handleUpgradeResult persists the runner's started/failed verdict and announces it; a failed result frees the
// runner's slot, while started leaves it held since the runner (and this connection) is about to be recreated.
func (h *Handler) handleUpgradeResult(ctx context.Context, c *runnerConn, f Frame) error {
	if f.Status == UpgradeStatusFailed {
		c.clearUpgrade(f.ID)
		h.wake(c)
	}
	if h.cfg.Upgrades == nil {
		return nil
	}
	if err := h.cfg.Upgrades.SetStatus(ctx, f.ID, f.Status, f.Error); err != nil {
		return fmt.Errorf("set instance upgrade %s status: %w", f.ID, err)
	}
	u, err := h.cfg.Upgrades.GetByID(ctx, f.ID)
	if err != nil {
		return fmt.Errorf("get instance upgrade %s: %w", f.ID, err)
	}
	h.publish(ctx, TopicInstanceUpgradeChanged, u)
	return nil
}

// failPendingUpgrade fails id's record, but only while it is still pending: a disconnect after upgrade_result "started"
// is the expected restart of the runner, not a failure.
func (h *Handler) failPendingUpgrade(ctx context.Context, id, reason string) {
	if h.cfg.Upgrades == nil {
		return
	}
	u, err := h.cfg.Upgrades.GetByID(ctx, id)
	if err != nil {
		h.log.Warn("instance upgrade lookup failed", "upgrade_id", id, "error", err)
		return
	}
	if u.Status != UpgradeStatusPending {
		return
	}
	if err := h.cfg.Upgrades.SetStatus(ctx, id, UpgradeStatusFailed, reason); err != nil {
		h.log.Warn("failing the instance upgrade failed", "upgrade_id", id, "error", err)
		return
	}
	u.Status = UpgradeStatusFailed
	u.Error = reason
	h.publish(ctx, TopicInstanceUpgradeChanged, u)
}

// publishPresence announces a runner connecting or going away; a personal runner's reaches only its owner.
func (h *Handler) publishPresence(ctx context.Context, c *runnerConn, connected bool) {
	if c.personal && !connected {
		h.holdOffline(ctx, c)
		return
	}
	if c.personal {
		h.releaseHold(c.id)
		h.publish(ctx, TopicPersonalChanged, personalChanged(c.record, PersonalConnected, ""))
		return
	}
	if connected {
		h.publish(ctx, TopicRunnerConnected, RunnerConnectedEvent{RunnerID: c.id, Name: c.name, EnrolledBy: c.record.EnrolledBy, MachineID: c.machineID, Managers: c.managers})
		return
	}
	h.publish(ctx, TopicRunnerDisconnected, RunnerDisconnectedEvent{RunnerID: c.id, Reason: "disconnected", EnrolledBy: c.record.EnrolledBy, MachineID: c.machineID})
}

// touchMachine refreshes the connected runner's machine last_seen at connect and with each beat stored; best-effort, false
// when it failed.
func (h *Handler) touchMachine(ctx context.Context, c *runnerConn) bool {
	if h.cfg.Machines == nil || c.machineID == "" {
		return true
	}
	if err := h.cfg.Machines.Touch(ctx, c.machineID, c.on(), time.Now().UTC()); err != nil {
		h.log.Warn("machine touch failed", "runner_id", c.id, "machine_id", c.machineID, "error", err)
		return false
	}
	return true
}

// leaveMachine stores the last beat of a connection that ended, which its machine's last_seen can trail by a minute.
func (h *Handler) leaveMachine(ctx context.Context, c *runnerConn) {
	if h.cfg.Machines == nil || c.machineID == "" {
		return
	}
	if err := h.cfg.Machines.SeenAt(ctx, c.machineID, c.lastBeat().UTC()); err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		h.log.Warn("machine last beat not stored", "runner_id", c.id, "machine_id", c.machineID, "error", err)
	}
}

// watchdog disconnects a runner that misses MissedHeartbeats beats.
func (h *Handler) watchdog(c *runnerConn) {
	ticker := time.NewTicker(h.cfg.HeartbeatInterval)
	defer ticker.Stop()
	window := h.cfg.HeartbeatInterval * time.Duration(h.cfg.MissedHeartbeats)
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-ticker.C:
			if time.Since(c.lastBeat()) > window {
				h.log.Warn("runner heartbeat timeout", "runner_id", c.id)
				_ = c.ws.Close(websocket.StatusPolicyViolation, "heartbeat timeout") //nolint:errcheck // the close frame is a courtesy; the connection ends either way
				return
			}
		}
	}
}

func (h *Handler) closeAll(reason string) {
	h.stopHolds()
	h.mu.Lock()
	conns := slices.Collect(maps.Values(h.conns))
	h.mu.Unlock()
	for _, c := range conns {
		c.cancel()
		_ = c.ws.Close(websocket.StatusGoingAway, reason) //nolint:errcheck // the close frame is a courtesy; the connection ends either way
	}
	h.closeStreams("")
}

// removeConn drops c from the live set and reports whether it was still the runner's current connection.
func (h *Handler) removeConn(c *runnerConn) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.conns[c.id] != c {
		return false
	}
	delete(h.conns, c.id)
	return true
}

// Runners returns the live connection set with each runner's running job.
func (h *Handler) Runners() []RunnerStatus {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]RunnerStatus, 0, len(h.conns))
	for id, c := range h.conns {
		out = append(out, RunnerStatus{RunnerID: id, Name: c.name, RunningJob: c.runningJob(), Shell: c.shell})
	}
	return out
}

// Queue returns the deploys waiting for a runner, FIFO order.
func (h *Handler) Queue() []QueuedJob {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]QueuedJob, 0, len(h.pending))
	for _, req := range h.pending {
		out = append(out, req.Queued())
	}
	return out
}

// Cancel stops a queued or running job, and ends a deploy the handler does not hold: one still on its way here, which the
// mark then drops, or one whose end was lost, which nothing else would settle.
func (h *Handler) Cancel(ctx context.Context, id string) error {
	h.cancel(ctx, id)
	return nil
}

// cancel is Cancel that returns the runner it took the job from, nil when none had it.
func (h *Handler) cancel(ctx context.Context, id string) *runnerConn {
	h.mu.Lock()
	if h.justEnded(id) {
		h.mu.Unlock()
		return nil
	}
	queued := h.unqueue(id)
	c := h.runningOn(id)
	if c != nil && !c.askCancel(id) {
		c.clearJob(id)
	}
	if !queued && c == nil {
		h.cancelled[id] = true
	}
	h.mu.Unlock()

	if queued {
		h.failUnstarted(ctx, id, DeployErrorCancelled)
		return nil
	}
	if c == nil {
		h.failDeploy(ctx, id, DeployErrorCancelled)
		return nil
	}
	if err := h.sendFrame(ctx, c, Frame{Type: FrameCancel, ID: id}); err != nil {
		h.log.Warn("cancel frame send failed", "runner_id", c.id, "id", id, "error", err)
	}
	// Only the runner knows whether the new version has taken over by now, and its result says so.
	if c.answersCancel {
		return c
	}
	h.failDeploy(ctx, id, DeployErrorCancelled)
	h.wake(c)
	return c
}

// JoinNetworks pushes an ad hoc join_networks frame to the connected runner for machine: an exposure created
// for an already-running stack. Best-effort — a runner that isn't currently
// connected is not an error, since the stack's next deploy carries the same join step (assign_deploy's own
// gateway_container/join_networks fields).
func (h *Handler) JoinNetworks(ctx context.Context, machine, gatewayContainer string, networks []string) error {
	c := h.connOnMachine(machine)
	if c == nil {
		return nil
	}
	return h.sendFrame(ctx, c, Frame{Type: FrameJoinNetworks, GatewayContainer: gatewayContainer, JoinNetworks: networks})
}

// SetRoutes pushes a gateway_routes frame to the connected runner for machine; like JoinNetworks it is best-effort, and a
// runner that isn't connected is not an error since its next connect has the routes sent again.
func (h *Handler) SetRoutes(ctx context.Context, machine, gatewayContainer, routes string) error {
	c := h.connOnMachine(machine)
	if c == nil {
		return nil
	}
	return h.sendFrame(ctx, c, Frame{Type: FrameGatewayRoutes, GatewayContainer: gatewayContainer, GatewayRoutes: routes})
}

// connOnMachine returns any connected deploy runner on machine, busy or not, or nil.
func (h *Handler) connOnMachine(machine string) *runnerConn {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.machineConnLocked(machine)
}

// MachineOnline reports whether a deploy runner on machine is connected.
func (h *Handler) MachineOnline(machine string) bool { return h.connOnMachine(machine) != nil }

// machineConnLocked is connOnMachine for a caller already holding h.mu.
func (h *Handler) machineConnLocked(machine string) *runnerConn {
	for _, c := range h.conns {
		if !c.personal && c.on() == machine {
			return c
		}
	}
	return nil
}

// connNamed returns the connected deploy runner named name, or nil.
func (h *Handler) connNamed(name string) *runnerConn {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, c := range h.conns {
		if !c.personal && c.name == name {
			return c
		}
	}
	return nil
}

// Uninstall tells a connected runner it was removed and drops it from dispatch at once; the runner uninstalls
// itself and exits, and the close completes in the background so removal never waits on it.
func (h *Handler) Uninstall(ctx context.Context, runnerID string) {
	h.closeStreams(runnerID)
	h.mu.Lock()
	c := h.conns[runnerID]
	if c != nil {
		delete(h.conns, runnerID)
	}
	maps.DeleteFunc(h.joining, func(j *runnerConn, _ bool) bool { return j.id == runnerID })
	h.mu.Unlock()
	if c != nil {
		h.sendOff(ctx, c)
	}
}

// sendOff tells a removed runner to uninstall itself and closes its connection.
func (h *Handler) sendOff(ctx context.Context, c *runnerConn) {
	if err := h.sendFrame(ctx, c, Frame{Type: FrameUninstall}); err != nil {
		h.log.Warn("uninstall frame send failed", "runner_id", c.id, "error", err)
	}
	logging.Go(h.log, "runner close", func() { _ = c.ws.Close(websocket.StatusNormalClosure, "runner removed") }) //nolint:errcheck // the read loop sees the close either way
}

// sendFrame writes one frame; safe for concurrent callers (writeMu serializes frames).
func (h *Handler) sendFrame(ctx context.Context, c *runnerConn, f Frame) error {
	_, err := h.sendFrameIf(ctx, c, f, func() bool { return true })
	return err
}

// sendFrameIf is sendFrame for a frame that may be outdated by its turn to be written: it is dropped unless still holds.
func (h *Handler) sendFrameIf(ctx context.Context, c *runnerConn, f Frame, still func() bool) (sent bool, err error) {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if !still() {
		return false, nil
	}
	// A context that ends during a write closes the runner's connection, and the caller's may be a browser's request.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), h.cfg.WriteTimeout)
	defer cancel()
	return true, wsjson.Write(ctx, c.ws, f)
}

func (h *Handler) publish(ctx context.Context, topic string, payload any) {
	if err := h.bus.Publish(ctx, topic, payload); err != nil {
		h.log.Warn("bus publish failed", "topic", topic, "error", err)
	}
}

// reads reports whether the runner reported every one of managers ready.
func (c *runnerConn) reads(managers []string) bool {
	return !slices.ContainsFunc(managers, func(m string) bool {
		return !slices.Contains(c.managers, ManagerState{Manager: m, State: ManagerReady})
	})
}

func (c *runnerConn) touchHeartbeat() {
	c.hbMu.Lock()
	c.lastHeartbeat = time.Now()
	c.hbMu.Unlock()
}

// beatDue reports whether the beat just heard is to be stored: the watchdog goes by memory, and what shows when a runner was
// last seen is right to the minute while it is connected.
func (c *runnerConn) beatDue() bool {
	c.hbMu.Lock()
	defer c.hbMu.Unlock()
	return c.beatStored.IsZero() || time.Since(c.beatStored) >= storeBeatEvery
}

func (c *runnerConn) storedBeat(at time.Time) {
	c.hbMu.Lock()
	defer c.hbMu.Unlock()
	c.beatStored = at
}

func (c *runnerConn) lastBeat() time.Time {
	c.hbMu.Lock()
	defer c.hbMu.Unlock()
	return c.lastHeartbeat
}

// setJob records the job this runner is executing and when it took it, or clears it with nil.
func (c *runnerConn) setJob(job *DeployRequestedEvent, startedAt time.Time) {
	c.jobMu.Lock()
	c.job, c.jobStartedAt, c.cancelAsked = job, startedAt, false
	c.jobMu.Unlock()
}

// runningJob is the live view of the current job, or nil when the runner is idle.
func (c *runnerConn) runningJob() *RunningJob {
	c.jobMu.Lock()
	defer c.jobMu.Unlock()
	if c.job == nil {
		return nil
	}
	return c.job.RunningJob(c.jobStartedAt)
}

// jobSnapshot returns the current job, or nil when the runner is idle.
func (c *runnerConn) jobSnapshot() *DeployRequestedEvent {
	c.jobMu.Lock()
	defer c.jobMu.Unlock()
	return c.job
}

// on is what the runner's machine is called now.
func (c *runnerConn) on() string {
	if name := c.renamed.Load(); name != nil {
		return *name
	}
	return c.machine
}

// renameInJob replaces the job rather than changing it, since a snapshot of it is read without the lock.
func (c *runnerConn) renameInJob(from, to string) {
	c.jobMu.Lock()
	defer c.jobMu.Unlock()
	if c.job == nil {
		return
	}
	job := *c.job
	job.renameMachine(from, to)
	c.job = &job
}

// askCancel notes a cancel of job id on a runner that answers it, and reports whether it does.
func (c *runnerConn) askCancel(id string) bool {
	c.jobMu.Lock()
	defer c.jobMu.Unlock()
	if !c.answersCancel || c.job == nil || c.job.ID != id {
		return false
	}
	c.cancelAsked = true
	return true
}

// wants reports whether id is the runner's job and nobody asked to cancel it.
func (c *runnerConn) wants(id string) bool {
	c.jobMu.Lock()
	defer c.jobMu.Unlock()
	return c.job != nil && c.job.ID == id && !c.cancelAsked
}

// idle reports whether the runner runs neither a deploy nor an upgrade.
func (c *runnerConn) idle() bool {
	return c.jobSnapshot() == nil && c.upgradeSnapshot() == ""
}

// clearJob drops the job when it matches id (terminal result, cancel, or disconnect) and reports whether it did.
func (c *runnerConn) clearJob(id string) bool {
	c.jobMu.Lock()
	defer c.jobMu.Unlock()
	if c.job == nil || c.job.ID != id {
		return false
	}
	c.job = nil
	if c.relay != nil {
		c.relay()
		c.relay = nil
	}
	return true
}

// setRelay ties a build on another machine to job id's end; false when that has come already.
func (c *runnerConn) setRelay(id string, cancel context.CancelFunc) bool {
	c.jobMu.Lock()
	defer c.jobMu.Unlock()
	if c.job == nil || c.job.ID != id || c.relay != nil {
		return false
	}
	c.relay = cancel
	return true
}

// setUpgrade records the instance_upgrades id this connection is running.
func (c *runnerConn) setUpgrade(id string) {
	c.upgradeMu.Lock()
	c.upgradeID = id
	c.upgradeMu.Unlock()
}

// upgradeSnapshot returns the running upgrade id, or "" when idle.
func (c *runnerConn) upgradeSnapshot() string {
	c.upgradeMu.Lock()
	defer c.upgradeMu.Unlock()
	return c.upgradeID
}

// clearUpgrade drops the upgrade id when it matches id (a failed result; a started result leaves it set since
// the connection is about to be torn down by the runner's own restart).
func (c *runnerConn) clearUpgrade(id string) {
	c.upgradeMu.Lock()
	defer c.upgradeMu.Unlock()
	if c.upgradeID == id {
		c.upgradeID = ""
	}
}
