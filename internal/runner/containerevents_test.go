package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeHostDocker stands in for the host's Docker: Stream prints streamOut for each run of `docker events` and then
// either ends with streamErr or stays up until killed, and Output answers `ps` and `inspect` from canned text.
type fakeHostDocker struct {
	streamOut string
	streamErr error
	// endingRuns is how many runs end with streamErr before one stays up.
	endingRuns int
	// up, when set, is closed as the first run that stays up starts.
	up         chan struct{}
	ps         string
	stats      string
	inspect    func(ids []string) string
	psErr      error
	inspectErr error

	mu      sync.Mutex
	streams int
	outputs [][]string
	argv    []string
}

func (d *fakeHostDocker) watch() *ContainerWatch {
	return &ContainerWatch{Stream: d.stream, Output: d.output}
}

func (d *fakeHostDocker) stream(ctx context.Context, stdout, _ io.Writer, name string, args ...string) error {
	d.mu.Lock()
	d.streams++
	run := d.streams
	d.argv = append([]string{name}, args...)
	d.mu.Unlock()
	_, _ = io.WriteString(stdout, d.streamOut) //nolint:errcheck // the fake writes into the caller's buffer, which the test reads
	if run <= d.endingRuns {
		return d.streamErr
	}
	if d.up != nil && run == d.endingRuns+1 {
		close(d.up)
	}
	<-ctx.Done()
	return ctx.Err()
}

func (d *fakeHostDocker) output(_ context.Context, args ...string) (string, error) {
	d.mu.Lock()
	d.outputs = append(d.outputs, args)
	d.mu.Unlock()
	if args[0] == "ps" {
		return d.ps, d.psErr
	}
	if args[0] == "stats" {
		return d.stats, nil
	}
	return d.inspect(args[3:]), d.inspectErr
}

func (d *fakeHostDocker) streamRuns() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.streams
}

func (d *fakeHostDocker) inspectCalls() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := 0
	for _, a := range d.outputs {
		if a[0] == "inspect" {
			n++
		}
	}
	return n
}

func eventLine(action string, attrs map[string]string) string {
	b, _ := json.Marshal(map[string]any{ //nolint:errcheck // marshalling plain test values cannot fail
		"status": action, "Type": "container", "Action": action, "time": 1700000000,
		"Actor": map[string]any{"ID": "abc", "Attributes": attrs},
	})
	return string(b) + "\n"
}

func inspectLine(name, state string, exit int, oom bool, finished string, labels map[string]string) string {
	b, _ := json.Marshal(map[string]any{"name": "/" + name, "labels": labels, "state": state, "exit_code": exit, "oom": oom, "finished_at": finished}) //nolint:errcheck // marshalling plain test values cannot fail
	return string(b) + "\n"
}

// restarted is an inspect line of a container Docker keeps up under policy, with why its last start failed.
func restarted(line, policy, startError string) string {
	var in map[string]any
	_ = json.Unmarshal([]byte(line), &in) //nolint:errcheck // a line inspectLine made parses
	in["policy"], in["error"] = policy, startError
	b, _ := json.Marshal(in) //nolint:errcheck // marshalling plain test values cannot fail
	return string(b) + "\n"
}

// framesFrom starts a machine runner against a socket that records every frame it sends.
func framesFrom(t *testing.T, w *ContainerWatch, personal bool) <-chan Frame {
	t.Helper()
	return framesAfter(t, w, personal, nil)
}

// framesAfter is framesFrom with hello run on the server's end of the socket as soon as the runner connects.
func framesAfter(t *testing.T, w *ContainerWatch, personal bool, hello func(ctx context.Context, conn *websocket.Conn)) <-chan Frame {
	t.Helper()
	frames := make(chan Frame, 256)
	srv := wsTestServer(t, func(ctx context.Context, conn *websocket.Conn) {
		if hello != nil {
			hello(ctx, conn)
		}
		for {
			var f Frame
			if err := wsjson.Read(ctx, conn, &f); err != nil {
				return
			}
			if f.Type != FrameHeartbeat && f.Type != FrameFacts {
				frames <- f
			}
		}
	})
	c := newTestClient(wsURL(srv), &fakeExecutor{})
	c.cfg.Containers, c.cfg.Personal = w, personal
	c.findT3 = func(string) string { return "" }
	runClient(t, c)
	return frames
}

func collect(t *testing.T, frames <-chan Frame, n int) []Frame {
	t.Helper()
	var out []Frame
	for range n {
		out = append(out, nextFrame(t, frames))
	}
	return out
}

// frameWith is the next frame about container.
func frameWith(t *testing.T, frames <-chan Frame, container string) Frame {
	t.Helper()
	for {
		f := nextFrame(t, frames)
		if f.Container == container || len(f.States) > 0 && f.States[0].Container == container {
			return f
		}
	}
}

func TestContainerWatch_ForwardsDieOOMStartKillStopAndASnapshot(t *testing.T) {
	compose := map[string]string{"name": "shop-web-1", composeProjectLabel: "shop", composeServiceLabel: "web"}
	docker := &fakeHostDocker{
		streamOut: eventLine("die", withAttr(compose, "exitCode", "137")) +
			eventLine("oom", compose) +
			eventLine("start", compose) +
			eventLine("kill", withAttr(compose, "signal", "15")) +
			eventLine("stop", compose) +
			eventLine("destroy", compose) +
			eventLine("die", map[string]string{"name": "shop-seed-run-1", composeProjectLabel: "shop", composeOneOffLabel: "True", "exitCode": "1"}) +
			eventLine("exec_start: sh", compose) +
			eventLine("die", map[string]string{"exitCode": "1"}) +
			eventLine("die", map[string]string{"name": "api", "exitCode": "bad"}) +
			"not json\n",
		ps: "id1\nid2\n",
		inspect: func([]string) string {
			return inspectLine("shop-web-1", "running", 0, false, "0001-01-01T00:00:00Z", map[string]string{composeProjectLabel: "shop", composeServiceLabel: "web"}) +
				inspectLine("shop-db-1", "exited", 1, false, "2026-10-01T10:42:00Z", map[string]string{composeProjectLabel: "shop", composeServiceLabel: "db"})
		},
	}
	frames := collect(t, framesFrom(t, docker.watch(), false), 7)

	got := map[FrameType][]Frame{}
	for _, f := range frames {
		got[f.Type] = append(got[f.Type], f)
	}
	events := got[FrameContainerEvent]
	require.Len(t, events, 6)
	assert.Equal(t, Frame{Type: FrameContainerEvent, Container: "shop-web-1", Project: "shop", Service: "web", Action: "die", ExitCode: 137, TS: 1700000000}, events[0])
	assert.Equal(t, "oom", events[1].Action)
	assert.Equal(t, "start", events[2].Action)
	assert.Equal(t, "kill", events[3].Action)
	assert.Equal(t, "stop", events[4].Action)
	assert.Equal(t, Frame{Type: FrameContainerEvent, Container: "api", Action: "die", TS: 1700000000}, events[5], "an exit code that does not parse is zero; a run container has no compose labels")

	require.Len(t, got[FrameContainerStates], 1)
	assert.Equal(t, []ContainerState{
		{Container: "shop-web-1", Project: "shop", Service: "web", State: ContainerStateRunning},
		{Container: "shop-db-1", Project: "shop", Service: "db", State: ContainerStateExited, ExitCode: 1, FinishedAt: time.Date(2026, 10, 1, 10, 42, 0, 0, time.UTC).Unix()},
	}, got[FrameContainerStates][0].States)

	docker.mu.Lock()
	defer docker.mu.Unlock()
	assert.Equal(t, append([]string{"docker"}, containerEventsArgs...), docker.argv)
	assert.Equal(t, []string{"event=die", "event=oom", "event=start", "event=kill", "event=stop", "event=health_status"}, filterValues(docker.argv, "event="))
}

func withAttr(attrs map[string]string, k, v string) map[string]string {
	out := map[string]string{k: v}
	for key, val := range attrs {
		out[key] = val
	}
	return out
}

func filterValues(argv []string, prefix string) []string {
	var out []string
	for _, a := range argv {
		if strings.HasPrefix(a, prefix) {
			out = append(out, a)
		}
	}
	return out
}

func TestContainerWatch_RestartsTheStreamWithBackoffAndResnapshotsEachTime(t *testing.T) {
	docker := &fakeHostDocker{
		streamErr: errors.New("exit status 1"), endingRuns: 3, up: make(chan struct{}),
		ps:      "id1\n",
		inspect: func([]string) string { return inspectLine("api", "running", 0, false, "", nil) },
	}
	frames := framesFrom(t, docker.watch(), false)

	for range 4 {
		f := nextFrame(t, frames)
		assert.Equal(t, FrameContainerStates, f.Type, "every (re)start of the stream reports what the host holds")
	}
	// The snapshot goes out beside the stream, so the fourth frame can land before the fourth run starts.
	select {
	case <-docker.up:
	case <-time.After(5 * time.Second):
		t.Fatal("the fourth run never started")
	}
	assert.Equal(t, 4, docker.streamRuns(), "three ended runs were restarted, the fourth stays up")
}

func TestContainerWatch_ANonMachineRunnerWatchesNothing(t *testing.T) {
	tests := []struct {
		name     string
		watch    func(*fakeHostDocker) *ContainerWatch
		personal bool
	}{
		{"a personal runner", (*fakeHostDocker).watch, true},
		{"a client with no watch configured", func(*fakeHostDocker) *ContainerWatch { return nil }, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			docker := &fakeHostDocker{ps: "id1\n", inspect: func([]string) string { return "" }}
			// The runner answers this frame only after starting its watches, so any container frame would arrive first.
			frames := framesAfter(t, tt.watch(docker), tt.personal, func(ctx context.Context, conn *websocket.Conn) {
				_ = wsjson.Write(ctx, conn, Frame{Type: FrameGatewayRoutes, GatewayContainer: "gw", GatewayRoutes: `{"routers":{},"services":{}}`}) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
			})
			require.Equal(t, FrameGatewayRoutesResult, nextFrame(t, frames).Type)
			select {
			case f := <-frames:
				t.Fatalf("unexpected %s frame", f.Type)
			default:
			}
			assert.Zero(t, docker.streamRuns())
			assert.Zero(t, docker.inspectCalls())
		})
	}
}

func TestContainerStates_KeepsRunningAndCrashedContainers(t *testing.T) {
	compose := map[string]string{composeProjectLabel: "shop", composeServiceLabel: "web"}
	tests := []struct {
		name string
		line string
		want *ContainerState
	}{
		{"running", inspectLine("shop-web-1", "running", 0, false, "0001-01-01T00:00:00Z", compose), &ContainerState{Container: "shop-web-1", Project: "shop", Service: "web", State: ContainerStateRunning}},
		{"exited non-zero", inspectLine("shop-web-1", "exited", 137, false, "2026-10-01T10:42:00.5Z", compose), &ContainerState{Container: "shop-web-1", Project: "shop", Service: "web", State: ContainerStateExited, ExitCode: 137, FinishedAt: 1790851320}},
		{"restarting after a crash", inspectLine("shop-web-1", "restarting", 1, false, "2026-10-01T10:42:00Z", compose), &ContainerState{Container: "shop-web-1", Project: "shop", Service: "web", State: ContainerStateExited, ExitCode: 1, FinishedAt: 1790851320}},
		{"dead by OOM with a zero code", inspectLine("shop-web-1", "dead", 0, true, "0001-01-01T00:00:00Z", compose), &ContainerState{Container: "shop-web-1", Project: "shop", Service: "web", State: ContainerStateExited, OOM: true}},
		{"a run container has no labels", inspectLine("api", "exited", 2, false, "2026-10-01T10:42:00Z", nil), &ContainerState{Container: "api", State: ContainerStateExited, ExitCode: 2, FinishedAt: 1790851320}},
		{"stopped by hand, though Docker keeps it up", restarted(inspectLine("api", "exited", 137, false, "2026-10-01T10:42:00Z", nil), "unless-stopped", ""), &ContainerState{Container: "api", State: ContainerStateExited, Stopped: true, FinishedAt: 1790851320}},
		{"stopped by hand under always", restarted(inspectLine("api", "exited", 143, false, "2026-10-01T10:42:00Z", nil), "always", ""), &ContainerState{Container: "api", State: ContainerStateExited, Stopped: true, FinishedAt: 1790851320}},
		{"crashed and Docker could not start it again", restarted(inspectLine("api", "exited", 127, false, "2026-10-01T10:42:00Z", nil), "always", "no such file"), &ContainerState{Container: "api", State: ContainerStateExited, ExitCode: 127, FinishedAt: 1790851320}},
		{"crashed more often than Docker retries", restarted(inspectLine("api", "exited", 1, false, "2026-10-01T10:42:00Z", nil), "on-failure", ""), &ContainerState{Container: "api", State: ContainerStateExited, ExitCode: 1, FinishedAt: 1790851320}},
		{"crash looping", restarted(inspectLine("api", "restarting", 1, false, "2026-10-01T10:42:00Z", nil), "always", ""), &ContainerState{Container: "api", State: ContainerStateExited, ExitCode: 1, FinishedAt: 1790851320}},
		{"a job that finished", restarted(inspectLine("api", "exited", 0, false, "2026-10-01T10:42:00Z", nil), "on-failure", ""), &ContainerState{Container: "api", State: ContainerStateExited, Done: true, FinishedAt: 1790851320}},
		{"exited cleanly", inspectLine("shop-web-1", "exited", 0, false, "2026-10-01T10:42:00Z", compose), nil},
		{"created, never started", inspectLine("shop-web-1", "created", 0, false, "", compose), nil},
		{"paused", inspectLine("shop-web-1", "paused", 0, false, "", compose), nil},
		{"a one-off command", inspectLine("shop-seed-1", "running", 0, false, "", map[string]string{composeOneOffLabel: "True"}), nil},
		{"no name", inspectLine("", "running", 0, false, "", nil), nil},
		{"a blank line", "\n", nil},
		{"not json", "oops\n", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			docker := &fakeHostDocker{ps: "id1\n", inspect: func([]string) string { return tt.line }}
			c := newTestClient("ws://unused", &fakeExecutor{})
			c.cfg.Containers = docker.watch()
			got, err := c.containerStates(t.Context())
			require.NoError(t, err)
			if tt.want == nil {
				assert.Empty(t, got)
				return
			}
			assert.Equal(t, []ContainerState{*tt.want}, got)
		})
	}
}

func TestContainerStates_SaysHowLongARunningContainerHasBeenUp(t *testing.T) {
	line := func(state string) string {
		started := time.Now().Add(-90 * time.Second).UTC().Format(time.RFC3339Nano)
		return strings.Replace(inspectLine("api", state, 1, false, "2026-10-01T10:42:00Z", nil), "{", `{"started_at":"`+started+`",`, 1)
	}
	docker := &fakeHostDocker{ps: "id1\nid2\n", inspect: func([]string) string { return line("running") + line("exited") }}
	c := newTestClient("ws://unused", &fakeExecutor{})
	c.cfg.Containers = docker.watch()

	got, err := c.containerStates(t.Context())

	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.InDelta(t, 90_000, got[0].UpMS, 10_000)
	assert.Zero(t, got[1].UpMS)
}

func TestContainerStates_ReadsInChunksAndSurvivesAVanishedContainer(t *testing.T) {
	var ids []string
	for i := range 120 {
		ids = append(ids, fmt.Sprintf("id%03d", i))
	}
	docker := &fakeHostDocker{
		ps: strings.Join(ids, "\n") + "\n",
		inspect: func(chunk []string) string {
			var out strings.Builder
			for _, id := range chunk {
				out.WriteString(inspectLine("c-"+id, "running", 0, false, "", nil))
			}
			return out.String()
		},
		inspectErr: errors.New("docker inspect: No such object: id050"),
	}
	c := newTestClient("ws://unused", &fakeExecutor{})
	c.cfg.Containers = docker.watch()

	got, err := c.containerStates(t.Context())

	require.ErrorContains(t, err, "No such object")
	assert.Len(t, got, 120, "what inspect printed is kept even when it failed on one container")
	assert.Equal(t, 3, docker.inspectCalls(), "50, 50 and 20 containers")
}

func TestContainerStates_APsFailureReportsNothing(t *testing.T) {
	docker := &fakeHostDocker{psErr: errors.New("docker ps: cannot connect to the daemon"), inspect: func([]string) string { return "" }}
	c := newTestClient("ws://unused", &fakeExecutor{})
	c.cfg.Containers = docker.watch()
	got, err := c.containerStates(t.Context())
	require.ErrorContains(t, err, "cannot connect")
	assert.Empty(t, got)
	assert.Zero(t, docker.inspectCalls())
}

func TestSendContainerStates_SplitsIntoFramesThatFitTheServersLimit(t *testing.T) {
	var lines strings.Builder
	for i := range 120 {
		lines.WriteString(inspectLine(fmt.Sprintf("a-rather-long-container-name-%03d", i), "exited", 1, false, "2026-10-01T10:42:00Z",
			map[string]string{composeProjectLabel: "a-rather-long-project-name", composeServiceLabel: "a-rather-long-service-name"}))
	}
	docker := &fakeHostDocker{ps: "id1\n", inspect: func([]string) string { return lines.String() }}
	frames := framesFrom(t, docker.watch(), false)

	var sizes []int
	for range 3 {
		f := nextFrame(t, frames)
		require.Equal(t, FrameContainerStates, f.Type)
		raw, err := json.Marshal(f)
		require.NoError(t, err)
		assert.Less(t, len(raw), 64<<10, "the server closes a connection that sends a frame over its read limit")
		sizes = append(sizes, len(f.States))
		assert.Equal(t, []int{len(sizes), 3}, []int{f.Step, f.Total}, "so the server knows when it has heard of every container")
	}
	assert.Equal(t, []int{50, 50, 20}, sizes)
}

// TestContainerWatch_AJobThatFinishesSaysSo: its restart policy is what tells it from a service that should have gone on running.
func TestContainerWatch_AJobThatFinishesSaysSo(t *testing.T) {
	die := func(exit string) string { return eventLine("die", map[string]string{"name": "api", "exitCode": exit}) }
	for _, tt := range []struct {
		name, event, policy string
		want                bool
	}{
		{"a job that exits 0", die("0"), "on-failure\n", true},
		{"a job that fails", die("1"), "on-failure\n", false},
		{"a service that exits 0", die("0"), "unless-stopped\n", false},
	} {
		docker := &fakeHostDocker{streamOut: tt.event, inspect: func([]string) string { return tt.policy }}
		f := frameWith(t, framesFrom(t, docker.watch(), false), "api")
		require.Equal(t, FrameContainerEvent, f.Type, tt.name)
		assert.Equal(t, tt.want, f.Done, tt.name)
	}
}

// TestContainerStates_NamesFinishedJobsLast: a server ends a job's outage only once it knows of no other copy that is down.
func TestContainerStates_NamesFinishedJobsLast(t *testing.T) {
	c := newTestClient("ws://unused", &fakeExecutor{})
	c.cfg.Containers = (&fakeHostDocker{ps: "id1\nid2\n", inspect: func([]string) string {
		return restarted(inspectLine("seed-2", "exited", 0, false, "", nil), "on-failure", "") + inspectLine("seed-1", "exited", 1, false, "", nil)
	}}).watch()
	got, err := c.containerStates(t.Context())
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, []string{"seed-1", "seed-2"}, []string{got[0].Container, got[1].Container})
}

// withHealth is an inspect line of a container whose healthcheck, unhealthy after retries failures, has failed streak times in a
// row, the last few of them kept in its log one probe a minute, newest now.
func withHealth(line, status string, retries, streak, kept int, output string) string {
	var in map[string]any
	_ = json.Unmarshal([]byte(line), &in) //nolint:errcheck // a line inspectLine made parses
	log := make([]map[string]any, kept)
	for i := range log {
		log[i] = map[string]any{"End": time.Now().Add(-time.Duration(kept-1-i) * time.Minute).Format(time.RFC3339Nano), "ExitCode": 1, "Output": output}
	}
	in["health"], in["healthcheck"] = map[string]any{"Status": status, "FailingStreak": streak, "Log": log}, map[string]any{"Retries": retries}
	b, _ := json.Marshal(in) //nolint:errcheck // marshalling plain test values cannot fail
	return string(b) + "\n"
}

func TestContainerStates_SaysHowLongAContainerHasBeenUnhealthyAndWhy(t *testing.T) {
	running := inspectLine("api", "running", 0, false, "", nil)
	for _, tt := range []struct {
		name, line, health string
		minutes            int64
		output             string
	}{
		{"no healthcheck", running, "", 0, ""},
		{"healthy", withHealth(running, "healthy", 3, 0, 5, "ok"), "healthy", 0, ""},
		{"starting, with no probe yet", withHealth(running, "starting", 0, 0, 0, ""), "starting", 0, ""},
		{"just turned, by its third failure", withHealth(running, "unhealthy", 3, 3, 5, " refused\n"), "unhealthy", 0, "refused"},
		{"two probes after the one that turned it", withHealth(running, "unhealthy", 2, 4, 5, "refused"), "unhealthy", 2, "refused"},
		{"by Docker's own count of three", withHealth(running, "unhealthy", 0, 4, 5, "refused"), "unhealthy", 1, "refused"},
		{"longer than Docker keeps probes", withHealth(running, "unhealthy", 3, 900, 5, "refused"), "unhealthy", 4, "refused"},
	} {
		c := newTestClient("ws://unused", &fakeExecutor{})
		st, ok := c.containerState(tt.line)
		require.True(t, ok, tt.name)
		assert.Equal(t, tt.health, st.Health, tt.name)
		assert.InDelta(t, tt.minutes*60_000, st.HealthMS, 10_000, tt.name)
		assert.Equal(t, tt.output, st.HealthOutput, tt.name)
	}
}

// TestContainerWatch_AChangeOfHealthGoesOutAsTheContainersState: a server from before health hangs up on a container event it does
// not know, and reads the state of a running container as it always has.
func TestContainerWatch_AChangeOfHealthGoesOutAsTheContainersState(t *testing.T) {
	attrs := map[string]string{"name": "shop-web-1", composeProjectLabel: "shop", composeServiceLabel: "web"}
	page := strings.Repeat("<p>502</p>", 400)
	docker := &fakeHostDocker{
		streamOut: eventLine("health_status: unhealthy", attrs) + eventLine("health_status: healthy", withAttr(attrs, composeOneOffLabel, "True")),
		inspect: func([]string) string {
			return withHealth(inspectLine("shop-web-1", "running", 0, false, "", attrs), "unhealthy", 3, 3, 3, page)
		},
	}
	f := frameWith(t, framesFrom(t, docker.watch(), false), "shop-web-1")
	require.Equal(t, FrameContainerStates, f.Type)
	require.Len(t, f.States, 1)
	assert.Zero(t, f.Total, "it is not all the machine has")
	assert.Equal(t, "unhealthy", f.States[0].Health)
	assert.True(t, strings.HasPrefix(page, f.States[0].HealthOutput))
	assert.LessOrEqual(t, wireBytes(f.States[0].HealthOutput), healthOutputBytes)
	require.NoError(t, f.Validate())

	docker = &fakeHostDocker{streamOut: eventLine("health_status: unhealthy", attrs), inspect: func([]string) string { return "" }, inspectErr: errors.New("timed out")}
	f = frameWith(t, framesFrom(t, docker.watch(), false), "shop-web-1")
	assert.Equal(t, []ContainerState{{Container: "shop-web-1", Project: "shop", Service: "web", State: ContainerStateRunning, UpMS: 1, Health: "unhealthy"}}, f.States,
		"what the event said still goes out when Docker does not answer")
}

// TestSendContainerStates_AHostWithNothingOnItSaysSo: an episode of its last container, gone while the runner was away, would
// otherwise never end. The entry it takes is one a server from before it reads too.
func TestSendContainerStates_AHostWithNothingOnItSaysSo(t *testing.T) {
	f := nextFrame(t, framesFrom(t, (&fakeHostDocker{inspect: func([]string) string { return "" }}).watch(), false))
	assert.Equal(t, FrameContainerStates, f.Type)
	assert.Equal(t, []int{1, 1}, []int{f.Step, f.Total})
	assert.Equal(t, []ContainerState{{Container: "-", State: ContainerStateExited}}, f.States)
	require.NoError(t, f.Validate())
}

// TestContainerWatch_AFinishedDeployIsFollowedByAReportOfWhatRuns: only what runs, since what the deploy left exited is its result's.
func TestContainerWatch_AFinishedDeployIsFollowedByAReportOfWhatRuns(t *testing.T) {
	docker := &fakeHostDocker{ps: "id1\nid2\n", inspect: func([]string) string {
		return inspectLine("api", "running", 0, false, "", nil) + inspectLine("old", "exited", 143, false, "", nil)
	}}
	frames := framesAfter(t, docker.watch(), false, func(ctx context.Context, conn *websocket.Conn) {
		_ = wsjson.Write(ctx, conn, Frame{Type: FrameAssignDeploy, ID: "d1", Service: "api", Image: "api:1", StackSlug: "api"}) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	})
	onlyRunning := 0
	for range 2 {
		f := nextFrame(t, frames)
		for f.Type != FrameContainerStates {
			f = nextFrame(t, frames)
		}
		if len(f.States) == 1 && f.Total == 1 {
			onlyRunning++
			assert.Equal(t, "api", f.States[0].Container)
		}
	}
	assert.Equal(t, 1, onlyRunning, "the other report is the one of a new connection")
}

func TestHost_ContainerFramesBecomeInternalBusEvents(t *testing.T) {
	f := newT3Fixture(t)
	_, deploy := f.control(t, f.deploy)
	_, alice := f.control(t, f.alice)
	ctx := t.Context()
	state := ContainerState{Container: "shop-web-1", Project: "shop", Service: "web", State: ContainerStateExited, ExitCode: 137, FinishedAt: 5}

	require.NoError(t, wsjson.Write(ctx, alice, Frame{Type: FrameContainerEvent, Container: "mine", Action: ContainerActionDie, ExitCode: 1}))
	require.NoError(t, wsjson.Write(ctx, alice, Frame{Type: FrameContainerStates, States: []ContainerState{state}}))
	require.NoError(t, wsjson.Write(ctx, deploy, Frame{Type: FrameContainerEvent, Container: "shop-web-1", Project: "shop", Service: "web", Action: ContainerActionDie, ExitCode: 137}))
	require.NoError(t, wsjson.Write(ctx, deploy, Frame{Type: FrameContainerStates, States: []ContainerState{state}}))

	eventually(t, 2*time.Second, func() bool {
		return len(f.bus.topicEvents(TopicContainerEvent)) > 0 && len(f.bus.topicEvents(TopicContainerStates)) > 0
	})
	require.Len(t, f.bus.topicEvents(TopicContainerEvent), 1, "a personal runner's frames are dropped")
	require.Len(t, f.bus.topicEvents(TopicContainerStates), 1)
	var ev ContainerEvent
	require.NoError(t, json.Unmarshal(f.bus.topicEvents(TopicContainerEvent)[0].Payload, &ev))
	assert.Equal(t, ContainerEvent{Machine: "m1", Container: "shop-web-1", Project: "shop", Service: "web", Action: "die", ExitCode: 137}, ev, "the machine is the runner's own, never the frame's")
	var states ContainerStatesEvent
	require.NoError(t, json.Unmarshal(f.bus.topicEvents(TopicContainerStates)[0].Payload, &states))
	assert.Equal(t, ContainerStatesEvent{Machine: "m1", States: []ContainerState{state}}, states)
}

// TestHost_AHealthchecksOutputIsMaskedBeforeItIsAnEvent: an event its consumer can't handle is stored as it was published.
func TestHost_AHealthchecksOutputIsMaskedBeforeItIsAnEvent(t *testing.T) {
	for _, tt := range []struct {
		name string
		mask func(ctx context.Context, machine, project, container, output string) string
		want string
	}{
		{"by the stack it is of", func(_ context.Context, _, project, container, output string) string {
			return project + "/" + container + " " + strings.ReplaceAll(output, "hunter2", "••••")
		}, "shop/shop-web-1 key ••••"},
		{"with nothing to mask it by it is dropped", nil, ""},
	} {
		f := newT3Fixture(t)
		f.h.cfg.MaskHealth = tt.mask
		_, conn := f.control(t, f.deploy)
		state := ContainerState{Container: "shop-web-1", Project: "shop", State: ContainerStateRunning, Health: ContainerUnhealthy, HealthOutput: "key hunter2"}
		require.NoError(t, wsjson.Write(t.Context(), conn, Frame{Type: FrameContainerStates, States: []ContainerState{state}}))
		eventually(t, 30*time.Second, func() bool { return len(f.bus.topicEvents(TopicContainerStates)) > 0 })
		state.HealthOutput = tt.want
		var ev ContainerStatesEvent
		require.NoError(t, json.Unmarshal(f.bus.topicEvents(TopicContainerStates)[0].Payload, &ev))
		assert.Equal(t, []ContainerState{state}, ev.States, tt.name)
	}
}

func TestHost_AContainerFramePublishFailureIsLoggedNotFatal(t *testing.T) {
	f := newT3Fixture(t)
	f.bus.publishErr = errors.New("bus closed")
	_, deploy := f.control(t, f.deploy)
	require.NoError(t, wsjson.Write(t.Context(), deploy, Frame{Type: FrameContainerEvent, Container: "web", Action: ContainerActionStart}))
	require.NoError(t, wsjson.Write(t.Context(), deploy, Frame{Type: FrameHeartbeat, TS: time.Now().Unix()}))
	eventually(t, 2*time.Second, func() bool { return f.repo.heartbeatCount() == 1 })
}

// TestHostDockerOutput_AChildHoldingStdoutDoesNotOutliveTheKill: a docker wrapper whose child keeps stdout open after
// the wrapper is killed must not hold the read until that child exits.
func TestHostDockerOutput_AChildHoldingStdoutDoesNotOutliveTheKill(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake docker is a shell script")
	}
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "docker"), []byte("#!/bin/sh\nsleep 30 &\nexec sleep 30\n"), 0o755))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := hostDockerOutput(ctx, "stats")
		done <- err
	}()
	select {
	case err := <-done:
		assert.Error(t, err, "the killed command reports why it ended")
	case <-time.After(15 * time.Second):
		t.Fatal("the read waited on the child that held stdout")
	}
}
