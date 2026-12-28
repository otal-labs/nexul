package runner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// fakeTeardownRepo is an in-memory TeardownRepo; its rows outlive any handler built on it, like the table does.
type fakeTeardownRepo struct {
	mu                 sync.Mutex
	rows               map[string][]Frame
	savedAt            time.Time // when every row was saved; zero is long ago
	saveErr, deleteErr error
}

func newFakeTeardownRepo() *fakeTeardownRepo { return &fakeTeardownRepo{rows: map[string][]Frame{}} }

func (f *fakeTeardownRepo) Save(_ context.Context, machine string, fr Frame) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.saveErr != nil {
		return f.saveErr
	}
	f.rows[machine] = append(f.rows[machine], fr)
	return nil
}

func (f *fakeTeardownRepo) List(_ context.Context, machine string) ([]KeptTeardown, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []KeptTeardown
	for _, fr := range f.rows[machine] {
		out = append(out, KeptTeardown{Slug: fr.StackSlug, Strategy: fr.Strategy, SavedAt: f.savedAt})
	}
	return out, nil
}

func (f *fakeTeardownRepo) Delete(_ context.Context, machine, slug string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.deleteErr != nil {
		return f.deleteErr
	}
	var kept []Frame
	for _, fr := range f.rows[machine] {
		if fr.StackSlug != slug {
			kept = append(kept, fr)
		}
	}
	f.rows[machine] = kept
	return nil
}

func (f *fakeTeardownRepo) waiting(machine string) []Frame {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Frame(nil), f.rows[machine]...)
}

func (f *fakeTeardownRepo) total() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, rows := range f.rows {
		n += len(rows)
	}
	return n
}

func newTeardownHandler(repo *fakeRunnerRepo, store TeardownRepo) *Handler {
	return newTestHandler(newFakeBus(), repo, func(c *HandlerConfig) { c.Teardowns = store })
}

// openConn is a connected runner on machine; the websocket.Conn is the runner's end, which reads what the handler sends.
func openConn(t *testing.T, machine string) (*runnerConn, *websocket.Conn) {
	t.Helper()
	served, release := make(chan *websocket.Conn, 1), make(chan struct{})
	srv := wsTestServer(t, func(_ context.Context, conn *websocket.Conn) {
		served <- conn
		<-release
	})
	t.Cleanup(func() { close(release) })
	client, _, err := websocket.Dial(t.Context(), wsURL(srv), nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.CloseNow() }) //nolint:errcheck // a close error says nothing about what the test checks
	return &runnerConn{id: "r-open", name: "r-open", machine: machine, ws: <-served}, client
}

// closedConn is a connected runner whose socket is gone, so every send to it fails.
func closedConn(t *testing.T, machine string) *runnerConn {
	t.Helper()
	srv := wsTestServer(t, func(context.Context, *websocket.Conn) {})
	client, _, err := websocket.Dial(t.Context(), wsURL(srv), nil)
	require.NoError(t, err)
	require.NoError(t, client.CloseNow())
	return &runnerConn{id: "r-gone", name: "r-gone", machine: machine, ws: client}
}

func stackDeleted(t *testing.T, h *Handler, e StackDeletedEvent) error {
	t.Helper()
	return h.handleStackDeleted(t.Context(), eventbus.Event{Payload: mustJSON(t, e)})
}

func readTeardownFrame(t *testing.T, ctx context.Context, conn *websocket.Conn) Frame {
	t.Helper()
	var f Frame
	require.NoError(t, wsjson.Read(ctx, conn, &f))
	return f
}

func TestHandler_StackDeleted_ARejectedEventSendsNothing(t *testing.T) {
	store := newFakeTeardownRepo()
	h := newTeardownHandler(newFakeRunnerRepo(), store)

	t.Run("a payload that cannot be parsed is dead-lettered", func(t *testing.T) {
		err := h.handleStackDeleted(t.Context(), eventbus.Event{Payload: []byte("{")})
		require.ErrorIs(t, err, apperrs.ErrFatal)
	})
	t.Run("an unmanaged stack's containers are the owner's and stay", func(t *testing.T) {
		require.NoError(t, stackDeleted(t, h, StackDeletedEvent{Machine: "host1", Slug: "shop", Strategy: "compose", Managed: false}))
		assert.Zero(t, store.total(), "nothing waits for a runner either")
	})
	t.Run("a stack with no machine has no runner to ask", func(t *testing.T) {
		require.NoError(t, stackDeleted(t, h, StackDeletedEvent{Slug: "shop", Strategy: "compose", Managed: true}))
		assert.Zero(t, store.total())
	})
	t.Run("a slug docker would read as a flag is dropped, not retried", func(t *testing.T) {
		require.NoError(t, stackDeleted(t, h, StackDeletedEvent{Machine: "host1", Slug: "-f", Strategy: "run", Managed: true}))
		assert.Zero(t, store.total())
	})
}

func TestHandler_StackDeleted_TheMachinesRunnerGetsOneTeardown(t *testing.T) {
	repo := newFakeRunnerRepo()
	store := newFakeTeardownRepo()
	h := newTeardownHandler(repo, store)
	srv := serveRunners(t, h)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	target, _, err := dialRunner(ctx, srv, repo.enrolled("r-1", "r-1", "host1"), "")
	require.NoError(t, err)
	defer func() { _ = target.CloseNow() }() //nolint:errcheck // a close error says nothing about what the test checks
	other, _, err := dialRunner(ctx, srv, repo.enrolled("r-2", "r-2", "host2"), "")
	require.NoError(t, err)
	defer func() { _ = other.CloseNow() }() //nolint:errcheck // a close error says nothing about what the test checks
	eventually(t, 2*time.Second, func() bool { return repo.connectedCount() == 2 })

	require.NoError(t, stackDeleted(t, h, StackDeletedEvent{Machine: "host1", Slug: "edge", Strategy: "compose", Managed: true}))

	got := readTeardownFrame(t, ctx, target)
	assert.Equal(t, Frame{Type: FrameStackTeardown, StackRoot: defaultStackRoot, StackSlug: "edge", Strategy: "compose"}, got)
	require.NoError(t, stackDeleted(t, h, StackDeletedEvent{Machine: "host2", Slug: "marker", Strategy: "compose", Managed: true}))
	assert.Equal(t, "marker", readTeardownFrame(t, ctx, other).StackSlug, "a runner on another machine hears only its own machine's teardown")
	require.NoError(t, wsjson.Write(ctx, target, Frame{Type: FrameStackTeardownResult, StackSlug: "edge", Status: BuildStatusFailed, Error: "no such project"}))
	eventually(t, 2*time.Second, func() bool { return len(store.waiting("host1")) == 0 })
	assert.Len(t, store.waiting("host2"), 1, "kept until its runner answers")
}

func TestHandler_StackDeleted_AnOfflineMachineIsTornDownWhenItsRunnerConnects(t *testing.T) {
	repo := newFakeRunnerRepo()
	store := newFakeTeardownRepo()
	deleting := newTeardownHandler(repo, store)

	require.NoError(t, stackDeleted(t, deleting, StackDeletedEvent{Machine: "host1", Slug: "edge", Strategy: "run", Managed: true}), "the delete does not wait for the runner")
	require.NoError(t, stackDeleted(t, deleting, StackDeletedEvent{Machine: "host1", Slug: "shop", Strategy: "compose", Managed: true}))
	require.Len(t, store.waiting("host1"), 2)

	// A new handler on the same store is the server after a restart.
	h := newTeardownHandler(repo, store)
	srv := serveRunners(t, h)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()

	elsewhere, _, err := dialRunner(ctx, srv, repo.enrolled("r-2", "r-2", "host2"), "")
	require.NoError(t, err)
	defer func() { _ = elsewhere.CloseNow() }() //nolint:errcheck // a close error says nothing about what the test checks
	eventually(t, 2*time.Second, func() bool { return repo.connectedCount() == 1 })
	require.Len(t, store.waiting("host1"), 2, "another machine's runner does not take them")

	conn, _, err := dialRunner(ctx, srv, repo.enrolled("r-1", "r-1", "host1"), "")
	require.NoError(t, err)
	defer func() { _ = conn.CloseNow() }() //nolint:errcheck // a close error says nothing about what the test checks

	assert.Equal(t, Frame{Type: FrameStackTeardown, StackRoot: defaultStackRoot, StackSlug: "edge", Strategy: "run", OwnContainers: []string{}}, readTeardownFrame(t, ctx, conn), "by then nobody knows what was its own")
	assert.Equal(t, Frame{Type: FrameStackTeardown, StackRoot: defaultStackRoot, StackSlug: "shop", Strategy: "compose", OwnContainers: []string{}}, readTeardownFrame(t, ctx, conn), "in the order they were deleted")
	require.Len(t, store.waiting("host1"), 2, "kept until answered")
	for _, slug := range []string{"edge", "shop"} {
		require.NoError(t, wsjson.Write(ctx, conn, Frame{Type: FrameStackTeardownResult, StackSlug: slug, Status: BuildStatusSuccess}))
	}
	eventually(t, 2*time.Second, func() bool { return len(store.waiting("host1")) == 0 })
}

func TestHandler_StackDeleted_AFailedSendIsKeptForTheNextConnect(t *testing.T) {
	repo := newFakeRunnerRepo()
	store := newFakeTeardownRepo()
	h := newTeardownHandler(repo, store)
	gone := closedConn(t, "host1")
	h.conns[gone.id] = gone

	require.NoError(t, stackDeleted(t, h, StackDeletedEvent{Machine: "host1", Slug: "edge", Strategy: "run", Managed: true}))

	assert.Equal(t, []Frame{{Type: FrameStackTeardown, StackSlug: "edge", Strategy: "run"}}, store.waiting("host1"))
}

func TestHandler_StackDeleted_AStoreErrorIsLoggedNotFatal(t *testing.T) {
	store := newFakeTeardownRepo()
	store.saveErr = errors.New("database is locked")
	h := newTeardownHandler(newFakeRunnerRepo(), store)

	require.NoError(t, stackDeleted(t, h, StackDeletedEvent{Machine: "host1", Slug: "edge", Strategy: "run", Managed: true}))
	assert.Zero(t, store.total())

	noStore := newTestHandler(newFakeBus(), newFakeRunnerRepo())
	require.NoError(t, stackDeleted(t, noStore, StackDeletedEvent{Machine: "host1", Slug: "edge", Strategy: "run", Managed: true}))
}

func TestHandler_FlushTeardowns_StopsAtTheFirstFailedSendAndKeepsThemAll(t *testing.T) {
	store := newFakeTeardownRepo()
	h := newTeardownHandler(newFakeRunnerRepo(), store)
	for _, slug := range []string{"edge", "shop"} {
		require.NoError(t, store.Save(t.Context(), "host1", Frame{Type: FrameStackTeardown, StackSlug: slug, Strategy: "run"}))
	}

	h.flushTeardowns(t.Context(), closedConn(t, "host1"))

	assert.Len(t, store.waiting("host1"), 2)
	assert.Nil(t, h.teardowns[teardownKey{"host1", "shop"}], "the second was not tried")
}

func TestClient_ExecutesStackTeardown(t *testing.T) {
	results := make(chan Frame, 1)
	srv := wsTestServer(t, func(ctx context.Context, conn *websocket.Conn) {
		_ = wsjson.Write(ctx, conn, Frame{Type: FrameStackTeardown, StackSlug: "edge", Strategy: "run"}) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		for {
			var f Frame
			if err := wsjson.Read(ctx, conn, &f); err != nil {
				return
			}
			if f.Type == FrameStackTeardownResult {
				results <- f
				return
			}
		}
	})
	exec := &fakeExecutor{}
	cancel, done := runClient(t, newTestClient(wsURL(srv), exec))
	defer func() { cancel(); assert.NoError(t, <-done) }()

	select {
	case result := <-results:
		assert.Equal(t, Frame{Type: FrameStackTeardownResult, StackSlug: "edge", Status: BuildStatusSuccess}, result)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for stack_teardown_result")
	}
	exec.mu.Lock()
	defer exec.mu.Unlock()
	assert.Equal(t, []string{"run edge"}, exec.teardowns)
}

func TestShellExecutor_Teardown_RunsTheStacksOwnCommand(t *testing.T) {
	boom := errors.New("Cannot connect to the Docker daemon")
	missing := errors.New("docker rm -f edge: Error response from daemon: No such container: edge")
	for name, tc := range map[string]struct {
		strategy string
		fail     error
		want     []string
		status   string
	}{
		"compose brings the project down":  {strategy: "compose", want: []string{"docker", "compose", "-p", "edge", "down", "--remove-orphans"}, status: BuildStatusSuccess},
		"run removes the container":        {strategy: "run", want: []string{"docker", "rm", "-f", "edge"}, status: BuildStatusSuccess},
		"no strategy is a run stack":       {strategy: "", want: []string{"docker", "rm", "-f", "edge"}, status: BuildStatusSuccess},
		"a container already gone is done": {strategy: "run", fail: missing, want: []string{"docker", "rm", "-f", "edge"}, status: BuildStatusSuccess},
		"a compose failure is reported":    {strategy: "compose", fail: boom, want: []string{"docker", "compose", "-p", "edge", "down", "--remove-orphans"}, status: BuildStatusFailed},
		"a run failure is reported":        {strategy: "run", fail: boom, want: []string{"docker", "rm", "-f", "edge"}, status: BuildStatusFailed},
	} {
		t.Run(name, func(t *testing.T) {
			var calls [][]string
			cmd := func(_ context.Context, _ string, _ func(string), name string, args ...string) error {
				if args[0] == "ps" || args[0] == "network" {
					return nil
				}
				calls = append(calls, append([]string{name}, args...))
				return tc.fail
			}
			rf := &frameRecorder{}

			newTestExecutor(cmd).Teardown(t.Context(), Frame{StackSlug: "edge", Strategy: tc.strategy}, rf.send)

			assert.Equal(t, [][]string{tc.want}, calls)
			last := rf.last()
			assert.Equal(t, FrameStackTeardownResult, last.Type)
			assert.Equal(t, "edge", last.StackSlug)
			assert.Equal(t, tc.status, last.Status)
		})
	}
}

func TestShellExecutor_Teardown_TheStacksVariablesGoWithIt(t *testing.T) {
	root := t.TempDir()
	stack := filepath.Join(root, "stacks", "edge")
	written := envMark + "KEY=value\n"
	for path, text := range map[string]string{
		"repo/.env": "SHIPPED=1\n", "repo/deploy/.env": written, "repo/old/.env": written, "template/.env": written,
		"../edge-2/repo/.env": written,
	} {
		path = filepath.Join(stack, path)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(text), 0o600))
	}
	e := newTestExecutor((&fakeCmd{}).run)

	e.Teardown(t.Context(), Frame{StackRoot: root, StackSlug: "edge", Strategy: "run"}, func(Frame) {})
	assert.FileExists(t, filepath.Join(stack, "repo/deploy/.env"), "a compose stack may have the name of a deleted single container now")

	e.Teardown(t.Context(), Frame{StackRoot: root, StackSlug: "edge", Strategy: "compose"}, func(Frame) {})
	assert.NoFileExists(t, filepath.Join(stack, "repo/deploy/.env"))
	assert.NoFileExists(t, filepath.Join(stack, "repo/old/.env"), "from before the compose file moved")
	assert.FileExists(t, filepath.Join(stack, "repo/.env"), "not Nexul's")
	assert.FileExists(t, filepath.Join(stack, "template/.env"), "its generated password may be all that opens the volume that stays")
	assert.FileExists(t, filepath.Join(root, "stacks/edge-2/repo/.env"), "another stack's")
}

// Docker has some thirty networks to give, and compose leaves one a gateway is on: without this a machine whose branch copies
// come and go could start no new stack in the end.
func TestShellExecutor_Teardown_TakesTheGatewayOffTheProjectsNetworks(t *testing.T) {
	for name, tc := range map[string]struct {
		attached string
		want     []string
	}{
		"only gateways are on it": {"edge-proxy traefik:v3\ntunnel docker.io/cloudflare/cloudflared:2026.1\n",
			[]string{"network disconnect edge_default edge-proxy", "network disconnect edge_default tunnel", "network rm edge_default"}},
		"nothing is on it":                  {"", []string{"network rm edge_default"}},
		"another stack's container uses it": {"edge-proxy traefik:v3\ncache-valkey-1 valkey/valkey:9\n", nil},
	} {
		t.Run(name, func(t *testing.T) {
			var calls []string
			cmd := func(_ context.Context, _ string, logf func(string), _ string, args ...string) error {
				line := strings.Join(args, " ")
				switch {
				case strings.HasPrefix(line, "network ls"):
					assert.Contains(t, line, "label="+composeProjectLabel+"=edge")
					logf("edge_default\n")
				case strings.HasPrefix(line, "ps -a --filter network=edge_default"):
					logf(tc.attached)
				case strings.HasPrefix(line, "network"):
					calls = append(calls, line)
				}
				return nil
			}
			rf := &frameRecorder{}

			newTestExecutor(cmd).Teardown(t.Context(), Frame{StackSlug: "edge", Strategy: "compose"}, rf.send)

			assert.Equal(t, tc.want, calls)
			assert.Equal(t, BuildStatusSuccess, rf.last().Status)
		})
	}
}

// A swap its runner was killed in leaves a second container, which runs on for good once the stack is deleted. One that does
// not say it is the stack's may be another's.
func TestShellExecutor_Teardown_RemovesWhatASwapLeftByItsLabelAndNothingElse(t *testing.T) {
	for name, tc := range map[string]struct {
		found   scripted
		claimed []string
		want    []string
		status  string
		// left is the container the answer names as left alone.
		left string
	}{
		"a stranger's container of its name stays, and is named": {
			found: scripted{out: "c1 edge\n"}, claimed: []string{}, status: BuildStatusSuccess, left: "edge",
		},
		"without a look nothing unclaimed goes, and the failure is reported": {
			found: scripted{err: errors.New("i/o timeout")}, claimed: []string{}, status: BuildStatusFailed,
		},
		"one the server claims goes without the label": {
			found: scripted{out: "c1 edge\n"}, claimed: []string{"edge"}, want: []string{"docker rm -f edge"}, status: BuildStatusSuccess,
		},
		"the new container of a swap goes, and one without a label stays": {
			found: scripted{out: "c1 edge edge\nc2 edge-next edge\nc3 edge-old\nc4 web-next web\n"}, want: []string{"docker rm -f c2", "docker rm -f edge"}, status: BuildStatusSuccess,
		},
		"the old container of a swap goes, and a stack named edge-next stays": {
			found: scripted{out: "c1 edge edge\nc2 edge-old edge\nc3 edge-next edge-next\n"}, want: []string{"docker rm -f c2", "docker rm -f edge"}, status: BuildStatusSuccess,
		},
		"a container of its name that a swap of the stack ed made stays": {
			found: scripted{out: "c1 ed ed\nc2 edge ed\n"}, status: BuildStatusSuccess, left: "edge",
		},
		"a container of its name goes when an older server claims nothing": {
			found: scripted{out: "c1 edge\n"}, want: []string{"docker rm -f edge"}, status: BuildStatusSuccess,
		},
		"without a look the stack's own container still goes, and the failure is reported": {
			found: scripted{err: errors.New("i/o timeout")}, want: []string{"docker rm -f edge"}, status: BuildStatusFailed,
		},
	} {
		t.Run(name, func(t *testing.T) {
			docker := &scriptCmd{answers: map[string][]scripted{"docker ps -a": {tc.found}}}
			rf := &frameRecorder{}
			newTestExecutor(docker.run).Teardown(t.Context(), Frame{StackSlug: "edge", Strategy: "run", OwnContainers: tc.claimed}, rf.send)
			assert.Equal(t, tc.want, docker.order("docker rm"))
			assert.Equal(t, tc.status, rf.last().Status)
			assert.Equal(t, tc.left != "", strings.HasSuffix(rf.last().Log, ": "+tc.left) && rf.last().Log != "")
		})
	}
}

// A deleted stack's deploys end before its teardown goes out, wherever they are; other deploys stay, one of a new stack
// that reuses the name included.
func TestHandler_StackDeleted_ItsDeploysEndBeforeItsTeardownIsSent(t *testing.T) {
	bus := newFakeBus()
	envs := &goneStacks{gone: map[string]bool{"d-running": true, "d-queued": true}}
	h := newTestHandler(bus, newFakeRunnerRepo(), func(c *HandlerConfig) { c.Teardowns, c.Envs = newFakeTeardownRepo(), envs })
	idle, _ := openConn(t, "prod")
	idle.id = "r-idle"
	idle.managers = nil
	h.conns[idle.id] = idle
	c, peer := openConn(t, "prod")
	c.id = "r-running"
	h.conns[c.id] = c
	deployOf := func(id, slug, machine string) DeployRequestedEvent {
		return DeployRequestedEvent{ID: id, Kind: RequestDeploy, Service: slug, Image: "acme/api:1", StackSlug: slug, Target: machine}
	}
	running := deployOf("d-running", "api", "prod")
	c.setJob(&running, time.Now())
	h.pending = []DeployRequestedEvent{deployOf("d-queued", "api", "prod"), deployOf("d-new-stack", "api", "prod"), deployOf("d-elsewhere", "api", "staging"), deployOf("d-other", "web", "prod")}

	require.NoError(t, h.handleStackDeleted(t.Context(), eventbus.Event{Payload: mustJSON(t, StackDeletedEvent{Machine: "prod", Slug: "api", Strategy: "run", Managed: true})}))

	assert.Equal(t, Frame{Type: FrameCancel, ID: "d-running"}, *readFrame(t, peer, 2*time.Second))
	assert.Equal(t, FrameStackTeardown, readFrame(t, peer, 2*time.Second).Type, "to the runner still stopping the deploy, not the idle one")
	assert.ElementsMatch(t, []DeployStatusChangedEvent{
		{ID: "d-running", Status: DeployStatusFailed, Error: DeployErrorCancelled}, {ID: "d-queued", Status: DeployStatusFailed, Error: DeployErrorCancelled, OldServes: true},
	}, statusEvents(t, bus))
	var left []string
	for _, q := range h.Queue() {
		left = append(left, q.ID)
	}
	assert.Equal(t, []string{"d-new-stack", "d-elsewhere", "d-other"}, left)
}

// goneStacks answers not found for the deploys whose stack was deleted.
type goneStacks struct{ gone map[string]bool }

func (g *goneStacks) ResolveEnv(_ context.Context, deployID string) (map[string]string, error) {
	if g.gone[deployID] {
		return nil, apperrs.ErrNotFound
	}
	return map[string]string{}, nil
}

func TestHandler_Request_OfADeletedStackEndsAtOnce(t *testing.T) {
	bus := newFakeBus()
	h := newTestHandler(bus, newFakeRunnerRepo(), func(c *HandlerConfig) { c.Envs = &goneStacks{gone: map[string]bool{"d-1": true}} })
	require.NoError(t, h.handleRequest(t.Context(), eventbus.Event{Payload: mustJSON(t, DeployRequestedEvent{ID: "d-1", Kind: RequestDeploy, Service: "api", Image: "acme/api:1"})}))
	assert.Empty(t, h.Queue())
	got := statusEvents(t, bus)
	require.Len(t, got, 1)
	assert.Contains(t, got[0].Error, "the stack was deleted")
}

// orderExecutor writes down when each piece of work returns; a build returns once let go.
type orderExecutor struct {
	fakeExecutor
	letGo map[string]chan struct{}
	done  chan string
}

func (e *orderExecutor) Build(_ context.Context, req DeployRequestedEvent, _ func(Frame)) {
	<-e.letGo[req.ID]
	e.done <- req.ID
}

func (e *orderExecutor) Teardown(context.Context, Frame, func(Frame)) {
	e.done <- "teardown"
}

func TestClient_StackTeardown_WaitsForTheStacksOwnJobAndHoldsUpTheNext(t *testing.T) {
	exec := &orderExecutor{letGo: map[string]chan struct{}{"d-api": make(chan struct{}), "d-web": make(chan struct{}), "d-next": make(chan struct{})}, done: make(chan string, 4)}
	c := NewClient(ClientConfig{Executor: exec, Logger: testLogger()})
	build := func(id, slug string) {
		c.startJob(t.Context(), nil, Frame{Type: FrameAssignBuild, ID: id, StackSlug: slug})
	}
	teardown := func(slug string) { c.startTeardown(t.Context(), nil, Frame{Type: FrameStackTeardown, StackSlug: slug}) }

	build("d-api", "api")
	c.cancelJob("d-api")
	teardown("api")
	close(exec.letGo["d-api"])
	assert.Equal(t, "d-api", <-exec.done, "a container it starts last still goes with the teardown")
	assert.Equal(t, "teardown", <-exec.done)

	build("d-web", "web")
	teardown("api")
	assert.Equal(t, "teardown", <-exec.done, "another stack's build does not hold it up")
	close(exec.letGo["d-next"])
	build("d-next", "api")
	close(exec.letGo["d-web"])
	assert.Equal(t, "d-web", <-exec.done, "the next job starts after both")
	assert.Equal(t, "d-next", <-exec.done)
}

// heldSlug is a handler on a clock the test moves, with connected runners on host1 and one deploy of the slug "api" queued
// after its teardown was handed out.
type heldSlug struct {
	*Handler
	now   time.Time
	store *fakeTeardownRepo
	conns map[string]*runnerConn
	peers map[string]*websocket.Conn
}

func newHeldSlug(t *testing.T, store *fakeTeardownRepo, runners ...string) *heldSlug {
	t.Helper()
	s := &heldSlug{now: time.Now(), store: store, conns: map[string]*runnerConn{}, peers: map[string]*websocket.Conn{}}
	s.Handler = newTestHandler(newFakeBus(), newFakeRunnerRepo(), func(c *HandlerConfig) {
		c.Teardowns = store
		c.Now = func() time.Time { return s.now }
	})
	for _, id := range runners {
		s.connect(t, id)
	}
	return s
}

// connect gives the runner id a new connection, as a runner that comes back has, and sends it what is kept for it.
func (s *heldSlug) connect(t *testing.T, id string) {
	t.Helper()
	c, peer := openConn(t, "host1")
	c.id, c.name = id, id
	s.conns[id], s.peers[id] = c, peer
	s.mu.Lock()
	s.Handler.conns[id] = c
	s.mu.Unlock()
	s.flushTeardowns(t.Context(), c)
}

func (s *heldSlug) disconnect(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.Handler.conns, id)
}

func (s *heldSlug) deleteStack(t *testing.T) {
	t.Helper()
	require.NoError(t, stackDeleted(t, s.Handler, StackDeletedEvent{Machine: "host1", Slug: "api", Strategy: "run", Managed: true}))
}

func (s *heldSlug) answer(t *testing.T, id string) {
	t.Helper()
	require.NoError(t, s.dispatchFrame(t.Context(), s.conns[id], Frame{Type: FrameStackTeardownResult, StackSlug: "api", Status: BuildStatusSuccess}))
}

// mayDeploy reports whether the runner is offered a deploy of the slug; it takes none.
func (s *heldSlug) mayDeploy(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.holds(s.conns[id], DeployRequestedEvent{ID: "d-new", StackSlug: "api"})
}

func TestHandler_StackDeleted_ItsNameWaitsForTheRunnerThatHasTheTeardown(t *testing.T) {
	// The one runner connected when the stack is deleted has the teardown; the other joins after.
	start := func(t *testing.T) *heldSlug {
		s := newHeldSlug(t, newFakeTeardownRepo(), "r-1")
		s.deleteStack(t)
		s.connect(t, "r-2")
		require.True(t, s.mayDeploy("r-1"), "it starts nothing before its teardown is done")
		require.False(t, s.mayDeploy("r-2"))
		return s
	}
	t.Run("until it answers", func(t *testing.T) {
		s := start(t)
		s.answer(t, "r-1")
		assert.True(t, s.mayDeploy("r-2"))
		assert.Zero(t, s.store.total())
	})
	t.Run("another stack's deploy does not wait", func(t *testing.T) {
		s := start(t)
		assert.False(t, s.holds(s.conns["r-2"], DeployRequestedEvent{ID: "d-web", StackSlug: "web"}))
	})
	t.Run("a lost answer holds nothing for good", func(t *testing.T) {
		s := start(t)
		s.now = s.now.Add(teardownHold)
		assert.True(t, s.mayDeploy("r-2"))
	})
	t.Run("while it is away, and it is asked again when it is back", func(t *testing.T) {
		s := start(t)
		s.disconnect("r-1")
		assert.False(t, s.mayDeploy("r-2"), "it goes on without a connection")
		s.connect(t, "r-1")
		assert.Equal(t, "api", readTeardownFrame(t, t.Context(), s.peers["r-1"]).StackSlug)
		assert.True(t, s.mayDeploy("r-1"))
		assert.False(t, s.mayDeploy("r-2"))
		s.answer(t, "r-1")
		assert.True(t, s.mayDeploy("r-2"))
	})
	t.Run("through both of two teardowns", func(t *testing.T) {
		s := start(t)
		s.deleteStack(t)
		s.answer(t, "r-1")
		assert.False(t, s.mayDeploy("r-2"), "the second is not done")
		s.answer(t, "r-1")
		assert.True(t, s.mayDeploy("r-2"))
	})
	t.Run("and one the other runner gets meanwhile lets go of neither", func(t *testing.T) {
		s := start(t)
		s.disconnect("r-1")
		s.deleteStack(t)
		s.answer(t, "r-2")
		assert.False(t, s.mayDeploy("r-2"), "the first runner may still be at its own")
		s.now = s.now.Add(teardownHold)
		assert.True(t, s.mayDeploy("r-2"))
	})
	t.Run("a deploy that reuses the name ends the asking", func(t *testing.T) {
		s := start(t)
		s.pending = []DeployRequestedEvent{{ID: "d-new", Kind: RequestDeploy, Service: "api", Image: "acme/api:1", StackSlug: "api", Target: "host1"}}
		s.dispatchPending(t.Context(), s.conns["r-2"])
		require.Len(t, s.Queue(), 1, "not to the other runner")
		s.dispatchPending(t.Context(), s.conns["r-1"])
		require.Empty(t, s.Queue())
		assert.Zero(t, s.store.total(), "sent again, it would remove the new stack's container")
	})
	t.Run("a name that cannot be cleared is not deployed yet", func(t *testing.T) {
		s := start(t)
		s.store.deleteErr = errors.New("database is locked")
		s.pending = []DeployRequestedEvent{{ID: "d-new", Kind: RequestDeploy, Service: "api", Image: "acme/api:1", StackSlug: "api", Target: "host1"}}
		s.dispatchPending(t.Context(), s.conns["r-1"])
		assert.Len(t, s.Queue(), 1)
	})
}

// A deleted stack's last deploy may still run when a new stack of its name asks for one: two runners at once on one container
// name leave whichever ends last, the deleted stack's included.
func TestHandler_ANameInWorkWaitsForThatDeploy(t *testing.T) {
	s := newHeldSlug(t, newFakeTeardownRepo(), "r-1", "r-2")
	for name, tt := range map[string]struct {
		job  DeployRequestedEvent
		want bool
	}{
		"another deploy of the name":       {DeployRequestedEvent{ID: "d-old", StackSlug: "api"}, false},
		"the very deploy, sent again":      {DeployRequestedEvent{ID: "d-new", StackSlug: "api"}, true},
		"a deploy of a stack beside it":    {DeployRequestedEvent{ID: "d-web", StackSlug: "web"}, true},
		"a job that is on no stack's name": {DeployRequestedEvent{ID: "d-pull"}, true},
	} {
		s.conns["r-1"].setJob(&tt.job, s.now)
		assert.Equal(t, tt.want, s.mayDeploy("r-2"), name)
	}
	s.conns["r-1"].setJob(&DeployRequestedEvent{ID: "d-old", StackSlug: "api"}, s.now)
	elsewhere, _ := openConn(t, "host2")
	assert.False(t, s.holds(elsewhere, DeployRequestedEvent{ID: "d-new", StackSlug: "api"}), "on another machine the name is free")
	assert.False(t, s.holds(s.conns["r-2"], DeployRequestedEvent{ID: "d-new"}), "a deploy with no name waits for none")
}

func TestHandler_StackDeleted_ItsNameWaitsAcrossAServerRestart(t *testing.T) {
	store := newFakeTeardownRepo()
	store.savedAt = time.Now()
	require.NoError(t, store.Save(t.Context(), "host1", Frame{Type: FrameStackTeardown, StackSlug: "api", Strategy: "run"}))
	s := newHeldSlug(t, store, "r-2", "r-1")

	for _, id := range []string{"r-1", "r-2"} {
		assert.False(t, s.mayDeploy(id), "the last server may have sent it to either")
	}
	assert.Equal(t, "api", readTeardownFrame(t, t.Context(), s.peers["r-2"]).StackSlug, "it is sent at once")
	s.answer(t, "r-2")
	assert.False(t, s.mayDeploy("r-2"), "that says nothing of the other runner")
	s.now = store.savedAt.Add(teardownHold)
	assert.True(t, s.mayDeploy("r-1"))
	assert.True(t, s.mayDeploy("r-2"))
}

func TestHandler_StackDeleted_ATeardownNoRunnerWasSentHoldsNothing(t *testing.T) {
	store := newFakeTeardownRepo()
	store.savedAt = time.Now()
	s := newHeldSlug(t, store)
	s.deleteStack(t)
	s.connect(t, "r-1")
	assert.Equal(t, "api", readTeardownFrame(t, t.Context(), s.peers["r-1"]).StackSlug)
	assert.True(t, s.mayDeploy("r-1"))
}

// namedStacks also answers which stack has the name now.
type namedStacks struct {
	goneStacks
	holder *NameHolder
	err    error
}

func (n *namedStacks) NameHolder(context.Context, string, string) (*NameHolder, error) {
	return n.holder, n.err
}

func TestHandler_StackDeleted_WhatHasTheNameNowDecidesWhetherItsContainersGo(t *testing.T) {
	compose, run := &NameHolder{Strategy: "compose", Deployed: true}, &NameHolder{Strategy: "run", Deployed: true}
	for name, tt := range map[string]struct {
		holder    *NameHolder
		deploying string // the kind of the new stack whose deploy the runner has
		oldRunner bool
		sent      bool
		kept      int
	}{
		"nobody has it":                                               {sent: true, kept: 1},
		"a new stack that has not deployed yet":                       {holder: &NameHolder{Strategy: "run"}, sent: true, kept: 1},
		"a new stack of the same kind, whose deploy replaced them":    {holder: run},
		"one whose deploy ended a moment ago and is not recorded yet": {holder: &NameHolder{Strategy: "run", LastDeploy: "d-ended"}},
		"a new stack of another kind, whose deploy left them":         {holder: compose, sent: true, kept: 1},
		"one of another kind with a container of just that name":      {holder: &NameHolder{Strategy: "compose", Deployed: true, Containers: []string{"api"}}},
		"a new stack of the same kind that is deploying":              {deploying: "run"},
		"a new stack of another kind that is deploying":               {deploying: "compose", sent: true, kept: 1},
		"the same, on a runner that would stop the deploy: it waits":  {deploying: "compose", oldRunner: true, kept: 1},
	} {
		t.Run(name, func(t *testing.T) {
			s := newHeldSlug(t, newFakeTeardownRepo(), "r-1")
			s.cfg.Envs = &namedStacks{holder: tt.holder}
			s.ended["d-ended"] = s.now
			c := s.conns["r-1"]
			c.answersCancel = !tt.oldRunner
			if tt.deploying != "" {
				c.setJob(&DeployRequestedEvent{ID: "d-new", StackSlug: "api", Target: "host1", Strategy: tt.deploying}, s.now)
			}
			s.deleteStack(t)
			require.NoError(t, s.sendFrame(t.Context(), c, Frame{Type: FrameStackTeardown, StackSlug: "marker"}))

			first := readTeardownFrame(t, t.Context(), s.peers["r-1"])
			assert.Equal(t, tt.sent, first.StackSlug == "api" && first.Strategy == "run", "%+v", first)
			assert.Equal(t, tt.kept, s.store.total())
			assert.Equal(t, tt.deploying != "", c.jobSnapshot() != nil, "the new stack's deploy goes on")
			if tt.oldRunner {
				c.clearJob("d-new")
				s.connect(t, "r-1")
				assert.Equal(t, "api", readTeardownFrame(t, t.Context(), s.peers["r-1"]).StackSlug, "it gets the teardown when it comes back")
			}
		})
	}
}

func TestHandler_StackDeleted_WhenItCannotTellWhoHasTheNameItTriesAgain(t *testing.T) {
	s := newHeldSlug(t, newFakeTeardownRepo(), "r-1")
	e := StackDeletedEvent{Machine: "host1", Slug: "api", Strategy: "run", Managed: true}
	s.cfg.Envs = &namedStacks{err: errors.New("database is locked")}
	require.Error(t, stackDeleted(t, s.Handler, e))

	s.cfg.Envs = &fakeEnvLookup{err: errors.New("database is locked")}
	job := &DeployRequestedEvent{ID: "d-1", StackSlug: "api", Target: "host1", Strategy: "run"}
	s.conns["r-1"].setJob(job, s.now)
	require.Error(t, stackDeleted(t, s.Handler, e))
	assert.True(t, s.conns["r-1"].wants("d-1"), "a repeat would cancel it twice, which ends it at once")

	assert.Zero(t, s.store.total())
	assert.Empty(t, s.deleting, "nobody waits for the next try")
}

func TestHandler_ADeployForgetsOnlyTheTeardownItMakesNeedless(t *testing.T) {
	for strategy, kept := range map[string]int{"run": 0, "compose": 1} {
		store := newFakeTeardownRepo()
		require.NoError(t, store.Save(t.Context(), "host1", Frame{Type: FrameStackTeardown, StackSlug: "api", Strategy: "run"}))
		h := newTeardownHandler(newFakeRunnerRepo(), store)
		require.NoError(t, h.dropReplaced(t.Context(), "host1", DeployRequestedEvent{StackSlug: "api", Strategy: strategy}))
		assert.Equal(t, kept, store.total(), strategy)
	}
}

func TestHandler_ADeployThatWaitsForItsNameSaysSoOnce(t *testing.T) {
	s := newHeldSlug(t, newFakeTeardownRepo(), "r-1")
	s.deleteStack(t)
	s.disconnect("r-1")
	s.connect(t, "r-2")
	s.pending = []DeployRequestedEvent{
		{ID: "d-new", Kind: RequestDeploy, Service: "api", Image: "acme/api:1", StackSlug: "api", Target: "host1"},
		{ID: "d-far", Kind: RequestDeploy, Service: "api", Image: "acme/api:1", StackSlug: "api", Target: "host2"},
	}
	for range 3 {
		s.dispatchPending(t.Context(), s.conns["r-2"])
	}
	logs := s.bus.(*fakeBus).topicEvents(TopicDeployLog)
	require.Len(t, logs, 1)
	line := decodeEvent[DeployLogEvent](t, logs[0])
	assert.Equal(t, "d-new", line.ID)
	assert.Contains(t, line.Log, "the deleted stack of this name")
}

func TestClient_StackTeardown_OfAnotherKindWaitsForTheNewStacksDeploy(t *testing.T) {
	exec := &orderExecutor{letGo: map[string]chan struct{}{"d-new": make(chan struct{})}, done: make(chan string, 2)}
	c := NewClient(ClientConfig{Executor: exec, Logger: testLogger()})
	c.startJob(t.Context(), nil, Frame{Type: FrameAssignBuild, ID: "d-new", StackSlug: "api", Strategy: "compose"})
	c.startTeardown(t.Context(), nil, Frame{Type: FrameStackTeardown, StackSlug: "api", Strategy: "run"})
	c.mu.Lock()
	assert.False(t, c.job.wasEnded(), "the new stack's deploy goes on")
	c.mu.Unlock()
	close(exec.letGo["d-new"])
	assert.Equal(t, "d-new", <-exec.done)
	assert.Equal(t, "teardown", <-exec.done)
}

func TestShellExecutor_Teardown_ANewStackOfTheOtherKindKeepsItsSecretCheckRecord(t *testing.T) {
	for _, strategy := range []string{"compose", "run"} {
		for _, newStackRuns := range []bool{true, false} {
			prints := NewFingerprints(t.TempDir())
			require.NoError(t, prints.save("api", stackFingerprints{}))
			docker := func(_ context.Context, _ string, logf func(string), _ string, args ...string) error {
				line := strings.Join(args, " ")
				if strategy == "compose" && strings.HasPrefix(line, "inspect") && !newStackRuns {
					return errors.New("No such container: api")
				}
				if strategy == "run" && strings.HasPrefix(line, "ps") && strings.HasSuffix(line, "project=api") && newStackRuns {
					logf("3f2a\n")
				}
				return nil
			}
			NewShellExecutor(docker, ExecutorConfig{Fingerprints: prints}, testLogger()).Teardown(t.Context(), Frame{StackSlug: "api", Strategy: strategy}, func(Frame) {})
			left, err := prints.slugs()
			require.NoError(t, err)
			assert.Equal(t, newStackRuns, len(left) == 1, "a %s stack goes, a new stack runs: %v", strategy, newStackRuns)
		}
	}
}
