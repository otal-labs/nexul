package runner

import (
	"context"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

const (
	healthyState  = `{"Status":"running","Health":{"Status":"healthy"}}`
	startingState = `{"Status":"running","Health":{"Status":"starting"}}`
)

// cancelAt answers docker from script, and presses Cancel when the command starting with at begins. A command that began
// before the job was stopped fails with it, as a killed one does.
func cancelAt(script *scriptCmd, at string, press func()) CommandRunner {
	pressed := false
	return func(ctx context.Context, dir string, logf func(string), name string, args ...string) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !pressed && strings.HasPrefix(name+" "+strings.Join(args, " "), at) {
			pressed = true
			press()
			select {
			case <-ctx.Done():
			case <-time.After(200 * time.Millisecond): // the cancel frame has come and changed nothing
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return script.run(ctx, dir, logf, name, args...)
	}
}

// A cancel before the old version goes down leaves it serving, and one after lets the deploy finish. The deploy ends once,
// as what serves, and nothing of a cancelled version is left.
func TestCancel_TheDeployEndsAsWhatServes(t *testing.T) {
	run := DeployRequestedEvent{ID: "d-1", Kind: RequestDeploy, Service: "api", Image: "api:2", Strategy: "run", StackSlug: "api"}
	swap := run
	swap.SwapServices = []string{"api"}
	for name, tt := range map[string]struct {
		req      DeployRequestedEvent
		at       string
		live     bool
		ran, not string
	}{
		"while the image is pulled":                     {req: run, at: "docker pull", not: "docker rm"},
		"while the new container starts beside the old": {req: swap, at: "docker inspect --format {{json .State}} api-next", ran: "docker rm -f api-next", not: "docker rename"},
		"while the old container is swapped out":        {req: swap, at: "docker rename api api-old", live: true, ran: "docker rename api-next api"},
		"while the old container stops":                 {req: swap, at: "docker stop api-old", live: true, ran: "docker rm -f api-old"},
		"after the old container was removed in place":  {req: run, at: "docker run", live: true},
		"while the in-place container turns healthy":    {req: run, at: "docker inspect --format {{json .State}} api", live: true},
	} {
		t.Run(name, func(t *testing.T) {
			bus, repo := newFakeBus(), newFakeRunnerRepo()
			h, srv := newIntegrationHandler(t, bus, repo)
			docker := &scriptCmd{answers: map[string][]scripted{
				"docker inspect --format {{.State.Status}}":    {{out: "running"}},
				"docker image inspect --format {{json .Config": {{out: `{"Test":["CMD","true"]}`}},
				"docker inspect --format {{json .State}}":      {{out: startingState}, {out: healthyState}},
			}}
			cmd := cancelAt(docker, tt.at, func() { assert.NoError(t, h.Cancel(t.Context(), "d-1")) })
			startTestClient(t, srv.URL, repo, NewShellExecutor(cmd, ExecutorConfig{}, testLogger()))
			require.NoError(t, h.handleRequest(t.Context(), eventbus.Event{Payload: mustJSON(t, tt.req)}))

			eventually(t, 10*time.Second, func() bool { return len(statusEvents(t, bus)) > 0 })
			end := statusEvents(t, bus)[0]
			var log strings.Builder
			for _, ev := range bus.topicEvents(TopicDeployLog) {
				log.WriteString(decodeEvent[DeployLogEvent](t, ev).Log)
			}
			if tt.live {
				assert.Equal(t, DeployStatusHealthy, end.Status, end.Error)
				assert.Contains(t, log.String(), "the cancel came too late")
			}
			if !tt.live {
				assert.Equal(t, DeployStatusChangedEvent{ID: "d-1", Status: DeployStatusFailed, Error: DeployErrorCancelled, OldServes: true}, end)
				assert.NotContains(t, log.String(), "too late")
			}
			if tt.ran != "" {
				assert.True(t, docker.ran(tt.ran), "%q", docker.calls)
			}
			if tt.not != "" {
				assert.False(t, docker.ran(tt.not), "%q", docker.calls)
			}
			eventually(t, 5*time.Second, func() bool { return h.Runners()[0].RunningJob == nil })
			assert.Len(t, statusEvents(t, bus), 1)
		})
	}
}

// Compose replaces containers inside `up`, so its images are pulled before, while a cancel still finds the old version.
func TestCancel_ComposeIsStoppedDuringItsPullAndNotDuringItsUp(t *testing.T) {
	for at, wantUp := range map[string]bool{"docker compose -p api pull": false, "docker compose -p api up": true} {
		ctx, stop := withJobStop(t.Context())
		docker := &scriptCmd{}
		e := NewShellExecutor(cancelAt(docker, at, stop.stop), ExecutorConfig{}, testLogger())
		rec := &frameRecorder{}
		err := e.composeUp(ctx, DeployRequestedEvent{ID: "d-1", StackSlug: "api", Strategy: "compose"}, t.TempDir(), newLogStream("d-1", rec.send))
		assert.Equal(t, wantUp, err == nil, "%s: %v", at, err)
		assert.Equal(t, wantUp, docker.ran("docker compose -p api up"), at)
	}
}

// Only a runner that answers a cancel is waited for; what one that went away has done nobody can say.
func TestHandler_Cancel_WaitsForTheRunnerThatAnswers(t *testing.T) {
	for name, answers := range map[string]bool{"a runner that answers": true, "an older runner": false} {
		t.Run(name, func(t *testing.T) {
			bus := newFakeBus()
			h := newTestHandler(bus, newFakeRunnerRepo())
			c, peer := dialedConn(t, h)
			c.answersCancel = answers
			c.setJob(&DeployRequestedEvent{ID: "d-1"}, time.Now())

			require.NoError(t, h.Cancel(t.Context(), "d-1"))
			assert.Equal(t, FrameCancel, readFrame(t, peer, 2*time.Second).Type)
			if !answers {
				assert.Len(t, statusEvents(t, bus), 1)
				assert.Nil(t, c.jobSnapshot())
				return
			}
			assert.Empty(t, statusEvents(t, bus))
			assert.NotNil(t, c.jobSnapshot(), "it takes no other deploy meanwhile")
			h.endJobOf(t.Context(), c)
			got := statusEvents(t, bus)
			require.Len(t, got, 1)
			assert.Contains(t, got[0].Error, "disconnected before it answered")
		})
	}
}

// hangingRun is Docker whose `docker run` never answers, on a job past its switch.
func hangingRun(hung chan<- struct{}) CommandRunner {
	return func(ctx context.Context, _ string, _ func(string), _ string, args ...string) error {
		if args[0] != "run" {
			return nil
		}
		hung <- struct{}{}
		<-ctx.Done()
		return ctx.Err()
	}
}

func TestCancel_ASecondOneEndsADeployThatHangsPastItsSwitch(t *testing.T) {
	bus, repo := newFakeBus(), newFakeRunnerRepo()
	h, srv := newIntegrationHandler(t, bus, repo)
	hung := make(chan struct{}, 2)
	startTestClient(t, srv.URL, repo, NewShellExecutor(hangingRun(hung), ExecutorConfig{}, testLogger()))
	logged := func(text string) func() bool {
		return func() bool {
			var log strings.Builder
			for _, ev := range bus.topicEvents(TopicDeployLog) {
				log.WriteString(decodeEvent[DeployLogEvent](t, ev).Log)
			}
			return strings.Contains(log.String(), text)
		}
	}
	require.NoError(t, h.handleRequest(t.Context(), eventbus.Event{Payload: mustJSON(t, DeployRequestedEvent{ID: "d-1", Kind: RequestDeploy, Service: "api", Image: "api:2", Strategy: "run", StackSlug: "api"})}))
	<-hung

	require.NoError(t, h.Cancel(t.Context(), "d-1"))
	eventually(t, 5*time.Second, logged("cancel again to end it anyway"))
	assert.Empty(t, statusEvents(t, bus))
	eventually(t, 10*time.Second, func() bool {
		require.NoError(t, h.Cancel(t.Context(), "d-1"))
		return len(statusEvents(t, bus)) == 1
	})
	assert.Equal(t, DeployStatusChangedEvent{ID: "d-1", Status: DeployStatusFailed, Error: endedLate}, statusEvents(t, bus)[0])
	assert.True(t, logged(endedLate)())
	eventually(t, 5*time.Second, func() bool { return h.Runners()[0].RunningJob == nil })
}

func TestJobStop_ADoubleClickIsOneCancel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, stop := withJobStop(t.Context())
		require.NoError(t, takeOver(ctx))
		stop.stop()
		stop.stop()
		require.NoError(t, ctx.Err())
		time.Sleep(cancelAgain)
		stop.stop()
		require.Error(t, ctx.Err())
	})
}

func TestJobStop_ACommandThatHangsPastTheSwitchEndsTheJob(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, stop := withJobStop(t.Context())
		start := time.Now()
		e := NewShellExecutor(hangingRun(make(chan struct{}, 1)), ExecutorConfig{}, testLogger())
		err := e.replaceContainer(ctx, DeployRequestedEvent{ID: "d-1", StackSlug: "api"}, nil, newLogStream("d-1", func(Frame) {}))
		require.Error(t, err)
		assert.Equal(t, commandLimit, time.Since(start))
		out := stop.answer(Frame{Type: FrameDeployResult, ID: "d-1", Status: DeployStatusFailed, Error: err.Error()})
		require.Len(t, out, 2)
		assert.Contains(t, out[0].Log, "docker did not answer for 3h0m0s")
		assert.Contains(t, out[1].Error, "what serves is unknown until the machine's next report")
	})
}

// Compose has started the second container, and the cancel ends the listing that would have named it.
func TestCancel_BetweenAComposeScaleUpAndItsListingLeavesNothing(t *testing.T) {
	ctx, stop := withJobStop(t.Context())
	listed := 0
	docker := &scriptCmd{}
	e := NewShellExecutor(func(ctx context.Context, dir string, logf func(string), name string, args ...string) error {
		if args[0] == "ps" {
			listed++
			if listed == 1 {
				stop.stop()
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			logf("shop-web-1\nshop-web-2")
			return nil
		}
		return docker.run(ctx, dir, logf, name, args...)
	}, ExecutorConfig{}, testLogger())
	err := e.swapCompose(ctx, DeployRequestedEvent{ID: "d-1", StackSlug: "shop", Strategy: "compose"}, t.TempDir(), newLogStream("d-1", func(Frame) {}), composeSwap{service: "web", old: "shop-web-1"})
	require.Error(t, err)
	assert.True(t, docker.ran("docker rm -f shop-web-2"), "%q", docker.calls)
	assert.False(t, docker.ran("docker rm -f shop-web-1 "), "%q", docker.calls)
}

// A deleted stack's containers go anyway, so its teardown stops a job that no cancel stops any more.
func TestClient_StackTeardown_EndsAJobPastItsSwitch(t *testing.T) {
	over := make(chan struct{})
	var ended []string
	exec := &fakeExecutor{deployFn: func(ctx context.Context, _ DeployRequestedEvent, _ func(Frame)) {
		assert.NoError(t, takeOver(ctx))
		close(over)
		<-ctx.Done()
		ended = append(ended, "deploy")
	}}
	c := NewClient(ClientConfig{Executor: exec, Logger: testLogger()})
	c.startJob(t.Context(), nil, Frame{Type: FrameAssignDeploy, ID: "d-1", StackSlug: "api"})
	<-over
	c.cancelJob("d-1")
	c.startTeardown(t.Context(), nil, Frame{Type: FrameStackTeardown, StackSlug: "api"})
	c.mu.Lock()
	done := c.jobDone
	c.mu.Unlock()
	<-done
	assert.True(t, slices.Equal([]string{"deploy"}, ended))
	exec.mu.Lock()
	defer exec.mu.Unlock()
	assert.Len(t, exec.teardowns, 1)
}
