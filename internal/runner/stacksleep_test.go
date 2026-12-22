package runner

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// TestHandler_SleepAndWakeStack: a machine with no runner, or one that predates the frames, is refused before anything is
// sent; what the runner could not do comes back as why.
func TestHandler_SleepAndWakeStack(t *testing.T) {
	exec := &fakeExecutor{}
	h := connectLogsRunner(t, exec)
	require.ErrorIs(t, h.SleepStack(t.Context(), "elsewhere", "web", "run"), apperrs.ErrConflict)

	h.connOnMachine("m1").version = lastWithoutStackSleep
	assert.False(t, h.CanSleepOn("m1"))
	require.ErrorIs(t, h.WakeStack(t.Context(), "m1", "web", "run", "", nil), apperrs.ErrConflict)

	h.connOnMachine("m1").version = "v9.0.0"
	require.ErrorIs(t, h.WakeStack(t.Context(), "m1", "--all", "run", "", nil), apperrs.ErrInvalid)
	require.NoError(t, h.WakeStack(t.Context(), "m1", "web", "run", "", nil))
	exec.mu.Lock()
	assert.Equal(t, []string{"wake run web"}, exec.sleeps)
	exec.sleepErr = errors.New("no such container")
	exec.mu.Unlock()
	assert.ErrorContains(t, h.WakeStack(t.Context(), "m1", "web", "run", "", nil), "no such container")
}

// TestHandler_ARequestEndsWithItsRunnersConnection: the answer comes over the connection that took the request, so once that is
// gone a sleeping copy's visitor would otherwise wait out the whole limit.
func TestHandler_ARequestEndsWithItsRunnersConnection(t *testing.T) {
	exec := &fakeExecutor{sleepGate: make(chan struct{})}
	h := connectLogsRunner(t, exec)
	t.Cleanup(func() { close(exec.sleepGate) })
	c := h.connOnMachine("m1")
	c.version = "v9.0.0"
	woken := make(chan error, 1)
	go func() { woken <- h.WakeStack(t.Context(), "m1", "web", "run", "", nil) }()
	eventually(t, 3*time.Second, func() bool { h.replyMu.Lock(); defer h.replyMu.Unlock(); return len(h.replyWaiters) == 1 })

	require.NoError(t, c.ws.CloseNow())

	select {
	case err := <-woken:
		require.ErrorIs(t, err, apperrs.ErrConflict)
		assert.ErrorContains(t, err, "the runner on m1 disconnected before it answered")
	case <-time.After(3 * time.Second):
		t.Fatal("still waiting for a connection that is gone")
	}
}

// TestClient_SleepIsTakenInTurnWithTheStacksDeploys: a stop that finds a deploy of its stack is refused, since that deploy
// leaves the stack awake, and a deploy that finds a stop waits for it, or its new container would be the one stopped.
func TestClient_SleepIsTakenInTurnWithTheStacksDeploys(t *testing.T) {
	exec := &orderExecutor{letGo: map[string]chan struct{}{"d1": make(chan struct{}), "d2": make(chan struct{})}, done: make(chan string, 4)}
	exec.sleepGate = make(chan struct{})
	c := NewClient(ClientConfig{Executor: exec, Logger: testLogger()})
	c.routesSettle = 0
	answers := make(chan error, 2)
	sleep := func() {
		c.startSleepOrWake(t.Context(), Frame{Type: FrameStackSleep, ID: "s1", StackSlug: "api", Strategy: "run"}, func(err error) { answers <- err })
	}

	c.startJob(t.Context(), nil, Frame{Type: FrameAssignBuild, ID: "d1", StackSlug: "api"})
	sleep()
	assert.ErrorContains(t, <-answers, "a deploy of the stack is running")
	close(exec.letGo["d1"])
	assert.Equal(t, "d1", <-exec.done)
	require.Eventually(t, func() bool { c.mu.Lock(); defer c.mu.Unlock(); return c.job == nil }, time.Second, time.Millisecond)
	assert.Empty(t, exec.sleeps)

	sleep()
	close(exec.letGo["d2"])
	c.startJob(t.Context(), nil, Frame{Type: FrameAssignBuild, ID: "d2", StackSlug: "api"})
	select {
	case got := <-exec.done:
		t.Fatalf("%s ran beside the stop", got)
	case <-time.After(50 * time.Millisecond):
	}
	close(exec.sleepGate)
	require.NoError(t, <-answers)
	assert.Equal(t, "d2", <-exec.done)
	assert.Equal(t, []string{"sleep run api"}, exec.sleeps)
}

// TestShellExecutor_SleepAndWake: a stop removes nothing, and a wake returns once the healthcheck settled and the gateway
// reaches the port.
func TestShellExecutor_SleepAndWake(t *testing.T) {
	var ran []string
	starting, closed := 1, 1
	e := newTestExecutor(func(_ context.Context, _ string, logf func(string), name string, args ...string) error {
		line := name + " " + strings.Join(args, " ")
		ran = append(ran, line)
		if strings.HasPrefix(line, "docker inspect") {
			state := "true healthy"
			if starting > 0 {
				starting--
				state = "true starting"
			}
			logf(state)
		}
		if strings.HasPrefix(line, "docker exec edge nc") && closed > 0 {
			closed--
			return errors.New("connection refused")
		}
		return nil
	})
	require.NoError(t, e.SleepStack(t.Context(), "api", "compose"))
	require.NoError(t, e.SleepStack(t.Context(), "web", "run"))
	assert.Equal(t, []string{"docker compose -p api stop", "docker stop web"}, ran)

	ran = nil
	require.NoError(t, e.WakeStack(t.Context(), Frame{StackSlug: "api", Strategy: "compose", GatewayContainer: "edge", Upstreams: []string{"api-web-1:8080"}}))
	inspect, dial := "docker inspect --format "+healthFormat+" api-web-1", "docker exec edge nc -z -w 1 api-web-1 8080"
	assert.Equal(t, []string{"docker compose -p api start", inspect, inspect, dial, dial}, ran)
}
