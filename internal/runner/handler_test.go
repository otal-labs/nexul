package runner

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/release"
	"github.com/otal-labs/nexul/internal/platform/secretref"
)

func newTestHandler(bus Bus, repo Repo, opts ...func(*HandlerConfig)) *Handler {
	cfg := HandlerConfig{
		Bus:    bus,
		Repo:   repo,
		Logger: testLogger(),
		// Long enough that a test runner which never beats is not dropped while a loaded machine runs the suite.
		HeartbeatInterval: time.Second,
		MissedHeartbeats:  3,
		WriteTimeout:      time.Second,
	}
	if f, ok := repo.(*fakeRunnerRepo); ok {
		cfg.Machines = f.machines
	}
	for _, o := range opts {
		o(&cfg)
	}
	return NewHandler(cfg)
}

// serveRunners serves h until the test ends, then waits for every request's handler to return: Close does not wait for a
// hijacked websocket, and a handler outliving its test races the next test's writes to process-wide values.
func serveRunners(t *testing.T, h http.Handler) *httptest.Server {
	t.Helper()
	var inFlight sync.WaitGroup
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inFlight.Add(1)
		defer inFlight.Done()
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(func() {
		srv.Close()
		inFlight.Wait()
	})
	return srv
}

func newTestConn() *runnerConn {
	c := &runnerConn{id: "r-1"}
	c.touchHeartbeat()
	return c
}

func decodeEvent[T any](t *testing.T, ev eventbus.Event) T {
	t.Helper()
	var out T
	require.NoError(t, json.Unmarshal(ev.Payload, &out))
	return out
}

func TestHandler_dispatchFrame(t *testing.T) {
	tests := []struct {
		name      string
		frame     Frame
		wantTopic string
	}{
		{name: "heartbeat", frame: Frame{Type: FrameHeartbeat, TS: 1700000000}, wantTopic: TopicRunnerHeartbeat},
		{name: "first build_progress is started", frame: Frame{Type: FrameBuildProgress, ID: "b1", Step: 1, Total: 2}, wantTopic: TopicDeployBuildStarted},
		{name: "later build_progress", frame: Frame{Type: FrameBuildProgress, ID: "b1", Step: 2, Total: 2}, wantTopic: TopicDeployBuildProgress},
		{name: "build_result", frame: Frame{Type: FrameBuildResult, ID: "b1", Status: BuildStatusFailed, Error: "boom"}, wantTopic: TopicDeployBuildCompleted},
		{name: "deploy_progress", frame: Frame{Type: FrameDeployProgress, ID: "d1", Phase: DeployPhasePulling}, wantTopic: TopicDeployDeployProgress},
		{name: "deploy_log", frame: Frame{Type: FrameDeployLog, ID: "d1", Phase: LogPhaseBuild, Log: "Step 1/4", TS: 1695379028112}, wantTopic: TopicDeployLog},
		{name: "deploy_result", frame: Frame{Type: FrameDeployResult, ID: "d1", Status: DeployStatusFailed, Error: "oom"}, wantTopic: TopicDeployStatusChanged},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bus := newFakeBus()
			repo := newFakeRunnerRepo()
			h := newTestHandler(bus, repo)
			require.NoError(t, repo.Create(context.Background(), &Runner{ID: "r-1"}))

			require.NoError(t, h.dispatchFrame(context.Background(), newTestConn(), tt.frame))
			assert.Len(t, bus.topicEvents(tt.wantTopic), 1)
		})
	}
}

func TestHandler_dispatchFrame_Payloads(t *testing.T) {
	t.Run("build_progress step 1 carries started payload", func(t *testing.T) {
		bus := newFakeBus()
		h := newTestHandler(bus, newFakeRunnerRepo())
		f := Frame{Type: FrameBuildProgress, ID: "b1", Step: 1, Total: 3, Log: "go"}

		require.NoError(t, h.dispatchFrame(context.Background(), newTestConn(), f))
		evs := bus.topicEvents(TopicDeployBuildStarted)
		require.Len(t, evs, 1)
		got := decodeEvent[BuildStartedEvent](t, evs[0])
		assert.Equal(t, "b1", got.ID)
		assert.Equal(t, 3, got.Total)
		assert.Equal(t, "go", got.Log)
	})

	t.Run("build_result carries status and artifacts", func(t *testing.T) {
		bus := newFakeBus()
		h := newTestHandler(bus, newFakeRunnerRepo())
		f := Frame{Type: FrameBuildResult, ID: "b1", Status: BuildStatusSuccess, Artifacts: []string{"bin/api"}}

		require.NoError(t, h.dispatchFrame(context.Background(), newTestConn(), f))
		evs := bus.topicEvents(TopicDeployBuildCompleted)
		require.Len(t, evs, 1)
		got := decodeEvent[BuildCompletedEvent](t, evs[0])
		assert.Equal(t, BuildStatusSuccess, got.Status)
		assert.Equal(t, []string{"bin/api"}, got.Artifacts)
	})

	t.Run("deploy_log carries phase, lines and millisecond timestamp", func(t *testing.T) {
		bus := newFakeBus()
		h := newTestHandler(bus, newFakeRunnerRepo())
		f := Frame{Type: FrameDeployLog, ID: "d1", Phase: LogPhaseCheckout, Log: "clone org/app@main\nCloning into '/data/repo'...\n", TS: 1695379028112}

		require.NoError(t, h.dispatchFrame(context.Background(), newTestConn(), f))
		evs := bus.topicEvents(TopicDeployLog)
		require.Len(t, evs, 1)
		got := decodeEvent[DeployLogEvent](t, evs[0])
		assert.Equal(t, DeployLogEvent{ID: "d1", Phase: "checkout", Log: "clone org/app@main\nCloning into '/data/repo'...\n", TS: 1695379028112}, got)
		assert.JSONEq(t, `{"id":"d1","phase":"checkout","log":"clone org/app@main\nCloning into '/data/repo'...\n","ts":1695379028112}`, string(evs[0].Payload))
	})

	t.Run("deploy_result carries status, address and commit", func(t *testing.T) {
		bus := newFakeBus()
		h := newTestHandler(bus, newFakeRunnerRepo())
		f := Frame{Type: FrameDeployResult, ID: "d1", Status: DeployStatusHealthy, Address: "172.18.0.4", Commit: "9f2c1ab"}

		require.NoError(t, h.dispatchFrame(context.Background(), newTestConn(), f))
		evs := bus.topicEvents(TopicDeployStatusChanged)
		require.Len(t, evs, 1)
		got := decodeEvent[DeployStatusChangedEvent](t, evs[0])
		assert.Equal(t, DeployStatusHealthy, got.Status)
		assert.Equal(t, "172.18.0.4", got.Address)
		assert.Equal(t, "9f2c1ab", got.Commit)
	})
}

func TestHandler_dispatchFrame_HeartbeatUpdatesRepo(t *testing.T) {
	bus := newFakeBus()
	repo := newFakeRunnerRepo()
	require.NoError(t, repo.Create(context.Background(), &Runner{ID: "r-1"}))
	h := newTestHandler(bus, repo)

	f := Frame{Type: FrameHeartbeat, TS: 1700000000}
	require.NoError(t, h.dispatchFrame(context.Background(), newTestConn(), f))
	repo.mu.Lock()
	hb := repo.heartbeats
	repo.mu.Unlock()
	assert.Equal(t, 1, hb)
	evs := bus.topicEvents(TopicRunnerHeartbeat)
	require.Len(t, evs, 1)
	got := decodeEvent[RunnerHeartbeatEvent](t, evs[0])
	assert.Equal(t, "r-1", got.RunnerID)
	assert.Equal(t, int64(1700000000), got.TS)
}

func TestHandler_dispatchFrame_BusFailure(t *testing.T) {
	bus := newFakeBus()
	bus.publishErr = assert.AnError
	h := newTestHandler(bus, newFakeRunnerRepo())

	err := h.dispatchFrame(context.Background(), newTestConn(), Frame{Type: FrameBuildResult, ID: "b1", Status: BuildStatusSuccess})
	require.Error(t, err)
}

func TestHandler_handleRequest(t *testing.T) {
	t.Run("queues when no runner is connected", func(t *testing.T) {
		bus := newFakeBus()
		h := newTestHandler(bus, newFakeRunnerRepo())

		req := DeployRequestedEvent{ID: "b1", Kind: RequestBuild, Repo: "org/app", Ref: "main"}
		require.NoError(t, h.handleRequest(context.Background(), eventbus.Event{Payload: mustJSON(t, req)}))
		require.Len(t, h.pending, 1)
		assert.Equal(t, "b1", h.pending[0].ID)
	})

	t.Run("malformed payload is fatal", func(t *testing.T) {
		bus := newFakeBus()
		h := newTestHandler(bus, newFakeRunnerRepo())

		err := h.handleRequest(context.Background(), eventbus.Event{Payload: []byte("{")})
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrFatal))
	})

	t.Run("unknown kind is fatal", func(t *testing.T) {
		bus := newFakeBus()
		h := newTestHandler(bus, newFakeRunnerRepo())

		req := DeployRequestedEvent{ID: "b1", Kind: "wat"}
		err := h.handleRequest(context.Background(), eventbus.Event{Payload: mustJSON(t, req)})
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrFatal))
	})

	t.Run("target with no matching runner queues instead of dispatching to a mismatched one", func(t *testing.T) {
		bus := newFakeBus()
		h := newTestHandler(bus, newFakeRunnerRepo())
		qa := &runnerConn{id: "r-qa", name: "qa"}
		h.mu.Lock()
		h.conns["r-qa"] = qa
		h.mu.Unlock()

		req := DeployRequestedEvent{ID: "d1", Kind: RequestDeploy, Service: "api", Target: "prod"}
		require.NoError(t, h.handleRequest(context.Background(), eventbus.Event{Payload: mustJSON(t, req)}))
		require.Len(t, h.Queue(), 1)
		assert.Equal(t, "prod", h.Queue()[0].Target)
		assert.Nil(t, qa.jobSnapshot())
	})
}

// A targeted job fits only a runner whose machine matches; an empty target fits any idle runner.
func TestHandler_idleConnected_TargetRouting(t *testing.T) {
	tests := []struct {
		name   string
		target string
		want   string // runner id expected back, "" for nil
	}{
		{"target matches the only fitting idle runner", "prod", "r-prod"},
		{"target with no fitting runner returns nil", "prod", ""},
		{"empty target fits any idle runner", "", "r-qa"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newTestHandler(newFakeBus(), newFakeRunnerRepo())
			qa := &runnerConn{id: "r-qa", name: "qa", machine: "qa"}
			h.mu.Lock()
			h.conns["r-qa"] = qa
			h.mu.Unlock()
			if tt.want == "r-prod" {
				prod := &runnerConn{id: "r-prod", name: "prod", machine: "prod"}
				h.mu.Lock()
				h.conns["r-prod"] = prod
				h.mu.Unlock()
			}

			got := h.idleConnected(DeployRequestedEvent{Target: tt.target})
			if tt.want == "" {
				assert.Nil(t, got)
				return
			}
			require.NotNil(t, got)
			assert.Equal(t, tt.want, got.id)
		})
	}
}

// taken is what a dispatch for c alone would send next.
func taken(t *testing.T, h *Handler, c *runnerConn) (DeployRequestedEvent, map[string]string, bool) {
	t.Helper()
	h.conns[c.id] = c
	req, env, ok := h.nextFitting(t.Context(), c, map[string]bool{})
	h.prepared(c, req)
	return req, env, ok
}

// A runner skips jobs targeted at someone else's machine and takes the first it fits.
func TestHandler_nextFitting_SkipsToFirstMatchingJob(t *testing.T) {
	h := newTestHandler(newFakeBus(), newFakeRunnerRepo())
	prodJob := DeployRequestedEvent{ID: "d-prod", Kind: RequestDeploy, Target: "prod"}
	anyJob := DeployRequestedEvent{ID: "d-any", Kind: RequestDeploy}
	h.pending = []DeployRequestedEvent{prodJob, anyJob}
	qa := &runnerConn{id: "r-qa", name: "qa", machine: "qa"}

	got, _, ok := taken(t, h, qa)
	require.True(t, ok)
	assert.Equal(t, "d-any", got.ID)
}

// Two runners can share one machine (a pool); a job targeted at that machine goes to whichever is idle, and a
// runner on a different machine never takes it even if it's idle too (issue 05).
func TestHandler_idleConnected_PoolsByMachine(t *testing.T) {
	h := newTestHandler(newFakeBus(), newFakeRunnerRepo())
	busy := &runnerConn{id: "r-1", machine: "prod"}
	busy.setJob(&DeployRequestedEvent{ID: "running"}, time.Time{})
	idleSameMachine := &runnerConn{id: "r-2", machine: "prod"}
	idleOtherMachine := &runnerConn{id: "r-3", machine: "staging"}
	h.mu.Lock()
	h.conns["r-1"] = busy
	h.conns["r-2"] = idleSameMachine
	h.conns["r-3"] = idleOtherMachine
	h.mu.Unlock()

	got := h.idleConnected(DeployRequestedEvent{Target: "prod"})
	require.NotNil(t, got)
	assert.Equal(t, "r-2", got.id)
}

// A deploy that holds references goes only to a runner that reported the manager ready; one without references goes to
// either, and a deploy whose only ready runner is away waits for it instead of landing on the other.
func TestHandler_Dispatch_ReferencesReachOnlyAReadyRunner(t *testing.T) {
	ready := []ManagerState{{Manager: "op", State: ManagerReady}}
	rejected := []ManagerState{{Manager: "op", State: ManagerTokenRejected}}
	withRefs := DeployRequestedEvent{ID: "d1", Kind: RequestDeploy, Service: "api", Target: "prod"}
	refEnv := &fakeEnvLookup{values: map[string]map[string]string{"d1": {"DB_PASSWORD": "op://vault/item/password"}}}
	withEnvs := func(c *HandlerConfig) { c.Envs = refEnv }

	t.Run("a deploy with references skips the runner that is not ready", func(t *testing.T) {
		h := newTestHandler(newFakeBus(), newFakeRunnerRepo())
		req := withRefs
		req.SecretManagers = []string{"op"}
		h.conns["r-bad"] = &runnerConn{id: "r-bad", machine: "prod", managers: rejected}
		h.conns["r-none"] = &runnerConn{id: "r-none", machine: "prod"}
		h.conns["r-ok"] = &runnerConn{id: "r-ok", machine: "prod", managers: ready}
		for range 10 {
			got := h.idleConnected(req)
			require.NotNil(t, got)
			assert.Equal(t, "r-ok", got.id)
		}
	})

	t.Run("a deploy without references fits every runner of the machine", func(t *testing.T) {
		bad := &runnerConn{id: "r-bad", machine: "prod", managers: rejected}
		assert.True(t, DeployRequestedEvent{Target: "prod"}.fits(bad))
	})

	t.Run("a deploy waits for the ready runner when only the other one is connected", func(t *testing.T) {
		h := newTestHandler(newFakeBus(), newFakeRunnerRepo(), withEnvs)
		bad := &runnerConn{id: "r-bad", machine: "prod", managers: rejected}
		h.conns["r-bad"] = bad
		require.NoError(t, h.handleRequest(t.Context(), eventbus.Event{Payload: mustJSON(t, withRefs)}))
		require.Len(t, h.Queue(), 1)
		assert.Nil(t, bad.jobSnapshot())

		_, _, ok := taken(t, h, bad)
		assert.False(t, ok, "a runner that is not ready never takes it from the queue")
		_, _, ok = taken(t, h, &runnerConn{id: "r-ok", machine: "prod", managers: ready})
		assert.True(t, ok)
	})

	// The request carries no managers: the stack's env gained its reference after the deploy was requested.
	t.Run("a queued deploy whose env gained a reference meanwhile goes only to a ready runner", func(t *testing.T) {
		envs := &fakeEnvLookup{values: map[string]map[string]string{"d1": {"PORT": "8080"}}}
		h := newTestHandler(newFakeBus(), newFakeRunnerRepo(), func(c *HandlerConfig) { c.Envs = envs })
		busy := &runnerConn{id: "r-busy", machine: "prod", managers: ready}
		busy.setJob(&DeployRequestedEvent{ID: "running"}, time.Time{})
		h.conns["r-busy"] = busy
		require.NoError(t, h.handleRequest(t.Context(), eventbus.Event{Payload: mustJSON(t, withRefs)}))
		require.Len(t, h.Queue(), 1)

		envs.values["d1"] = map[string]string{"PORT": "8080", "DB_PASSWORD": "op://vault/item/password"}
		bad := &runnerConn{id: "r-bad", machine: "prod", managers: rejected}
		_, _, ok := taken(t, h, bad)
		assert.False(t, ok, "a runner without the token never takes the deploy")
		require.Len(t, h.Queue(), 1)

		got, env, ok := taken(t, h, &runnerConn{id: "r-ok", machine: "prod", managers: ready})
		require.True(t, ok)
		assert.Equal(t, "d1", got.ID)
		assert.Equal(t, "op://vault/item/password", env["DB_PASSWORD"], "the managers were read from the env the frame carries")
	})
}

type fakeGitTokens struct {
	token         string
	err           error
	allowFallback bool
}

func (f fakeGitTokens) RepoToken(context.Context, string) (CloneCredentials, error) {
	return CloneCredentials{Token: f.token, AllowFallback: f.allowFallback}, f.err
}

// A build frame carries the connector token the server resolved; deploy frames never do.
func TestHandler_buildFrame_AttachesCloneTokenToBuilds(t *testing.T) {
	h := newTestHandler(newFakeBus(), newFakeRunnerRepo(), func(c *HandlerConfig) { c.GitTokens = fakeGitTokens{token: "ghu_job"} })
	build, err := h.buildFrame(context.Background(), DeployRequestedEvent{ID: "b1", Kind: RequestBuild, Repo: "org/app", Ref: "main"}, nil, "")
	require.NoError(t, err)
	assert.Equal(t, "ghu_job", build.GitToken)
	deploy, err := h.buildFrame(context.Background(), DeployRequestedEvent{ID: "d1", Kind: RequestDeploy, Service: "s", Image: "img"}, nil, "")
	require.NoError(t, err)
	assert.Empty(t, deploy.GitToken)

	h = newTestHandler(newFakeBus(), newFakeRunnerRepo(), func(c *HandlerConfig) {
		c.GitTokens = fakeGitTokens{err: errors.New("github not connected"), allowFallback: true}
	})
	build, err = h.buildFrame(context.Background(), DeployRequestedEvent{ID: "b2", Kind: RequestBuild, Repo: "org/app", Ref: "main"}, nil, "")
	require.NoError(t, err, "a missing token degrades to the runner's own, never blocks dispatch")
	assert.Empty(t, build.GitToken)
}

// TestHandler_resolveEnv covers ticket 14's dispatch-time env resolution: the
// bus event's own Env field (redacted keys only) is never the source of
// truth for what reaches a runner — resolveEnv is.
func TestHandler_resolveEnv(t *testing.T) {
	t.Run("no EnvLookup wired resolves to nil", func(t *testing.T) {
		h := newTestHandler(newFakeBus(), newFakeRunnerRepo())
		env, err := h.resolveEnv(context.Background(), DeployRequestedEvent{Service: "api"})
		require.NoError(t, err)
		assert.Nil(t, env)
	})

	t.Run("a deploy without an id is refused, never sent with an empty env", func(t *testing.T) {
		h := newTestHandler(newFakeBus(), newFakeRunnerRepo(), func(c *HandlerConfig) { c.Envs = &fakeEnvLookup{} })
		_, err := h.resolveEnv(context.Background(), DeployRequestedEvent{Service: "api"})
		require.ErrorIs(t, err, apperrs.ErrInvalid)
	})

	t.Run("resolves the real values of the deploy, not of its stack's name", func(t *testing.T) {
		envs := &fakeEnvLookup{values: map[string]map[string]string{"d1": {"DB_PASSWORD": "sup3rSecret"}, "api": {"DB_PASSWORD": "another stack's"}}}
		h := newTestHandler(newFakeBus(), newFakeRunnerRepo(), func(c *HandlerConfig) { c.Envs = envs })
		env, err := h.resolveEnv(context.Background(), DeployRequestedEvent{ID: "d1", Service: "api"})
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"DB_PASSWORD": "sup3rSecret"}, env)
	})

	t.Run("lookup failure is wrapped", func(t *testing.T) {
		envs := &fakeEnvLookup{err: errors.New("boom")}
		h := newTestHandler(newFakeBus(), newFakeRunnerRepo(), func(c *HandlerConfig) { c.Envs = envs })
		_, err := h.resolveEnv(context.Background(), DeployRequestedEvent{ID: "d1", Service: "api"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "api")
	})
}

func TestHandler_ServeHTTP_Auth(t *testing.T) {
	repo := newFakeRunnerRepo()
	removed := repo.enrolled("r-gone", "gone", "")
	require.NoError(t, repo.Remove(context.Background(), "r-gone", time.Now()))
	h := newTestHandler(newFakeBus(), repo)
	srv := serveRunners(t, h)

	tests := []struct {
		name     string
		auth     string
		wantBody string
	}{
		{name: "missing credential, even with one in the query", auth: "", wantBody: "unauthorized\n"},
		{name: "unknown credential", auth: "Bearer nxr_nope", wantBody: "unauthorized\n"},
		{name: "removed runner", auth: "Bearer " + removed, wantBody: RemovedRefusal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, srv.URL+"?token="+removed, nil)
			require.NoError(t, err)
			if tt.auth != "" {
				req.Header.Set("Authorization", tt.auth)
			}
			resp, err := http.DefaultClient.Do(req)
			require.NoError(t, err)
			defer func() { require.NoError(t, resp.Body.Close()) }()
			assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
			body, err := io.ReadAll(resp.Body)
			require.NoError(t, err)
			assert.Equal(t, tt.wantBody, string(body))
		})
	}
}

func TestHandler_ServeHTTP_CredentialLookupFailure(t *testing.T) {
	repo := newFakeRunnerRepo()
	repo.credErr = assert.AnError
	h := newTestHandler(newFakeBus(), repo)
	srv := serveRunners(t, h)

	req, err := http.NewRequest(http.MethodGet, srv.URL, nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer nxr_whatever")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { require.NoError(t, resp.Body.Close()) }()
	assert.Equal(t, http.StatusInternalServerError, resp.StatusCode)
}

// TestHandler_ServeHTTP_IdentityComesFromTheRecord covers the credential being the whole identity: the runner's
// id, name and machine are its enrolled record's, whatever the connection URL claims.
func TestHandler_ServeHTTP_IdentityComesFromTheRecord(t *testing.T) {
	repo := newFakeRunnerRepo()
	bus := newFakeBus()
	h := newTestHandler(bus, repo)
	srv := serveRunners(t, h)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	conn, _, err := dialRunner(ctx, srv, repo.enrolled("r-7", "build-box", "prod"), "?runner_id=spoof&name=spoof&machine=spoof")
	require.NoError(t, err)
	defer func() { _ = conn.CloseNow() }() //nolint:errcheck // closed by the server at cleanup; a second close errors

	// The connected event is published last in handleConn, after the connection and its record are in place.
	eventually(t, 2*time.Second, func() bool { return len(bus.topicEvents(TopicRunnerConnected)) == 1 })
	got := h.Runners()[0]
	assert.Equal(t, "r-7", got.RunnerID)
	assert.Equal(t, "build-box", got.Name)
	h.mu.Lock()
	assert.Equal(t, "prod", h.conns["r-7"].machine)
	h.mu.Unlock()
	evs := bus.topicEvents(TopicRunnerConnected)
	require.Len(t, evs, 1)
	assert.Equal(t, RunnerConnectedEvent{RunnerID: "r-7", Name: "build-box", MachineID: "m-prod"}, decodeEvent[RunnerConnectedEvent](t, evs[0]))
}

func TestHandler_HeartbeatTimeout(t *testing.T) {
	repo := newFakeRunnerRepo()
	bus := newFakeBus()
	h := newTestHandler(bus, repo, func(c *HandlerConfig) { c.HeartbeatInterval = 50 * time.Millisecond })
	srv := serveRunners(t, h)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	conn, _, err := dialRunner(ctx, srv, repo.enrolled("quiet", "quiet", ""), "")
	require.NoError(t, err)
	defer func() { _ = conn.CloseNow() }() //nolint:errcheck // CloseNow after a read error or heartbeat close returns an expected "already closed" error

	_, _, err = conn.Read(ctx)
	require.Error(t, err, "server must close a runner that misses 3 heartbeats")

	eventually(t, 2*time.Second, func() bool { return repo.connectedCount() == 0 })
	eventually(t, 2*time.Second, func() bool { return len(bus.topicEvents(TopicRunnerDisconnected)) == 1 })
}

// TestHandler_Disconnect_WritesDisconnectedAfterRequestContextEnds covers readLoop's teardown: whether the
// request context is cancelled under the handler or the runner process is killed, the row still ends
// connected=false and runner.disconnected is still published.
func TestHandler_Disconnect_WritesDisconnectedAfterRequestContextEnds(t *testing.T) {
	tests := []struct {
		name string
		drop func(conn *websocket.Conn, cancelRequest context.CancelFunc)
	}{
		{"request context cancelled", func(_ *websocket.Conn, cancelRequest context.CancelFunc) { cancelRequest() }},
		{"runner process killed", func(conn *websocket.Conn, _ context.CancelFunc) { _ = conn.CloseNow() }}, //nolint:errcheck // a close error says nothing about what the test checks
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeRunnerRepo()
			bus := newFakeBus()
			h := newTestHandler(bus, repo)
			cancelRequest := make(chan context.CancelFunc, 1)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ctx, cancel := context.WithCancel(r.Context())
				cancelRequest <- cancel
				h.ServeHTTP(w, r.WithContext(ctx))
			}))
			defer srv.Close()

			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			conn, _, err := dialRunner(ctx, srv, repo.enrolled("r-1", "r-1", ""), "")
			require.NoError(t, err)
			defer func() { _ = conn.CloseNow() }() //nolint:errcheck // already closed by the drop or the server; the second close errors

			eventually(t, 2*time.Second, func() bool { return repo.connectedCount() == 1 })

			tt.drop(conn, <-cancelRequest)

			eventually(t, 2*time.Second, func() bool { return len(bus.topicEvents(TopicRunnerDisconnected)) == 1 })
			got, err := repo.GetByID(context.Background(), "r-1")
			require.NoError(t, err)
			assert.False(t, got.Connected, "the disconnect write must land after the request context is gone")
		})
	}
}

// TestHandler_Reconnect_ReplacedConnectionLeavesTheRunnerConnected covers a runner that reconnects before the server
// saw its old connection drop: tearing the old one down must not mark the new one offline.
func TestHandler_Reconnect_ReplacedConnectionLeavesTheRunnerConnected(t *testing.T) {
	// The virtual clock settles each step before the next, so a starved machine cannot outrun a wall-clock budget.
	synctest.Test(t, func(t *testing.T) {
		repo := newFakeRunnerRepo()
		bus := newFakeBus()
		h := newTestHandler(bus, repo, func(c *HandlerConfig) { c.HeartbeatInterval = time.Hour })
		served := make(chan struct{}, 2)
		client := serveMem(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.ServeHTTP(w, r)
			served <- struct{}{}
		}))

		credential := repo.enrolled("r-1", "r-1", "")
		old := memDial(t, t.Context(), client, "ws://nexul.test/ws/runner", credential)
		defer func() { _ = old.CloseNow() }() //nolint:errcheck // the server closes it on replacement; a second close errors
		synctest.Wait()
		require.Len(t, bus.topicEvents(TopicRunnerConnected), 1)

		replacement := memDial(t, t.Context(), client, "ws://nexul.test/ws/runner", credential)
		defer func() { _ = replacement.CloseNow() }() //nolint:errcheck // closed by the server at cleanup; a second close errors
		synctest.Wait()

		select {
		case <-served:
		default:
			t.Fatal("the replaced connection was never torn down")
		}
		got, err := repo.GetByID(t.Context(), "r-1")
		require.NoError(t, err)
		assert.True(t, got.Connected, "the replacement is still connected")
		assert.Empty(t, bus.topicEvents(TopicRunnerDisconnected), "no client may be told the runner went offline")
		assert.Len(t, h.Runners(), 1)
	})
}

func TestHandler_ServeHTTP_RecordsRunnerVersion(t *testing.T) {
	repo := newFakeRunnerRepo()
	bus := newFakeBus()
	h := newTestHandler(bus, repo)
	srv := serveRunners(t, h)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	conn, _, err := dialRunner(ctx, srv, repo.enrolled("r-1", "r-1", ""), "?version=v0.1.6")
	require.NoError(t, err)
	defer func() { _ = conn.CloseNow() }() //nolint:errcheck // already closed below; a second CloseNow errors on the closed conn

	eventually(t, 2*time.Second, func() bool {
		r, err := repo.GetByID(context.Background(), "r-1")
		return err == nil && r.Version == "v0.1.6"
	})

	require.NoError(t, conn.CloseNow())

	ctx2, cancel2 := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel2()
	conn2, _, err := dialRunner(ctx2, srv, repo.enrolled("r-1", "r-1", ""), "?version=v0.1.7")
	require.NoError(t, err)
	defer func() { _ = conn2.CloseNow() }() //nolint:errcheck // CloseNow after a read error or heartbeat close returns an expected "already closed" error

	eventually(t, 2*time.Second, func() bool {
		r, err := repo.GetByID(context.Background(), "r-1")
		return err == nil && r.Version == "v0.1.7"
	})
}

func TestHandler_ServeHTTP_StoresAndPublishesTheManagersARunnerReports_NeverAPersonalRunners(t *testing.T) {
	repo := newFakeRunnerRepo()
	bus := newFakeBus()
	h := newTestHandler(bus, repo)
	srv := serveRunners(t, h)
	report := "?managers=" + url.QueryEscape(`[{"manager":"op","state":"token rejected"}]`)
	want := []ManagerState{{Manager: "op", State: ManagerTokenRejected}}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	conn, _, err := dialRunner(ctx, srv, repo.enrolled("r-1", "box", "prod"), report)
	require.NoError(t, err)
	defer func() { _ = conn.CloseNow() }() //nolint:errcheck // closed by the server at cleanup; a second close errors
	eventually(t, 2*time.Second, func() bool { return len(bus.topicEvents(TopicRunnerConnected)) == 1 })

	got, err := repo.GetByID(ctx, "r-1")
	require.NoError(t, err)
	assert.Equal(t, want, got.Managers)
	assert.Equal(t, want, decodeEvent[RunnerConnectedEvent](t, bus.topicEvents(TopicRunnerConnected)[0]).Managers)

	pconn, _, err := dialRunner(ctx, srv, repo.personal("p-1", "u-1", "c-1"), report)
	require.NoError(t, err)
	defer func() { _ = pconn.CloseNow() }() //nolint:errcheck // closed by the server at cleanup; a second close errors
	eventually(t, 2*time.Second, func() bool { return len(h.Runners()) == 2 })

	personal, err := repo.GetByID(ctx, "p-1")
	require.NoError(t, err)
	assert.Empty(t, personal.Managers)
}

func TestHandler_ServeHTTP_HoldsTheShellSwitchARunnerReports(t *testing.T) {
	repo := newFakeRunnerRepo()
	h := newTestHandler(newFakeBus(), repo)
	srv := serveRunners(t, h)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for _, tt := range []struct{ id, query, want string }{
		{"r-off", "?shell=off", ShellOff},
		{"r-on", "?shell=on", ShellOn},
		{"r-old", "", ""},
		{"r-junk", "?shell=maybe", ""},
	} {
		conn, _, err := dialRunner(ctx, srv, repo.enrolled(tt.id, tt.id, "prod"), tt.query)
		require.NoError(t, err)
		defer func() { _ = conn.CloseNow() }() //nolint:errcheck // closed by the server at cleanup; a second close errors
	}
	eventually(t, 2*time.Second, func() bool { return len(h.Runners()) == 4 })
	got := map[string]string{}
	for _, st := range h.Runners() {
		got[st.RunnerID] = st.Shell
	}
	assert.Equal(t, map[string]string{"r-off": ShellOff, "r-on": ShellOn, "r-old": "", "r-junk": ""}, got)
}

// TestHandler_JoinNetworks_SendsFrameToConnectedRunner covers the ad hoc join_networks path: an exposure
// created for a running stack asks the runner connected under the target's machine name to join.
func TestHandler_JoinNetworks_SendsFrameToConnectedRunner(t *testing.T) {
	repo := newFakeRunnerRepo()
	h := newTestHandler(newFakeBus(), repo)
	srv := serveRunners(t, h)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	conn, _, err := dialRunner(ctx, srv, repo.enrolled("r-1", "r-1", "host1"), "")
	require.NoError(t, err)
	defer func() { _ = conn.CloseNow() }() //nolint:errcheck // CloseNow after a read error or heartbeat close returns an expected "already closed" error

	eventually(t, 2*time.Second, func() bool {
		// Connected is set after the handler registers the connection; the record itself exists from enrollment.
		return repo.connectedCount() == 1
	})

	require.NoError(t, h.JoinNetworks(context.Background(), "host1", "gateway-container", []string{"net1"}))

	var raw json.RawMessage
	readCtx, readCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer readCancel()
	_, data, err := conn.Read(readCtx)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(data, &raw))
	frame, err := ParseFrame(raw)
	require.NoError(t, err)
	assert.Equal(t, FrameJoinNetworks, frame.Type)
	assert.Equal(t, "gateway-container", frame.GatewayContainer)
	assert.Equal(t, []string{"net1"}, frame.JoinNetworks)
}

// TestHandler_SetRoutes_SendsAGatewayRoutesFrame covers the server -> runner push of a proxy gateway's exposure routes.
func TestHandler_SetRoutes_SendsAGatewayRoutesFrame(t *testing.T) {
	repo := newFakeRunnerRepo()
	h := newTestHandler(newFakeBus(), repo)
	srv := serveRunners(t, h)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	conn, _, err := dialRunner(ctx, srv, repo.enrolled("r-1", "r-1", "host1"), "")
	require.NoError(t, err)
	defer func() { _ = conn.CloseNow() }() //nolint:errcheck // a close error says nothing about what the test checks
	eventually(t, 2*time.Second, func() bool { return repo.connectedCount() == 1 })

	require.NoError(t, h.SetRoutes(ctx, "host1", "gateway-container", `{"routers":{},"services":{}}`))

	_, data, err := conn.Read(ctx)
	require.NoError(t, err)
	frame, err := ParseFrame(data)
	require.NoError(t, err)
	assert.Equal(t, FrameGatewayRoutes, frame.Type)
	assert.Equal(t, "gateway-container", frame.GatewayContainer)
	assert.JSONEq(t, `{"routers":{},"services":{}}`, frame.GatewayRoutes)

	require.NoError(t, h.SetRoutes(ctx, "no-such-machine", "gateway-container", "{}"), "a machine with no runner connected is not an error")
}

// TestHandler_handleUpgradeRequest_DispatchesToInstanceRunner covers the Service -> Handler dispatch edge: an
// instance.upgrade_requested event sends assign_upgrade to the connected runner id "instance" and holds its slot.
func TestHandler_handleUpgradeRequest_DispatchesToInstanceRunner(t *testing.T) {
	repo := newFakeRunnerRepo()
	h := newTestHandler(newFakeBus(), repo)
	srv := serveRunners(t, h)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	conn, _, err := dialRunner(ctx, srv, repo.enrolled("instance-id", instanceRunnerName, ""), "")
	require.NoError(t, err)
	// the server side may close first, so a failed second close is expected here
	defer func() { _ = conn.CloseNow() }() //nolint:errcheck // a close error says nothing about what the test checks

	eventually(t, 2*time.Second, func() bool {
		// Connected is set after the handler registers the connection; the record itself exists from enrollment.
		return repo.connectedCount() == 1
	})

	require.NoError(t, h.handleUpgradeRequest(context.Background(), eventbus.Event{
		Payload: mustJSON(t, InstanceUpgradeRequestedEvent{ID: "u-1", Version: "v0.2.1"}),
	}))

	readCtx, readCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer readCancel()
	_, data, err := conn.Read(readCtx)
	require.NoError(t, err)
	var raw json.RawMessage
	require.NoError(t, json.Unmarshal(data, &raw))
	frame, err := ParseFrame(raw)
	require.NoError(t, err)
	assert.Equal(t, FrameAssignUpgrade, frame.Type)
	assert.Equal(t, "u-1", frame.ID)
	assert.Equal(t, "v0.2.1", frame.Version)

	h.mu.Lock()
	c := h.conns["instance-id"]
	h.mu.Unlock()
	require.NotNil(t, c)
	assert.Equal(t, "u-1", c.upgradeSnapshot(), "dispatch holds the runner's slot like a deploy job would")
}

func TestHandler_handleUpgradeRequest_NoConnectedRunnerIsANoOp(t *testing.T) {
	h := newTestHandler(newFakeBus(), newFakeRunnerRepo())
	err := h.handleUpgradeRequest(context.Background(), eventbus.Event{
		Payload: mustJSON(t, InstanceUpgradeRequestedEvent{ID: "u-1", Version: "v0.2.1"}),
	})
	require.NoError(t, err)
}

func TestHandler_handleUpgradeRequest_MalformedPayloadIsFatal(t *testing.T) {
	h := newTestHandler(newFakeBus(), newFakeRunnerRepo())
	err := h.handleUpgradeRequest(context.Background(), eventbus.Event{Payload: []byte("{")})
	require.Error(t, err)
	assert.True(t, errors.Is(err, apperrs.ErrFatal))
}

// TestHandler_idleConnected_UpgradeBusyRunnerIsSkipped covers the busy-slot rule: a runner mid-upgrade never
// takes a deploy job, the same as one with a running job.
func TestHandler_idleConnected_UpgradeBusyRunnerIsSkipped(t *testing.T) {
	h := newTestHandler(newFakeBus(), newFakeRunnerRepo())
	c := &runnerConn{id: "instance-id"}
	c.setUpgrade("u-1")
	h.mu.Lock()
	h.conns["instance-id"] = c
	h.mu.Unlock()

	got := h.idleConnected(DeployRequestedEvent{})
	assert.Nil(t, got)
}

func TestHandler_dispatchFrame_UpgradeProgressLogsOnly(t *testing.T) {
	bus := newFakeBus()
	h := newTestHandler(bus, newFakeRunnerRepo())
	err := h.dispatchFrame(context.Background(), newTestConn(), Frame{Type: FrameUpgradeProgress, ID: "u-1", Log: "pulling image"})
	require.NoError(t, err)
	assert.Empty(t, bus.published, "progress is logged, not published")
}

func TestHandler_dispatchFrame_UpgradeResult(t *testing.T) {
	t.Run("started persists and leaves the slot held", func(t *testing.T) {
		upgrades := newFakeUpgradeRepo()
		now := time.Now().UTC()
		require.NoError(t, upgrades.Create(context.Background(), &Upgrade{ID: "u-1", Status: UpgradeStatusPending, CreatedAt: now, UpdatedAt: now}))
		bus := newFakeBus()
		h := newTestHandler(bus, newFakeRunnerRepo(), func(c *HandlerConfig) { c.Upgrades = upgrades })
		c := newTestConn()
		c.setUpgrade("u-1")

		require.NoError(t, h.dispatchFrame(context.Background(), c, Frame{
			Type: FrameUpgradeResult, ID: "u-1", Status: UpgradeStatusStarted, Log: "helper container abc123",
		}))

		got, err := upgrades.GetByID(context.Background(), "u-1")
		require.NoError(t, err)
		assert.Equal(t, UpgradeStatusStarted, got.Status)
		assert.Equal(t, "u-1", c.upgradeSnapshot(), "the connection is about to be torn down by the runner's own restart")
		require.Len(t, bus.topicEvents(TopicInstanceUpgradeChanged), 1)
		evt := decodeEvent[Upgrade](t, bus.topicEvents(TopicInstanceUpgradeChanged)[0])
		assert.Equal(t, UpgradeStatusStarted, evt.Status)
	})

	t.Run("failed persists and frees the slot", func(t *testing.T) {
		upgrades := newFakeUpgradeRepo()
		now := time.Now().UTC()
		require.NoError(t, upgrades.Create(context.Background(), &Upgrade{ID: "u-1", Status: UpgradeStatusPending, CreatedAt: now, UpdatedAt: now}))
		bus := newFakeBus()
		h := newTestHandler(bus, newFakeRunnerRepo(), func(c *HandlerConfig) { c.Upgrades = upgrades })
		c := newTestConn()
		c.setUpgrade("u-1")

		require.NoError(t, h.dispatchFrame(context.Background(), c, Frame{
			Type: FrameUpgradeResult, ID: "u-1", Status: UpgradeStatusFailed, Error: "helper container exited 1",
		}))

		got, err := upgrades.GetByID(context.Background(), "u-1")
		require.NoError(t, err)
		assert.Equal(t, UpgradeStatusFailed, got.Status)
		assert.Equal(t, "helper container exited 1", got.Error)
		assert.Empty(t, c.upgradeSnapshot())
		assert.Len(t, bus.topicEvents(TopicInstanceUpgradeChanged), 1)
	})
}

// TestHandler_Disconnect_UpgradeStatus covers the readLoop cleanup path in each record state: pending fails
// with "runner disconnected", started (the expected pre-restart drop) is left alone.
func TestHandler_Disconnect_UpgradeStatus(t *testing.T) {
	tests := []struct {
		name       string
		status     string
		wantStatus string
		wantError  string
	}{
		{"pending fails on disconnect", UpgradeStatusPending, UpgradeStatusFailed, "runner disconnected"},
		{"started is left unchanged", UpgradeStatusStarted, UpgradeStatusStarted, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeRunnerRepo()
			upgrades := newFakeUpgradeRepo()
			now := time.Now().UTC()
			require.NoError(t, upgrades.Create(context.Background(), &Upgrade{
				ID: "u-1", FromVersion: "v1", ToVersion: "v2", Status: tt.status, CreatedAt: now, UpdatedAt: now,
			}))
			h := newTestHandler(newFakeBus(), repo, func(c *HandlerConfig) { c.Upgrades = upgrades })
			srv := serveRunners(t, h)

			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			conn, _, err := dialRunner(ctx, srv, repo.enrolled("instance-id", instanceRunnerName, ""), "")
			require.NoError(t, err)

			eventually(t, 2*time.Second, func() bool {
				// Connected is set after the handler registers the connection; the record itself exists from enrollment.
				return repo.connectedCount() == 1
			})
			require.NoError(t, h.handleUpgradeRequest(context.Background(), eventbus.Event{
				Payload: mustJSON(t, InstanceUpgradeRequestedEvent{ID: "u-1", Version: "v2"}),
			}))
			readCtx, readCancel := context.WithTimeout(context.Background(), 2*time.Second)
			_, _, err = conn.Read(readCtx)
			readCancel()
			require.NoError(t, err, "wait for assign_upgrade to land before closing, so the slot is actually held")

			require.NoError(t, conn.CloseNow())

			// SetConnected(false) runs right after the upgrade cleanup in readLoop's defer, so this also fences
			// the upgrade write.
			eventually(t, 2*time.Second, func() bool { return repo.connectedCount() == 0 })

			got, err := upgrades.GetByID(context.Background(), "u-1")
			require.NoError(t, err)
			assert.Equal(t, tt.wantStatus, got.Status)
			assert.Equal(t, tt.wantError, got.Error)
		})
	}
}

// TestHandler_sendUpdateIfNeeded covers the best-effort update push on connect: a release-build server tells a
// runner reporting an older real version to fetch and swap itself, and stays silent otherwise. A job queued before
// the runner connects is the next frame on a silent connect, so silence is read off the order, never a wait.
func TestHandler_sendUpdateIfNeeded(t *testing.T) {
	tests := []struct {
		name       string
		query      string
		wantUpdate bool
	}{
		{"sends an update frame when the runner reports a different version", "?version=v0.1.5&os=linux&arch=amd64", true},
		{"stays silent when the runner reports dev", "?version=dev&os=linux&arch=amd64", false},
		{"stays silent when the runner already reports the server's own version", "?version=v0.2.0&os=linux&arch=amd64", false},
		{"stays silent for an unsupported os/arch target", "?version=v0.1.5&os=plan9&arch=amd64", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			withVersion(t, "v0.2.0")
			gh := fakeGitHub(t, "v0.2.0", "binary-bytes")
			repo := newFakeRunnerRepo()
			h := newTestHandler(newFakeBus(), repo)
			h.SetUpdateSource(&fakeSettingsReader{url: "https://app.example.com"}, release.New(release.Config{APIBase: gh.URL}))
			require.NoError(t, h.handleRequest(t.Context(), eventbus.Event{Payload: mustJSON(t, DeployRequestedEvent{ID: "d-1", Kind: RequestDeploy, Service: "api", Image: "img:v1"})}))
			srv := serveRunners(t, h)

			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			conn, _, err := dialRunner(ctx, srv, repo.enrolled("r-1", "r-1", ""), tt.query)
			require.NoError(t, err)
			closeBeforeCleanup(t, conn, repo)

			frame := readFrame(t, conn, 2*time.Second)
			if !tt.wantUpdate {
				assert.Equal(t, FrameAssignDeploy, frame.Type, "the queued job is the first thing a silent connect sends")
				return
			}
			assert.Equal(t, FrameUpdate, frame.Type)
			assert.Equal(t, "v0.2.0", frame.Version)
			assert.Equal(t, "https://app.example.com/api/runners/download/linux-amd64?version=v0.2.0", frame.URL)
			assert.Equal(t, "deadbeef", frame.Sha256)
		})
	}
}

// A server that cannot vouch for its release must not tell a runner from before signing to fetch it: that runner installs
// a download it has no sum for. One that checks the signature itself is told, and refuses it with the reason.
func TestHandler_sendUpdateIfNeeded_ReleaseThatDoesNotCheckOut(t *testing.T) {
	for reported, wantUpdate := range map[string]bool{release.LastUnsigned: false, "v9.0.1": true} {
		t.Run(reported, func(t *testing.T) {
			withVersion(t, "v9.0.2")
			gh := fakeGitHub(t, "v9.0.2", "binary-bytes")
			repo := newFakeRunnerRepo()
			h := newTestHandler(newFakeBus(), repo)
			h.SetUpdateSource(&fakeSettingsReader{url: "https://app.example.com"}, release.New(release.Config{APIBase: gh.URL}))
			require.NoError(t, h.handleRequest(t.Context(), eventbus.Event{Payload: mustJSON(t, DeployRequestedEvent{ID: "d-1", Kind: RequestDeploy, Service: "api", Image: "img:v1"})}))
			srv := serveRunners(t, h)
			conn, _, err := dialRunner(t.Context(), srv, repo.enrolled("r-1", "r-1", ""), "?version="+reported+"&os=linux&arch=amd64")
			require.NoError(t, err)
			closeBeforeCleanup(t, conn, repo)

			frame := readFrame(t, conn, 2*time.Second)
			assert.Equal(t, wantUpdate, frame.Type == FrameUpdate, "got %s", frame.Type)
			assert.Empty(t, frame.Sha256)
		})
	}
}

// A runner that connects while the release can't be read, as all do right after an upgrade that met a bad minute at GitHub, is
// told of its update on that same connection once it can.
func TestHandler_sendUpdateIfNeeded_TellsARunnerAgainOnceTheReleaseCanBeRead(t *testing.T) {
	withVersion(t, "v0.2.0")
	gh := fakeGitHub(t, "v0.2.0", "binary-bytes")
	var asked atomic.Int32
	flaky := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if asked.Add(1) <= 2 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		http.Redirect(w, r, gh.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(flaky.Close)
	repo := newFakeRunnerRepo()
	h := newTestHandler(newFakeBus(), repo, func(c *HandlerConfig) { c.UpdateRetry = time.Millisecond })
	h.SetUpdateSource(&fakeSettingsReader{url: "https://app.example.com"}, release.New(release.Config{APIBase: flaky.URL}))
	srv := serveRunners(t, h)
	conn, _, err := dialRunner(t.Context(), srv, repo.enrolled("r-1", "r-1", ""), "?version=v0.1.5&os=linux&arch=amd64")
	require.NoError(t, err)
	closeBeforeCleanup(t, conn, repo)

	frame := readFrame(t, conn, 5*time.Second)
	assert.Equal(t, FrameUpdate, frame.Type)
	assert.Equal(t, "deadbeef", frame.Sha256)
}

// closeBeforeCleanup closes conn and waits for the handler to let go of it before earlier cleanups run, so restoring
// version.Version never races the handler goroutine that read it.
func closeBeforeCleanup(t *testing.T, conn *websocket.Conn, repo *fakeRunnerRepo) {
	t.Helper()
	t.Cleanup(func() {
		_ = conn.CloseNow() //nolint:errcheck // closing an already closed conn only reports that it was closed
		eventually(t, 2*time.Second, func() bool { return repo.connectedCount() == 0 })
	})
}

func readFrame(t *testing.T, conn *websocket.Conn, wait time.Duration) *Frame {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	_, data, err := conn.Read(ctx)
	require.NoError(t, err)
	frame, err := ParseFrame(data)
	require.NoError(t, err)
	return frame
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	require.NoError(t, err)
	return data
}

// TestHandler_Uninstall_TellsTheConnectedRunnerAndDropsItFromDispatch covers removal of a connected runner: it
// receives the uninstall frame and no job reaches it afterwards.
func TestHandler_Uninstall_TellsTheConnectedRunnerAndDropsItFromDispatch(t *testing.T) {
	repo := newFakeRunnerRepo()
	h := newTestHandler(newFakeBus(), repo)
	srv := serveRunners(t, h)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	conn, _, err := dialRunner(ctx, srv, repo.enrolled("r-1", "build-box", "prod"), "")
	require.NoError(t, err)
	defer func() { _ = conn.CloseNow() }() //nolint:errcheck // the server closes first; the second close errors
	eventually(t, 2*time.Second, func() bool { return len(h.Runners()) == 1 })

	h.Uninstall(context.Background(), "r-1")

	frame := readFrame(t, conn, 2*time.Second)
	assert.Equal(t, FrameUninstall, frame.Type)
	assert.Empty(t, h.Runners())
	assert.Nil(t, h.idleConnected(DeployRequestedEvent{Target: "prod"}))
	h.Uninstall(context.Background(), "r-1") // no longer connected: a no-op
}

func TestHandler_ServeHTTP_LiveCredentialWithoutARecord_IsAnInternalError(t *testing.T) {
	repo := newFakeRunnerRepo()
	cred := repo.enrolled("r-1", "build-box", "")
	repo.mu.Lock()
	delete(repo.runners, "r-1")
	repo.mu.Unlock()
	srv := httptest.NewServer(newTestHandler(newFakeBus(), repo))
	defer srv.Close()

	req, err := http.NewRequest(http.MethodGet, srv.URL, nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+cred)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { require.NoError(t, resp.Body.Close()) }()
	assert.Equal(t, http.StatusInternalServerError, resp.StatusCode)
}

func TestHandler_DispatchRefusesAppAuthorizationAndOnlyPermitsExplicitLegacyFallback(t *testing.T) {
	connections := make(chan *websocket.Conn, 1)
	release, exited := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(exited)
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.CloseNow() }() //nolint:errcheck // a close error says nothing about what the test checks
		connections <- conn
		<-release
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release); <-exited })
	client, _, err := websocket.Dial(t.Context(), wsURL(srv), nil)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, client.CloseNow()) })
	connection := &runnerConn{id: "r-1", ws: <-connections}
	req := DeployRequestedEvent{ID: "b1", Kind: RequestBuild, Repo: "acme/api", Ref: "main"}
	for _, deny := range []error{apperrs.ErrNotFound, apperrs.ErrForbidden, apperrs.ErrUnauthorized, apperrs.ErrConflict} {
		bus := newFakeBus()
		h := newTestHandler(bus, newFakeRunnerRepo(), func(c *HandlerConfig) { c.GitTokens = fakeGitTokens{err: deny} })
		h.conns[connection.id] = connection
		require.NoError(t, h.handleRequest(t.Context(), eventbus.Event{Payload: mustJSON(t, req)}))
		h.dispatchPending(t.Context(), connection)
		assert.Nil(t, connection.jobSnapshot(), "a denied build never acquires or dispatches work to the runner")
		assert.Empty(t, h.pending)
		failed := bus.topicEvents(TopicDeployBuildCompleted)
		require.Len(t, failed, 1)
		assert.Equal(t, BuildStatusFailed, decodeEvent[BuildCompletedEvent](t, failed[0]).Status)
	}
	h := newTestHandler(newFakeBus(), newFakeRunnerRepo(), func(c *HandlerConfig) {
		c.GitTokens = fakeGitTokens{err: errors.New("legacy connector not configured"), allowFallback: true}
	})
	h.conns[connection.id] = connection
	h.queue(req)
	h.dispatchPending(t.Context(), connection)
	var frame Frame
	require.NoError(t, wsjson.Read(t.Context(), client, &frame))
	assert.Equal(t, FrameAssignBuild, frame.Type)
	assert.Empty(t, frame.GitToken, "the pre-key frame explicitly permits the existing runner credential fallback")
}

// TestHandler_registerRunner_ANotificationFollowsEachChangeIntoTokenRejected: the first report of a rejected token, and
// each failure after a recovery, writes one event naming the runner and its machine; reporting it again on a reconnect
// writes none; and a personal runner's report writes none.
func TestHandler_registerRunner_ANotificationFollowsEachChangeIntoTokenRejected(t *testing.T) {
	repo := newFakeRunnerRepo()
	repo.enrolled("r-1", "build-box-1", "prod")
	repo.personal("p-1", "u-1", "c-1")
	h := newTestHandler(newFakeBus(), repo)
	rejected := []ManagerState{{Manager: "op", State: ManagerTokenRejected}}
	ready := []ManagerState{{Manager: "op", State: ManagerReady}}
	connect := func(id string, personal bool, managers []ManagerState) {
		c := &runnerConn{id: id, name: "build-box-1", machine: "prod", personal: personal}
		require.NoError(t, h.registerRunner(t.Context(), c, connectInfo{managers: managers}))
	}

	connect("r-1", false, rejected)
	require.Len(t, repo.outbox, 1)
	assert.Equal(t, secretref.TopicTokenRejected, repo.outbox[0].Topic)
	assert.Equal(t, secretref.TokenRejectedEvent{Source: secretref.SourceRunner, Name: "build-box-1", Machine: "prod", Manager: "op"}, repo.outbox[0].Payload)

	connect("r-1", false, rejected)
	assert.Len(t, repo.outbox, 1, "a reconnect that is still rejected tells nobody")

	connect("r-1", false, ready)
	assert.Len(t, repo.outbox, 1, "recovering tells nobody")

	connect("r-1", false, rejected)
	assert.Len(t, repo.outbox, 2, "failing again tells again")

	connect("p-1", true, rejected)
	assert.Len(t, repo.outbox, 2)
}

func statusEvents(t *testing.T, bus *fakeBus) []DeployStatusChangedEvent {
	var out []DeployStatusChangedEvent
	for _, ev := range bus.topicEvents(TopicDeployStatusChanged) {
		out = append(out, decodeEvent[DeployStatusChangedEvent](t, ev))
	}
	return out
}

func TestHandler_ADeniedBuildReportsItsDeployFailed(t *testing.T) {
	bus := newFakeBus()
	h := newTestHandler(bus, newFakeRunnerRepo(), func(c *HandlerConfig) { c.GitTokens = fakeGitTokens{err: apperrs.ErrForbidden} })
	c := newTestConn()
	h.conns[c.id] = c

	req := DeployRequestedEvent{ID: "b1", Kind: RequestBuild, Repo: "acme/api", Ref: "main"}
	require.NoError(t, h.handleRequest(t.Context(), eventbus.Event{Payload: mustJSON(t, req)}))
	h.dispatchPending(t.Context(), c)

	got := statusEvents(t, bus)
	require.Len(t, got, 1, "nothing else ever ends the deploy, so the stack would keep it active for good")
	assert.Equal(t, "b1", got[0].ID)
	assert.Equal(t, DeployStatusFailed, got[0].Status)
}

func TestHandler_ACancelThatArrivesBeforeItsRequestKeepsTheDeployFromRunning(t *testing.T) {
	bus := newFakeBus()
	h := newTestHandler(bus, newFakeRunnerRepo())

	require.NoError(t, h.Cancel(t.Context(), "d1"))
	req := DeployRequestedEvent{ID: "d1", Kind: RequestDeploy, Service: "api", Image: "api:1"}
	require.NoError(t, h.handleRequest(t.Context(), eventbus.Event{Payload: mustJSON(t, req)}))

	assert.Empty(t, h.Queue(), "the cancelled deploy must not wait for a runner")
	got := statusEvents(t, bus)
	require.Len(t, got, 1)
	assert.Equal(t, DeployStatusFailed, got[0].Status)
}
