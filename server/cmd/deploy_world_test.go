//go:build !race || go1.27

package main

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"modernc.org/sqlite"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/eventbus/inprocess"
	"github.com/otal-labs/nexul/internal/platform/eventbus/outbox"
	"github.com/otal-labs/nexul/internal/platform/hostcred"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/runner"
	"github.com/otal-labs/nexul/internal/topology"
)

// cables are the servers a runner can reach without a socket, by host: a goroutine reading a real one keeps the virtual
// clock from moving.
var cables sync.Map

func init() {
	transport := http.DefaultTransport.(*http.Transport)
	dial := transport.DialContext
	transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, _, _ := strings.Cut(addr, ":")
		if !strings.HasSuffix(host, ".deploys.test") {
			return dial(ctx, network, addr)
		}
		c, ok := cables.Load(host)
		if !ok {
			return nil, errors.New("connection refused")
		}
		return c.(*cable).dial(ctx)
	}
}

// cable is one server process's listener, over pipes.
type cable struct {
	accepted chan net.Conn
	done     chan struct{}
	once     sync.Once
	mu       sync.Mutex
	open     []*line
	// handover is called once, as the server writes the frame that gives a runner its job.
	handover func()
}

// line is one end of a runner's connection. Once dead, nothing written arrives and neither end hears the other go, as when
// a host sleeps.
type line struct {
	net.Conn
	cable  *cable
	dead   atomic.Bool
	closed chan struct{}
	once   sync.Once
}

func (l *line) Write(b []byte) (int, error) {
	if l.dead.Load() {
		return len(b), nil
	}
	if bytes.Contains(b, []byte(`"type":"assign_`)) {
		l.cable.mu.Lock()
		do := l.cable.handover
		l.cable.handover = nil
		l.cable.mu.Unlock()
		if do != nil {
			do()
		}
	}
	return l.Conn.Write(b)
}

func (l *line) Read(b []byte) (int, error) {
	n, err := l.Conn.Read(b)
	if err != nil && l.dead.Load() {
		<-l.closed
	}
	return n, err
}

func (l *line) Close() error {
	l.once.Do(func() { close(l.closed) })
	return l.Conn.Close()
}

func (c *cable) dial(ctx context.Context) (net.Conn, error) {
	a, b := net.Pipe()
	near, far := &line{Conn: a, cable: c, closed: make(chan struct{})}, &line{Conn: b, cable: c, closed: make(chan struct{})}
	select {
	case c.accepted <- far:
	case <-c.done:
		return nil, errors.New("connection refused")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.open = append(c.open, near, far)
	return near, nil
}

func (c *cable) Accept() (net.Conn, error) {
	select {
	case conn := <-c.accepted:
		return conn, nil
	case <-c.done:
		return nil, net.ErrClosed
	}
}

func (c *cable) Addr() net.Addr { return &net.TCPAddr{} }

// Close is called by the test and by the server it stops, at the same moment.
func (c *cable) Close() error {
	c.once.Do(func() { close(c.done) })
	c.cut()
	return nil
}

// cut breaks every connection there is.
func (c *cable) cut() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, conn := range c.open {
		_ = conn.Close() //nolint:errcheck // a pipe's close never fails
	}
	c.open = nil
}

// die makes every connection there is dead.
func (c *cable) die() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, l := range c.open {
		l.dead.Store(true)
	}
}

func (c *cable) died() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.ContainsFunc(c.open, func(l *line) bool { return l.dead.Load() })
}

// dockerHost is one machine's Docker and git, which outlive the runner that calls them. A command takes the time the story
// gives it; one killed meanwhile was done by the daemon anyway, or not, as the story says.
type dockerHost struct {
	mu      sync.Mutex
	up      map[string]hostContainer
	ran     map[string]time.Time // when each image was first asked of docker run
	touched time.Time            // the first command since the story's deploy
	calls   int
	made    int    // containers so far
	hung    string // the command that never answered
	story   deployStory
	begun   chan struct{} // closed as the command starts that the runner dies at
	next    bool          // the next deploy is under way: nothing of its own hangs or turns out sick
	calm    bool          // the story is over: every command is quick and works
}

type hostContainer struct {
	id, stack string // stack is what the runner's label says, "" without one
	image     string
	started   time.Time
	sick      bool
}

// neighbour is another stack's container, which has a name the swap of api would use.
func neighbour(name string) hostContainer {
	return hostContainer{id: "neighbour", stack: name, image: "acme/neighbour:1"}
}

// ofStack are the containers there are but the neighbour. Callers hold h.mu.
func (h *dockerHost) ofStack() map[string]hostContainer {
	up := maps.Clone(h.up)
	delete(up, h.story.neighbour)
	return up
}

// robbed says so when the neighbour is gone. Callers hold h.mu.
func (h *dockerHost) robbed() string {
	if name := h.story.neighbour; name != "" && h.up[name] != neighbour(name) {
		return "the neighbour " + name + " is gone"
	}
	return ""
}

// of runs the commands of one runner's process: they end with it, and it starts none after, not even to clean up.
func (h *dockerHost) of(process context.Context) runner.CommandRunner {
	return func(ctx context.Context, dir string, logf func(string), name string, args ...string) error {
		if process.Err() != nil {
			return process.Err()
		}
		ctx, end := context.WithCancel(ctx)
		defer end()
		defer context.AfterFunc(process, end)()
		return h.run(ctx, dir, logf, name, args...)
	}
}

func (h *dockerHost) run(ctx context.Context, _ string, logf func(string), name string, args ...string) error {
	takes, meant := h.takes(name, askedOfDocker(ctx, args)), h.byName()
	select {
	case <-ctx.Done():
		if h.story.doneAnyway && name == "docker" {
			_, _ = h.do(args, meant) //nolint:errcheck // nobody is left to hear it
		}
		return ctx.Err()
	case <-time.After(takes):
	}
	if name != "docker" {
		return nil
	}
	out, err := h.do(args, meant)
	if err == nil && out != "" {
		logf(out)
	}
	return err
}

// askedOfDocker is the command as one line. An in-place deploy asks the same of Docker as a teardown, which has minutes for it.
func askedOfDocker(ctx context.Context, args []string) string {
	line := strings.Join(args, " ")
	if until, limited := ctx.Deadline(); line == teardownOfAPI && (!limited || time.Until(until) > 10*time.Minute) {
		return line + " to replace it"
	}
	return line
}

// takes is how long the command that starts now needs: for ever for the one that hangs.
func (h *dockerHost) takes(name, line string) time.Duration {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.touched.IsZero() {
		h.touched = time.Now()
	}
	h.calls++
	if !h.calm && line == h.story.diesAt {
		h.story.diesAt = ""
		close(h.begun)
	}
	if h.calm || h.next && line != teardownOfAPI {
		return 100 * time.Millisecond
	}
	if h.hung == "" && name == "docker" && (line == h.story.hangs || strings.HasPrefix(line, h.story.hangs+" ")) {
		h.hung = line
		return 1000 * time.Hour
	}
	return h.story.commands[h.calls%len(h.story.commands)]
}

// byName is each container's id, by its name now: Docker looks a name up as a command begins, so one that takes long leaves
// a container that has come by the name since.
func (h *dockerHost) byName() map[string]string {
	h.mu.Lock()
	defer h.mu.Unlock()
	ids := map[string]string{}
	for name, c := range h.up {
		ids[name] = c.id
	}
	return ids
}

func (h *dockerHost) do(a []string, meant map[string]string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	last := a[len(a)-1]
	switch a[0] {
	case "run":
		label, _ := strings.CutPrefix(a[slices.Index(a, "--label")+1], "io.nexul.stack=")
		return "", h.start(a[slices.Index(a, "--name")+1], last, label)
	case "rm":
		for _, n := range a[2:] {
			maps.DeleteFunc(h.up, func(_ string, c hostContainer) bool { return c.id == n || c.id == meant[n] })
		}
	case "ps":
		var out strings.Builder
		if slices.Contains(a, `{{.ID}} {{.Names}} {{.Label "io.nexul.stack"}}`) {
			for name, c := range h.up {
				fmt.Fprintln(&out, c.id, name, c.stack)
			}
		}
		return out.String(), nil
	case "rename":
		return "", h.rename(a[1], a[2])
	case "image":
		return `{"Test":["CMD","true"]}`, nil
	case "inspect":
		return h.inspect(a[2], last)
	case "compose":
		return h.compose(a), nil
	}
	return "", nil
}

// composeContainer is the one container of the stack when it is a compose project.
const composeContainer = "api-web-1"

// compose does what a compose command asks. Only the stack that comes after the story's own may be a project.
func (h *dockerHost) compose(a []string) string {
	switch {
	case slices.Contains(a, "up"):
		h.up[composeContainer] = hostContainer{id: composeContainer, image: nextImage, started: time.Now()}
	case slices.Contains(a, "down"):
		delete(h.up, composeContainer)
	case slices.Contains(a, "config"):
		return `{"services":{}}`
	case slices.Contains(a, "ps"):
		if _, ok := h.up[composeContainer]; ok {
			return `{"Name":"` + composeContainer + `","Service":"web"}`
		}
	}
	return ""
}

func (h *dockerHost) nextIsOn() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.next
}

// left says what else runs beside the one container that should, "" for nothing.
func (h *dockerHost) left(container string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.hung == teardownOfAPI {
		return "" // a teardown that fails is not tried again (ADR 0158)
	}
	for name := range h.ofStack() {
		if name != container {
			return fmt.Sprintf("%s of the deleted stack stays: %v", name, h.up)
		}
	}
	return ""
}

func (h *dockerHost) start(name, image, stack string) error {
	if _, taken := h.up[name]; taken {
		return errors.New("name in use")
	}
	if _, before := h.ran[image]; !before {
		h.ran[image] = time.Now()
	}
	h.made++
	h.up[name] = hostContainer{id: fmt.Sprint("c", h.made), stack: stack, image: image, started: time.Now(), sick: h.story.sick && !h.calm && !h.next}
	return nil
}

func (h *dockerHost) rename(from, to string) error {
	for name, c := range h.up {
		if c.id == from {
			from = name
		}
	}
	c, ok := h.up[from]
	if !ok {
		return errors.New("No such container")
	}
	if _, taken := h.up[to]; taken {
		return errors.New("name in use")
	}
	delete(h.up, from)
	h.up[to] = c
	return nil
}

func (h *dockerHost) inspect(format, name string) (string, error) {
	c, ok := h.up[name]
	if !ok {
		return "", errors.New("No such container")
	}
	health := "healthy"
	if c.sick {
		health = "unhealthy"
	}
	// One slower than a swap waits is the story's own, never the next deploy's.
	if !h.calm && (!h.next || h.story.healthyAfter < 5*time.Minute) && time.Since(c.started) < h.story.healthyAfter {
		health = "starting"
	}
	state := `{"Status":"running","Health":{"Status":"` + health + `"}}`
	switch format {
	case "{{.State.Status}}":
		return "running", nil
	case "{{json .State}}":
		return state, nil
	}
	return `{"Config":{"Image":"` + c.image + `"},"State":` + state + `,"NetworkSettings":{"Networks":{}}}`, nil
}

// serves is the image behind the name a gateway sends to, "" for none.
func (h *dockerHost) serves(slug string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.up[slug].image
}

// tokenDesk is GitHub answering for clone tokens.
type tokenDesk struct{ w *deployWorld }

func (d tokenDesk) RepoToken(ctx context.Context, _ string) (runner.CloneCredentials, error) {
	select {
	case <-ctx.Done():
		return runner.CloneCredentials{}, ctx.Err()
	case <-time.After(d.w.story.tokenTakes):
	}
	left := d.w.story.tokenFor - time.Since(d.w.asked)
	if left <= 0 || d.w.story.token == "ok" || d.w.docker.nextIsOn() {
		return runner.CloneCredentials{Token: "t"}, nil
	}
	switch d.w.story.token {
	case "refused":
		return runner.CloneCredentials{}, apperrs.ErrForbidden
	case "limited":
		return runner.CloneCredentials{}, &apperrs.RetryAfterError{Wait: left, Err: errors.New("rate limit")}
	case "limited in steps":
		return runner.CloneCredentials{}, &apperrs.RetryAfterError{Wait: min(left, time.Minute), Err: errors.New("rate limit")}
	}
	return runner.CloneCredentials{}, errors.New("502")
}

// teardownOfAPI is what a deleted stack's teardown asks of Docker.
const teardownOfAPI = "rm -f api"

// allRouted says every container has a hostname, so its deploys swap.
type allRouted struct{ ids func() []string }

func (allRouted) GatewayForStackNetwork(context.Context, string, string) (string, bool, error) {
	return "", false, nil
}

func (r allRouted) RoutedContainerIDs(context.Context) ([]string, error) { return r.ids(), nil }

// deployDatabase is one database file and the connections to it, which every process in turn gets already open and with its
// statements prepared: opening them would be most of what a story costs.
type deployDatabase struct {
	root  string // where its stories' runners check out, one place for all of them
	inner driver.Connector
	mu    sync.Mutex
	free  []*keptConn
}

func openDeployDatabase(t *testing.T) *deployDatabase {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, "deploys.db")
	migrated.Copy(t, path)
	// storage.OpenDB's settings, without the waits for the disk.
	inner, err := sqlite.NewConnector(path + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(OFF)&_pragma=foreign_keys(ON)&_txlock=immediate")
	require.NoError(t, err)
	d := &deployDatabase{root: root, inner: inner}
	t.Cleanup(func() {
		for _, c := range d.free {
			require.NoError(t, c.Conn.Close())
		}
	})
	return d
}

func (d *deployDatabase) Connect(ctx context.Context) (driver.Conn, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if n := len(d.free); n > 0 {
		c := d.free[n-1]
		d.free = d.free[:n-1]
		return c, nil
	}
	conn, err := d.inner.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return &keptConn{Conn: conn, of: d, prepared: map[string]driver.Stmt{}}, nil
}

func (d *deployDatabase) Driver() driver.Driver { return d.inner.Driver() }

type keptConn struct {
	driver.Conn
	of       *deployDatabase
	prepared map[string]driver.Stmt
}

// Close is a process letting go of the connection.
func (c *keptConn) Close() error {
	c.of.mu.Lock()
	defer c.of.mu.Unlock()
	c.of.free = append(c.of.free, c)
	return nil
}

func (c *keptConn) PrepareContext(ctx context.Context, q string) (driver.Stmt, error) {
	if stmt, ok := c.prepared[q]; ok {
		return stmt, nil
	}
	stmt, err := c.Conn.(driver.ConnPrepareContext).PrepareContext(ctx, q)
	if err != nil {
		return nil, err
	}
	c.prepared[q] = keptStmt{stmt}
	return c.prepared[q], nil
}

func (c *keptConn) QueryContext(ctx context.Context, q string, a []driver.NamedValue) (driver.Rows, error) {
	stmt, err := c.PrepareContext(ctx, q)
	if err != nil {
		return nil, err
	}
	return stmt.(driver.StmtQueryContext).QueryContext(ctx, a)
}

func (c *keptConn) ExecContext(ctx context.Context, q string, a []driver.NamedValue) (driver.Result, error) {
	stmt, err := c.PrepareContext(ctx, q)
	if err != nil {
		return nil, err
	}
	return stmt.(driver.StmtExecContext).ExecContext(ctx, a)
}

func (c *keptConn) BeginTx(ctx context.Context, o driver.TxOptions) (driver.Tx, error) {
	return c.Conn.(driver.ConnBeginTx).BeginTx(ctx, o)
}

// RegisterPreUpdateHook passes the storage serializer's write tracking through.
func (c *keptConn) RegisterPreUpdateHook(fn sqlite.PreUpdateHookFn) {
	c.Conn.(sqlite.HookRegisterer).RegisterPreUpdateHook(fn)
}

type keptStmt struct{ driver.Stmt }

func (keptStmt) Close() error { return nil }

func (s keptStmt) QueryContext(ctx context.Context, a []driver.NamedValue) (driver.Rows, error) {
	return s.Stmt.(driver.StmtQueryContext).QueryContext(ctx, a)
}

func (s keptStmt) ExecContext(ctx context.Context, a []driver.NamedValue) (driver.Result, error) {
	return s.Stmt.(driver.StmtExecContext).ExecContext(ctx, a)
}

// deployWorld is a server process that can die and come back, its database, and one machine with its runners.
type deployWorld struct {
	t        *testing.T
	story    deployStory
	database *deployDatabase
	machine  string
	address  string
	docker   *dockerHost
	asked    time.Time

	db     *sql.DB
	store  *storage.Store
	svc    *deploy.Service
	bus    *inprocess.Bus
	server *http.Server
	wire   *cable
	stop   context.CancelFunc

	runners []*deployRunner
	back    sync.WaitGroup // the runners that are away

	awaits atomic.Pointer[chan chan struct{}] // whoever waits for the next cancel to reach the handler

	mu   sync.Mutex
	ends map[string][]string // every end the bus heard, by deploy
}

type deployRunner struct {
	id         string
	credential string
	stop       context.CancelFunc
	done       chan struct{}
	away       atomic.Bool
}

func (w *deployWorld) boot() {
	db := sql.OpenDB(w.database)
	db.SetMaxOpenConns(2)
	db.SetMaxIdleConns(2)
	log := slog.New(slog.DiscardHandler)
	ctx, stop := context.WithCancel(context.Background())
	w.db, w.stop, w.store = db, stop, storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	w.bus = inprocess.New(inprocess.Options{Logger: log, DedupeStore: w.store.ProcessedEvents, DeadLetterStore: w.store.DeadLetters})
	w.svc = deploy.NewService(w.store.Deploys, w.store.Stacks, w.store.Services, nil)
	if w.story.swap {
		w.svc.SetGatewayJoin(allRouted{w.containerIDs})
	}
	handler := runner.NewHandler(runner.HandlerConfig{
		Bus: deployBus{w.bus, w.story.lag, w.story.deletionLag, &w.awaits}, Repo: w.store.Runners, Machines: w.store.Machines, Teardowns: w.store.Teardowns,
		Envs: runnerEnvLookupAdapter{deploy: w.svc}, GitTokens: tokenDesk{w}, Logger: log,
		HeartbeatInterval: deployBeat, MissedHeartbeats: 3, WriteTimeout: 10 * time.Second,
	})
	require.NoError(w.t, handler.Subscribe(ctx))
	require.NoError(w.t, w.bus.SubscribeWithConsumer(ctx, "topology.deploy_status", deploy.TopicDeployStatusChanged, late(w.story.lag, topologyDeployStatusHandler(w.svc, topology.NewService(w.store.Topology)))))
	require.NoError(w.t, w.bus.SubscribeWithConsumer(ctx, "deploy.log", deploy.TopicDeployLog, w.svc.HandleLog))
	require.NoError(w.t, w.bus.SubscribeWithConsumer(ctx, "story", deploy.TopicDeployStatusChanged, w.hear, inprocess.WithoutDedupe()))
	require.NoError(w.t, w.svc.RecoverAfterRestart(ctx))
	relay := outbox.NewRelay(w.store.Outbox, w.bus, outbox.RelayConfig{Wake: w.store.CommitsTo(storage.OutboxRelayWrites...).Next, Logger: log})
	go func() { _ = relay.Run(ctx) }() //nolint:errcheck // it returns only once this process is gone
	w.wire = &cable{accepted: make(chan net.Conn), done: make(chan struct{})}
	w.server = &http.Server{Handler: handler, ErrorLog: slog.NewLogLogger(slog.DiscardHandler, slog.LevelError), ReadHeaderTimeout: time.Minute}
	cables.Store(w.address, w.wire)
	server, wire := w.server, w.wire
	go func() { _ = server.Serve(wire) }() //nolint:errcheck // it returns only once this process is gone
}

func (w *deployWorld) hear(_ context.Context, ev eventbus.Event) error {
	var end runner.DeployStatusChangedEvent
	if err := json.Unmarshal(ev.Payload, &end); err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ends[end.ID] = append(w.ends[end.ID], end.Status+" "+end.Error)
	return nil
}

// deployBeat is how often a runner says it is there; a story lasts hours, so it is slower than the real one.
const deployBeat = 90 * time.Second

// die ends the server process as a kill does: what it had not written stays unwritten.
func (w *deployWorld) die() {
	cables.Delete(w.address)
	_ = w.db.Close() //nolint:errcheck // a killed process reports nothing
	w.stop()
	_ = w.server.Close() //nolint:errcheck // a killed process reports nothing
	_ = w.wire.Close()   //nolint:errcheck // it never fails
	_ = w.bus.Close()    //nolint:errcheck // its handlers fail on the closed database
}

func (w *deployWorld) startRunner(r *deployRunner) {
	ctx, stop := context.WithCancel(context.Background())
	process, end := context.WithCancel(context.Background())
	// Its commands end last, or one could fail before the runner knows that it was stopped.
	r.stop, r.done = func() { stop(); end() }, make(chan struct{})
	log := slog.New(slog.DiscardHandler)
	executor := runner.NewShellExecutor(w.docker.of(process), runner.ExecutorConfig{StackRoot: w.database.root}, log)
	client := runner.NewClient(runner.ClientConfig{
		URL: "ws://" + w.address + "/ws/runner", Credential: r.credential, Name: "box", Version: "dev", Logger: log,
		Executor:          executor,
		HeartbeatInterval: deployBeat, ConnectTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, BackoffBase: time.Second, BackoffMax: 10 * time.Second,
	})
	done := r.done
	go func() {
		defer close(done)
		executor.FinishSwaps(ctx)
		var beside sync.WaitGroup
		defer beside.Wait()
		beside.Go(func() { executor.RemoveLeftovers(ctx) })
		_ = client.Run(ctx) //nolint:errcheck // it returns only once this process is gone
	}()
}

func (w *deployWorld) killRunner(r *deployRunner) {
	r.stop()
	<-r.done
}

func (w *deployWorld) containerIDs() []string {
	var ids []string
	rows, err := w.db.Query(`SELECT id FROM services WHERE stack_id IN (SELECT id FROM stacks WHERE machine = ?)`, w.machine)
	if err != nil {
		return nil
	}
	defer func() { _ = rows.Close() }() //nolint:errcheck // read to its end below
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	if rows.Err() != nil {
		return nil
	}
	return ids
}

func late(lag time.Duration, h eventbus.Handler) eventbus.Handler {
	return func(ctx context.Context, ev eventbus.Event) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(lag):
			return h(ctx, ev)
		}
	}
}

// deployBus hands a deploy's request to the runner handler late, as a busy one is, and says when a cancel gets there.
type deployBus struct {
	*inprocess.Bus
	lag    time.Duration
	gone   time.Duration // how late the end of a stack is handled
	awaits *atomic.Pointer[chan chan struct{}]
}

func (b deployBus) Subscribe(ctx context.Context, topic string, h eventbus.Handler) error {
	switch topic {
	case runner.TopicDeployRequested:
		return b.Bus.Subscribe(ctx, topic, late(b.lag, h))
	case runner.TopicDeployCancelRequested:
		return b.Bus.Subscribe(ctx, topic, func(ctx context.Context, ev eventbus.Event) error {
			handled := make(chan struct{})
			defer close(handled)
			if awaits := b.awaits.Swap(nil); awaits != nil {
				*awaits <- handled
			}
			return h(ctx, ev)
		})
	}
	if topic == runner.TopicStackDeleted {
		return b.Bus.Subscribe(ctx, topic, late(b.gone, h))
	}
	return b.Bus.Subscribe(ctx, topic, h)
}

// enrol gives the machine n runners.
func (w *deployWorld) enrol(n int) {
	ctx, now := context.Background(), time.Now()
	require.NoError(w.t, w.store.Machines.Create(ctx, &runner.Machine{ID: "m-" + w.machine, Name: w.machine, StackRoot: w.database.root, FirstSeen: now, LastSeen: now}))
	for i := range n {
		id := fmt.Sprint("r-", w.machine, "-", i)
		credential, hash := hostcred.MintCredential("nxr_")
		require.NoError(w.t, w.store.Runners.CreateEnrollment(ctx, &runner.EnrollmentCode{ID: "e-" + id, CodeHash: "h-" + id, Name: id, Machine: w.machine, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}))
		require.NoError(w.t, w.store.Runners.Enroll(ctx, "h-"+id, &runner.Runner{ID: id, Name: id, MachineID: "m-" + w.machine, LastSeen: now, CreatedAt: now}, hash, now, nil))
		r := &deployRunner{id: id, credential: credential}
		w.runners = append(w.runners, r)
		w.startRunner(r)
	}
}

func (w *deployWorld) createStack(kind deploy.Strategy) *deploy.Stack {
	s, err := w.svc.CreateStack(context.Background(), deploy.Stack{
		ProjectID: "project-general", Name: "api", Machine: w.machine, Strategy: kind, DockerNetwork: "edge", BuildSource: &deploy.BuildSource{RepoOwner: "acme", RepoName: "api", Branch: "main", Dockerfile: "Dockerfile"},
	}, nil)
	require.NoError(w.t, err)
	return s
}

// settled waits until the deploy has ended, and returns its status and why it failed; "" when it has not within limit.
func (w *deployWorld) settled(id string, limit time.Duration) (status deploy.Status, reason string) {
	for start, look := time.Now(), 15*time.Second; ; look += look / 8 {
		d, err := w.svc.Get(context.Background(), id)
		require.NoError(w.t, err)
		if d.Status != deploy.StatusPending && d.Status != deploy.StatusRunning {
			lines, _, err := w.svc.LogTail(context.Background(), id, 200)
			require.NoError(w.t, err)
			for _, l := range lines {
				if why, ok := strings.CutPrefix(l.Text, "deploy failed: "); ok {
					reason = why
				}
			}
			return d.Status, reason
		}
		if time.Since(start) >= limit {
			return "", ""
		}
		time.Sleep(look)
	}
}

func (w *deployWorld) cancel(f *fate) error {
	err := w.svc.Cancel(context.Background(), f.deployID)
	if err == nil && f.cancelled.IsZero() {
		f.cancelled = time.Now()
	}
	return err
}

// sendAway ends a runner's process, and starts it again after a while.
func (w *deployWorld) sendAway(r *deployRunner, lasts time.Duration) {
	if r.away.Swap(true) {
		return
	}
	w.killRunner(r)
	w.back.Go(func() {
		time.Sleep(lasts)
		w.startRunner(r)
		r.away.Store(false)
	})
}

// handOver arms what happens while the server writes the job to a runner.
func (w *deployWorld) handOver(f *fate) {
	do := map[string]func(){
		"cut": func() {
			w.wire.cut()
			// The server notices, and ends the deploy, before the write fails.
			for range 1_000_000 {
				w.mu.Lock()
				noticed := len(w.ends[f.deployID]) > 0
				w.mu.Unlock()
				if noticed {
					return
				}
				runtime.Gosched()
			}
		},
		"cancel": func() {
			reached := make(chan chan struct{}, 1)
			w.awaits.Store(&reached)
			if w.cancel(f) != nil {
				w.awaits.Store(nil)
				return
			}
			w.yieldTo(<-reached)
		},
	}[w.story.handover]
	w.wire.mu.Lock()
	defer w.wire.mu.Unlock()
	w.wire.handover = do
}

// yieldTo lets a cancel's handler go as far as it can without the connection that is being written: it may end, or wait for
// that connection's lock, on which the virtual clock stands still.
func (*deployWorld) yieldTo(handled chan struct{}) {
	for range 10_000 {
		select {
		case <-handled:
			return
		default:
			runtime.Gosched()
		}
	}
}

// begin starts the story: from here commands take their time and may hang.
func (h *dockerHost) begin() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.calm, h.calls, h.touched = false, 0, time.Time{}
}

// goOn starts the next deploy: beside what the story still has under way, or after all of it.
func (h *dockerHost) goOn(beside bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.next, h.calm = true, !beside
}
