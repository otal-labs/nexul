package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Every run-strategy field on the assign frame must reach the executor; cloudflared once started with the image's default command because Command was dropped here.
func TestClient_startJob_CopiesRunFields(t *testing.T) {
	exec := &fakeExecutor{deployFn: func(context.Context, DeployRequestedEvent, func(Frame)) {}}
	c := newTestClient("ws://server:8081/ws/runner", exec)
	c.startJob(context.Background(), nil, Frame{
		Type: FrameAssignDeploy, ID: "d1", Service: "cloudflared-instance", Image: "cloudflare/cloudflared:latest",
		Strategy: "run", Network: "nexul_default",
		Ports: []string{"80:80"}, Mounts: []string{"/var/run/docker.sock:/var/run/docker.sock:ro"},
		Command: []string{"tunnel", "--no-autoupdate", "run"}, GitToken: "job-token",
		SwapServices: []string{"cloudflared-instance"}, ContainerEnv: map[string]string{"TOKEN": "t"},
	})
	require.Eventually(t, func() bool {
		exec.mu.Lock()
		defer exec.mu.Unlock()
		return len(exec.deploys) == 1
	}, time.Second, 5*time.Millisecond)
	got := exec.deploys[0]
	assert.Equal(t, []string{"tunnel", "--no-autoupdate", "run"}, got.Command)
	assert.Equal(t, []string{"80:80"}, got.Ports)
	assert.Equal(t, []string{"/var/run/docker.sock:/var/run/docker.sock:ro"}, got.Mounts)
	assert.Equal(t, RequestDeploy, got.Kind)
	assert.Equal(t, "job-token", got.GitToken)
	assert.Equal(t, []string{"cloudflared-instance"}, got.SwapServices, "a request that drops it never swaps")
	assert.Equal(t, map[string]string{"TOKEN": "t"}, got.ContainerEnv)
}

func newTestClient(srvURL string, exec Executor) *Client {
	c := NewClient(ClientConfig{
		URL:               srvURL,
		Credential:        "nxr_tok",
		Name:              "alpha",
		ReleaseKeys:       testReleaseKeys(),
		Logger:            testLogger(),
		Executor:          exec,
		HeartbeatInterval: time.Second, // three beats is the ping deadline, so a loaded machine never drops a test connection
		ConnectTimeout:    time.Second,
		WriteTimeout:      time.Second,
		BackoffBase:       5 * time.Millisecond,
		BackoffMax:        50 * time.Millisecond,
	})
	c.dockerFacts = func(context.Context) *DockerFacts { return &DockerFacts{} }
	return c
}

// runClient runs c until the test ends and waits for it to stop, so none of its loops reads what a later test changes.
func runClient(t *testing.T, c *Client) (context.CancelFunc, <-chan error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	var running sync.WaitGroup
	running.Go(func() { done <- c.Run(ctx) })
	t.Cleanup(func() { cancel(); running.Wait() })
	return cancel, done
}

func TestClient_wsURL(t *testing.T) {
	c := newTestClient("ws://server:8081/ws/runner", &fakeExecutor{})
	u, err := url.Parse(c.wsURL())
	require.NoError(t, err)
	q := u.Query()
	assert.False(t, q.Has("token"), "the credential rides the Authorization header, never the URL")
	assert.False(t, q.Has("runner_id"), "identity comes from the credential's record")
	assert.Equal(t, "ws", u.Scheme)
	assert.Empty(t, q.Get("version"), "no version configured means no query param")
	assert.Equal(t, runtime.GOOS, q.Get("os"))
	assert.Equal(t, runtime.GOARCH, q.Get("arch"))
	assert.Equal(t, ShellOff, q.Get("shell"))

	c.cfg.ShellEnabled = true
	u, err = url.Parse(c.wsURL())
	require.NoError(t, err)
	assert.Equal(t, ShellOn, u.Query().Get("shell"))
}

func TestClient_wsURL_Version(t *testing.T) {
	c := newTestClient("ws://server:8081/ws/runner", &fakeExecutor{})
	c.cfg.Version = "v0.1.6"
	u, err := url.Parse(c.wsURL())
	require.NoError(t, err)
	assert.Equal(t, "v0.1.6", u.Query().Get("version"))
}

func TestClient_SendsHeartbeat(t *testing.T) {
	beats := make(chan Frame, 10)
	srv := wsTestServer(t, func(ctx context.Context, conn *websocket.Conn) {
		for {
			var raw json.RawMessage
			if err := wsjson.Read(ctx, conn, &raw); err != nil {
				return
			}
			f, err := ParseFrame(raw)
			if err != nil {
				return
			}
			beats <- *f
		}
	})

	client := newTestClient(wsURL(srv), &fakeExecutor{})
	client.hb = 20 * time.Millisecond // waits for a second beat; a redial beats too, so a dropped ping cannot fail it
	cancel, done := runClient(t, client)

	first := <-beats
	assert.Equal(t, FrameHeartbeat, first.Type)
	assert.Positive(t, first.TS)

	<-beats
	cancel()
	assert.NoError(t, <-done, "graceful stop on ctx cancel")
}

func TestClient_ExecutesAssignedBuild(t *testing.T) {
	results := make(chan Frame, 8)
	srv := wsTestServer(t, func(ctx context.Context, conn *websocket.Conn) {
		var raw json.RawMessage
		if err := wsjson.Read(ctx, conn, &raw); err != nil {
			return
		}
		assign := Frame{Type: FrameAssignBuild, ID: "build-1", Repo: "org/app", Ref: "main", Steps: []string{"go build"}}
		if err := wsjson.Write(ctx, conn, assign); err != nil {
			return
		}
		for {
			var r json.RawMessage
			if err := wsjson.Read(ctx, conn, &r); err != nil {
				return
			}
			fr, err := ParseFrame(r)
			if err != nil {
				return
			}
			results <- *fr
			if fr.Type == FrameBuildResult {
				return
			}
		}
	})

	exec := &fakeExecutor{}
	client := newTestClient(wsURL(srv), exec)
	cancel, done := runClient(t, client)

	progress := make([]Frame, 0, 4)
	var result Frame
	for result.Type != FrameBuildResult {
		select {
		case f := <-results:
			if f.Type == FrameBuildProgress {
				progress = append(progress, f)
			}
			result = f
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for build_result")
		}
	}
	assert.Equal(t, BuildStatusSuccess, result.Status)
	assert.Equal(t, "build-1", result.ID)
	require.NotEmpty(t, progress)
	assert.Equal(t, "build-1", progress[0].ID)

	assert.Contains(t, exec.buildIDs(), "build-1")
	cancel()
	assert.NoError(t, <-done)
}

// TestClient_ExecutesGatewayRoutes covers a server-pushed gateway_routes frame reaching the executor and its result
// coming back.
func TestClient_ExecutesGatewayRoutes(t *testing.T) {
	results := make(chan Frame, 4)
	srv := wsTestServer(t, func(ctx context.Context, conn *websocket.Conn) {
		var raw json.RawMessage
		if err := wsjson.Read(ctx, conn, &raw); err != nil {
			return
		}
		if err := wsjson.Write(ctx, conn, Frame{Type: FrameGatewayRoutes, GatewayContainer: "gw", GatewayRoutes: `{"routers":{},"services":{}}`}); err != nil {
			return
		}
		for {
			var r json.RawMessage
			if err := wsjson.Read(ctx, conn, &r); err != nil {
				return
			}
			fr, err := ParseFrame(r)
			if err != nil {
				return
			}
			results <- *fr
			if fr.Type == FrameGatewayRoutesResult {
				return
			}
		}
	})
	exec := &fakeExecutor{}
	cancel, done := runClient(t, newTestClient(wsURL(srv), exec))

	select {
	case result := <-results:
		assert.Equal(t, FrameGatewayRoutesResult, result.Type)
		assert.Equal(t, BuildStatusSuccess, result.Status)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for gateway_routes_result")
	}
	exec.mu.Lock()
	assert.Equal(t, []string{`gw {"routers":{},"services":{}}`}, exec.routeCalls)
	exec.mu.Unlock()
	cancel()
	assert.NoError(t, <-done)
}

// TestClient_ExecutesJoinNetworks covers the standalone join_networks path: a
// server-pushed join_networks frame, outside the deploy flow, reaches the executor and gets a result back.
func TestClient_ExecutesJoinNetworks(t *testing.T) {
	results := make(chan Frame, 4)
	srv := wsTestServer(t, func(ctx context.Context, conn *websocket.Conn) {
		var raw json.RawMessage
		if err := wsjson.Read(ctx, conn, &raw); err != nil {
			return
		}
		ask := Frame{Type: FrameJoinNetworks, GatewayContainer: "gw", JoinNetworks: []string{"net1"}}
		if err := wsjson.Write(ctx, conn, ask); err != nil {
			return
		}
		for {
			var r json.RawMessage
			if err := wsjson.Read(ctx, conn, &r); err != nil {
				return
			}
			fr, err := ParseFrame(r)
			if err != nil {
				return
			}
			results <- *fr
			if fr.Type == FrameJoinNetworksResult {
				return
			}
		}
	})

	exec := &fakeExecutor{}
	client := newTestClient(wsURL(srv), exec)
	cancel, done := runClient(t, client)

	var result Frame
	select {
	case result = <-results:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for join_networks_result")
	}
	assert.Equal(t, FrameJoinNetworksResult, result.Type)
	assert.Equal(t, "gw", result.GatewayContainer)
	assert.Equal(t, BuildStatusSuccess, result.Status)

	require.Eventually(t, func() bool {
		exec.mu.Lock()
		defer exec.mu.Unlock()
		return len(exec.joinCalls) == 1
	}, time.Second, 5*time.Millisecond)
	exec.mu.Lock()
	assert.Equal(t, "gw", exec.joinCalls[0].GatewayContainer)
	assert.Equal(t, []string{"net1"}, exec.joinCalls[0].Networks)
	exec.mu.Unlock()

	cancel()
	assert.NoError(t, <-done)
}

// TestClient_ExecutesAssignedUpgrade covers the upgrade dispatch path: assign_upgrade goes through the same
// startJob single-job slot as assign_deploy, reaches Executor.Upgrade with the raw frame, and jobFinished clears
// the slot once upgrade_result is sent.
func TestClient_ExecutesAssignedUpgrade(t *testing.T) {
	results := make(chan Frame, 4)
	srv := wsTestServer(t, func(ctx context.Context, conn *websocket.Conn) {
		var raw json.RawMessage
		if err := wsjson.Read(ctx, conn, &raw); err != nil {
			return
		}
		assign := Frame{Type: FrameAssignUpgrade, ID: "up-1", Version: "v0.2.0-beta-004"}
		if err := wsjson.Write(ctx, conn, assign); err != nil {
			return
		}
		for {
			var r json.RawMessage
			if err := wsjson.Read(ctx, conn, &r); err != nil {
				return
			}
			fr, err := ParseFrame(r)
			if err != nil {
				return
			}
			results <- *fr
			if fr.Type == FrameUpgradeResult {
				return
			}
		}
	})

	exec := &fakeExecutor{}
	exec.upgradeFn = func(_ context.Context, req Frame, send func(Frame) error) error {
		if err := send(Frame{Type: FrameUpgradeProgress, ID: req.ID, Log: "resolved compose project nexul at /opt/nexul"}); err != nil {
			return err
		}
		return send(Frame{Type: FrameUpgradeResult, ID: req.ID, Status: UpgradeStatusStarted, Log: "helper-id"})
	}
	client := newTestClient(wsURL(srv), exec)
	cancel, done := runClient(t, client)

	progress := make([]Frame, 0, 2)
	var result Frame
	for result.Type != FrameUpgradeResult {
		select {
		case f := <-results:
			if f.Type == FrameUpgradeProgress {
				progress = append(progress, f)
			}
			result = f
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for upgrade_result")
		}
	}
	assert.Equal(t, UpgradeStatusStarted, result.Status)
	assert.Equal(t, "up-1", result.ID)
	assert.Equal(t, "helper-id", result.Log)
	require.NotEmpty(t, progress)

	exec.mu.Lock()
	require.Len(t, exec.upgrades, 1)
	assert.Equal(t, "up-1", exec.upgrades[0].ID)
	assert.Equal(t, "v0.2.0-beta-004", exec.upgrades[0].Version)
	exec.mu.Unlock()

	require.Eventually(t, func() bool {
		client.mu.Lock()
		defer client.mu.Unlock()
		return client.jobID == "" && client.job == nil
	}, time.Second, 5*time.Millisecond, "jobFinished must clear the job slot once upgrade_result is sent")

	cancel()
	assert.NoError(t, <-done)
}

func TestClient_CancelAbortsRunningJob(t *testing.T) {
	started := make(chan struct{})
	aborted := make(chan struct{})
	exec := &fakeExecutor{}
	exec.buildFn = func(ctx context.Context, req DeployRequestedEvent, send func(Frame)) {
		close(started)
		<-ctx.Done()
		close(aborted)
		send(Frame{Type: FrameBuildResult, ID: req.ID, Status: BuildStatusFailed, Error: "cancelled"})
	}

	results := make(chan Frame, 8)
	srv := wsTestServer(t, func(ctx context.Context, conn *websocket.Conn) {
		var raw json.RawMessage
		if err := wsjson.Read(ctx, conn, &raw); err != nil {
			return
		}
		assign := Frame{Type: FrameAssignBuild, ID: "build-1", Repo: "org/app", Ref: "main", Steps: []string{"long"}}
		if err := wsjson.Write(ctx, conn, assign); err != nil {
			return
		}
		cancel := Frame{Type: FrameCancel, ID: "build-1"}
		if err := wsjson.Write(ctx, conn, cancel); err != nil {
			return
		}
		for {
			var r json.RawMessage
			if err := wsjson.Read(ctx, conn, &r); err != nil {
				return
			}
			fr, err := ParseFrame(r)
			if err != nil {
				return
			}
			results <- *fr
		}
	})

	client := newTestClient(wsURL(srv), exec)
	cancel, done := runClient(t, client)

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("job never started")
	}
	select {
	case <-aborted:
	case <-time.After(2 * time.Second):
		t.Fatal("cancel frame did not abort the job")
	}

	select {
	case f := <-results:
		assert.Equal(t, FrameBuildResult, f.Type)
		assert.Equal(t, BuildStatusFailed, f.Status)
		assert.Equal(t, "cancelled", f.Error)
	case <-time.After(2 * time.Second):
		t.Fatal("no result frame after cancel")
	}
	cancel()
	assert.NoError(t, <-done)
}

// TestClient_HandlesUpdateFrame_AppliesWhenIdle exercises the read loop's own FrameUpdate case (as opposed to
// update_test.go's direct handleUpdate calls, which bypass the websocket wiring entirely).
func TestClient_HandlesUpdateFrame_AppliesWhenIdle(t *testing.T) {
	t.Setenv("NEXUL_RUNNER_ID", "host-1")
	body := "new-binary-bytes"
	sum := sha256.Sum256([]byte(body))
	sha := hex.EncodeToString(sum[:])
	var downloaded atomic.Bool
	updateSrv := httptest.NewServer(signedRelease("v0.2.0", body, func(w http.ResponseWriter, r *http.Request) {
		downloaded.Store(true)
		_, _ = w.Write([]byte(body)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	}))
	t.Cleanup(updateSrv.Close)

	exe := writeExe(t, "old-binary")
	calls := stubReexec(t)
	origExeFn := runnerExecutableFn
	runnerExecutableFn = func() (string, error) { return exe, nil }
	t.Cleanup(func() { runnerExecutableFn = origExeFn })

	srv := wsTestServer(t, func(ctx context.Context, conn *websocket.Conn) {
		update := Frame{Type: FrameUpdate, Version: "v0.2.0", URL: updateSrv.URL, Sha256: sha}
		if err := wsjson.Write(ctx, conn, update); err != nil {
			return
		}
		// Keep draining heartbeats so the connection stays open long enough for the update download to finish;
		// a single Read here would close the connection (and cancel the in-flight download) on the first beat.
		for {
			var raw json.RawMessage
			if err := wsjson.Read(ctx, conn, &raw); err != nil {
				return
			}
		}
	})

	client := newTestClient(wsURL(srv), &fakeExecutor{})
	client.cfg.Version = "v0.1.6"
	cancel, done := runClient(t, client)

	require.Eventually(t, func() bool { return downloaded.Load() }, 2*time.Second, 10*time.Millisecond)
	require.Eventually(t, func() bool { return len(calls.Calls()) == 1 }, 2*time.Second, 10*time.Millisecond)
	assert.Equal(t, exe, calls.Calls()[0])
	// Wait for the client to fully stop before the deferred cleanups restore the package-level stubs: an
	// in-flight handleUpdate goroutine reading them past this point would race the next test's own stubbing.
	cancel()
	assert.NoError(t, <-done)
}

func TestClient_ReconnectsAfterDrop(t *testing.T) {
	accepts := make(chan struct{}, 4)
	srv := wsTestServer(t, func(ctx context.Context, conn *websocket.Conn) {
		select {
		case accepts <- struct{}{}:
		default:
		}
		// Wait for the runner's heartbeat, then drop the connection so the
		// client is forced to reconnect.
		var raw json.RawMessage
		_ = wsjson.Read(ctx, conn, &raw) //nolint:errcheck // the fake only waits for the client's frame
	})

	client := newTestClient(wsURL(srv), &fakeExecutor{})
	cancel, done := runClient(t, client)

	select {
	case <-accepts:
	case <-time.After(2 * time.Second):
		t.Fatal("first connection never accepted")
	}
	select {
	case <-accepts:
	case <-time.After(2 * time.Second):
		t.Fatal("runner did not reconnect after the server closed")
	}
	cancel()
	assert.NoError(t, <-done)
}

// attemptLog passes the attempt of every reconnect the client logs to a channel.
type attemptLog struct{ attempts chan int64 }

func (l attemptLog) Enabled(context.Context, slog.Level) bool { return true }
func (l attemptLog) WithAttrs([]slog.Attr) slog.Handler       { return l }
func (l attemptLog) WithGroup(string) slog.Handler            { return l }
func (l attemptLog) Handle(_ context.Context, r slog.Record) error {
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "attempt" {
			l.attempts <- a.Value.Int64()
		}
		return true
	})
	return nil
}

func TestClient_DropAfterAConnection_StartsTheBackoffOver(t *testing.T) {
	srv := wsTestServer(t, func(ctx context.Context, conn *websocket.Conn) {
		var raw json.RawMessage
		_ = wsjson.Read(ctx, conn, &raw) //nolint:errcheck // the fake only waits for the client's frame
	})
	client := newTestClient(wsURL(srv), &fakeExecutor{})
	logs := attemptLog{attempts: make(chan int64, 16)}
	client.log = slog.New(logs)
	cancel, done := runClient(t, client)

	for range 4 {
		select {
		case got := <-logs.attempts:
			assert.Equal(t, int64(1), got, "every drop came after a connection, so none waits longer than the first")
		case <-time.After(2 * time.Second):
			t.Fatal("runner did not reconnect")
		}
	}
	cancel()
	assert.NoError(t, <-done)
}

func TestClient_ServerThatStopsAnswering_IsDroppedAndDialledAgain(t *testing.T) {
	stalled := make(chan struct{})
	accepts := make(chan struct{}, 4)
	srv := wsTestServer(t, func(ctx context.Context, conn *websocket.Conn) {
		accepts <- struct{}{}
		<-stalled // never reads, so a ping from the runner never gets its pong, as with a host that slept
	})
	t.Cleanup(func() { close(stalled) })
	client := newTestClient(wsURL(srv), &fakeExecutor{})
	client.hb = 20 * time.Millisecond // the ping deadline is what this test exercises
	cancel, done := runClient(t, client)

	<-accepts
	select {
	case <-accepts:
	case <-time.After(2 * time.Second):
		t.Fatal("the runner kept waiting on a server that stopped answering")
	}
	cancel()
	assert.NoError(t, <-done)
}

func TestClient_RemovedRunner_UninstallsItselfAndStops(t *testing.T) {
	t.Run("an uninstall frame from the server", func(t *testing.T) {
		srv := wsTestServer(t, func(ctx context.Context, conn *websocket.Conn) {
			_ = wsjson.Write(ctx, conn, Frame{Type: FrameUninstall}) //nolint:errcheck // the client's exit is what the test waits on
			_, _, _ = conn.Read(ctx)                                 //nolint:errcheck // the fake waits for the client to hang up; any read error means it did
		})
		exec := &fakeExecutor{}
		_, done := runClient(t, newTestClient(wsURL(srv), exec))

		require.NoError(t, <-done, "a removed runner exits cleanly instead of reconnecting")
		assert.Equal(t, []string{"runner alpha"}, exec.uninstalled())
	})

	t.Run("the server refusing it as removed", func(t *testing.T) {
		var gotAuth atomic.Value
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotAuth.Store(r.Header.Get("Authorization"))
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(RemovedRefusal)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		}))
		t.Cleanup(srv.Close)
		exec := &fakeExecutor{}
		_, done := runClient(t, newTestClient(wsURL(srv), exec))

		require.NoError(t, <-done)
		assert.Equal(t, []string{"runner alpha"}, exec.uninstalled())
		assert.Equal(t, "Bearer nxr_tok", gotAuth.Load())
	})

	t.Run("a personal runner revokes Nexul's T3 Code sessions, then removes its computer's unit", func(t *testing.T) {
		t3, calls := sessionsT3(t, `[{"sessionId":"s-nexul","client":{"label":"Nexul"}},{"sessionId":"s-phone","client":{"label":"Phone"}},{"sessionId":"s-cli","client":{}}]`)
		srv := wsTestServer(t, func(ctx context.Context, conn *websocket.Conn) {
			_ = wsjson.Write(ctx, conn, Frame{Type: FrameUninstall}) //nolint:errcheck // the client's exit is what the test waits on
			_, _, _ = conn.Read(ctx)                                 //nolint:errcheck // the fake waits for the client to hang up; any read error means it did
		})
		exec := &fakeExecutor{}
		c := newTestClient(wsURL(srv), exec)
		c.cfg.Personal, c.cfg.T3Home = true, "/home/alice/.t3"
		c.findT3 = func(string) string { return t3 }
		_, done := runClient(t, c)

		require.NoError(t, <-done)
		assert.Equal(t, []string{"computer"}, exec.uninstalled())
		got, err := os.ReadFile(calls)
		require.NoError(t, err)
		assert.Equal(t, "/home/alice/.t3 auth session list --json\n/home/alice/.t3 auth session revoke s-nexul\n", string(got), "only the session Nexul paired")
	})

	t.Run("a personal runner without T3 Code still removes its unit", func(t *testing.T) {
		srv := wsTestServer(t, func(ctx context.Context, conn *websocket.Conn) {
			_ = wsjson.Write(ctx, conn, Frame{Type: FrameUninstall}) //nolint:errcheck // the client's exit is what the test waits on
			_, _, _ = conn.Read(ctx)                                 //nolint:errcheck // the fake waits for the client to hang up; any read error means it did
		})
		exec := &fakeExecutor{}
		c := newTestClient(wsURL(srv), exec)
		c.cfg.Personal, c.cfg.T3Home = true, t.TempDir()
		c.findT3 = func(string) string { return "" }
		_, done := runClient(t, c)

		require.NoError(t, <-done)
		assert.Equal(t, []string{"computer"}, exec.uninstalled())
	})
}

// sessionsT3 writes a t3 command that answers `auth session list --json` with sessions and records every call, with
// the T3 Code home it ran in, in the returned calls file.
func sessionsT3(t *testing.T, sessions string) (t3, calls string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake t3 is a shell script")
	}
	dir := t.TempDir()
	t3, calls = filepath.Join(dir, "t3"), filepath.Join(dir, "calls")
	script := "#!/bin/sh\necho \"$T3CODE_HOME $*\" >> " + calls + "\nif [ \"$3\" = list ]; then echo '" + sessions + "'; fi\n"
	require.NoError(t, os.WriteFile(t3, []byte(script), 0o700))
	return t3, calls
}

func TestClient_UnknownCredential_KeepsRetryingWithoutUninstalling(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	}))
	t.Cleanup(srv.Close)
	exec := &fakeExecutor{}
	cancel, done := runClient(t, newTestClient(wsURL(srv), exec))

	require.Eventually(t, func() bool { return attempts.Load() >= 3 }, 2*time.Second, 5*time.Millisecond)
	cancel()
	require.NoError(t, <-done)
	assert.Empty(t, exec.uninstalled(), "only a removal uninstalls; an unknown credential may be a server restored from backup")
}

// serveHandlerPanicAsks sends the frames whose handlers panic, then the second discover only once the first is answered.
func serveHandlerPanicAsks(connections *atomic.Int32, answers chan<- Frame) func(context.Context, *websocket.Conn) {
	return func(ctx context.Context, conn *websocket.Conn) {
		connections.Add(1)
		asks := []Frame{
			{Type: FrameDiscover, ID: "d-1"},
			{Type: FrameJoinNetworks, GatewayContainer: "gw", JoinNetworks: []string{"net1"}},
			{Type: FrameLogsRequest, ID: "l-1", Container: "web"},
			{Type: FrameAssignUpgrade, ID: "up-1", Version: "v9"},
		}
		for _, ask := range asks {
			if err := wsjson.Write(ctx, conn, ask); err != nil {
				return
			}
		}
		for {
			var raw json.RawMessage
			if err := wsjson.Read(ctx, conn, &raw); err != nil {
				return
			}
			fr, err := ParseFrame(raw)
			if err != nil {
				return
			}
			if fr.Type != FrameHeartbeat {
				answers <- *fr
			}
			if fr.Type == FrameDiscoverResult && fr.ID == "d-1" {
				// Only now, so the executor's call order never depends on goroutine scheduling.
				if err := wsjson.Write(ctx, conn, Frame{Type: FrameDiscover, ID: "d-2"}); err != nil {
					return
				}
			}
		}
	}
}

func TestClient_APanicInAFrameHandlerAnswersWithAnErrorAndKeepsTheRunnerConnected(t *testing.T) {
	var connections atomic.Int32
	answers := make(chan Frame, 16)
	srv := wsTestServer(t, serveHandlerPanicAsks(&connections, answers))
	var discovers atomic.Int32
	exec := &fakeExecutor{
		discoverFn: func(context.Context) (DiscoverReport, error) {
			if discovers.Add(1) == 1 {
				panic("discover exploded")
			}
			return DiscoverReport{}, nil
		},
		joinNetworks: func(context.Context, string, []string, func(Frame)) { panic("join exploded") },
		logsFn:       func(context.Context, Frame, func(Frame)) { panic("logs exploded") },
		upgradeFn:    func(context.Context, Frame, func(Frame) error) error { panic("upgrade exploded") },
	}
	cancel, done := runClient(t, newTestClient(wsURL(srv), exec))

	got := map[FrameType]Frame{}
	var secondDiscover Frame
	for len(got) < 4 || secondDiscover.ID == "" {
		select {
		case fr := <-answers:
			if fr.Type == FrameDiscoverResult && fr.ID == "d-2" {
				secondDiscover = fr
				continue
			}
			got[fr.Type] = fr
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out; answers so far: %v, second discover: %v", got, secondDiscover)
		}
	}

	assert.Contains(t, got[FrameDiscoverResult].Error, "discover exploded")
	assert.Contains(t, got[FrameJoinNetworksResult].Error, "join exploded")
	assert.Equal(t, BuildStatusFailed, got[FrameJoinNetworksResult].Status)
	assert.Contains(t, got[FrameLogsEnd].Error, "logs exploded")
	assert.Equal(t, "l-1", got[FrameLogsEnd].ID)
	assert.Equal(t, UpgradeStatusFailed, got[FrameUpgradeResult].Status)
	assert.Contains(t, got[FrameUpgradeResult].Error, "upgrade exploded")
	assert.Empty(t, secondDiscover.Error, "the request after the panic succeeds")
	assert.EqualValues(t, 1, connections.Load(), "the runner never dropped its connection")
	cancel()
	assert.NoError(t, <-done)
}
