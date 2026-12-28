package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/otal-labs/nexul/internal/platform/backoff"
	"github.com/otal-labs/nexul/internal/platform/logging"
)

// Compose labels and the limits a machine runner's container watch works under.
const (
	composeOneOffLabel = "com.docker.compose.oneoff"
	// containerChunk keeps one container_states frame, and one docker inspect call, well under the server's frame limit.
	containerChunk = 50
	// containerStreamSteady is how long a docker events stream must have run for its restart to start the backoff over.
	containerStreamSteady = time.Minute
	containerCommandWait  = 30 * time.Second
	containerKillWait     = 2 * time.Second
	// healthOutputBytes is how much of a healthcheck's output goes out, in a frame's own bytes: containerChunk of them fit in one.
	healthOutputBytes = 700
	// healthEvent is what the action of Docker's health events starts with; the new state follows it.
	healthEvent = "health_status: "
	// defaultHealthRetries is how many failures in a row make a container unhealthy when its healthcheck does not say.
	defaultHealthRetries = 3
	// jobPolicy is the restart policy of a job: Docker starts it again when it fails, and leaves it once it exits 0.
	jobPolicy = "on-failure"
)

// containerEventsArgs is the one Docker event stream a machine runner keeps open; kill and stop mark a requested stop.
var containerEventsArgs = []string{
	"events", "--filter", "type=container", "--filter", "event=die", "--filter", "event=oom", "--filter", "event=start", "--filter", "event=kill", "--filter", "event=stop", "--filter", "event=health_status", "--format", "{{json .}}",
}

// inspectTemplate projects only what a snapshot needs, so no container environment is ever read.
const inspectTemplate = `{"name":{{json .Name}},"labels":{{json .Config.Labels}},"state":{{json .State.Status}},` +
	`"exit_code":{{.State.ExitCode}},"oom":{{.State.OOMKilled}},"started_at":{{json .State.StartedAt}},"finished_at":{{json .State.FinishedAt}},` +
	`"policy":{{json .HostConfig.RestartPolicy.Name}},"error":{{json .State.Error}},"health":{{json .State.Health}},"healthcheck":{{json .Config.Healthcheck}}}`

// ContainerWatch is how a machine runner reads its host's containers: Stream runs `docker events`, Output any other
// docker command, Fetch a gateway's metrics page. A client without one watches nothing, and without Fetch counts no requests.
type ContainerWatch struct {
	Stream StreamRunner
	Output func(ctx context.Context, args ...string) (string, error)
	Fetch  func(ctx context.Context, url string) (string, error)
}

// HostContainerWatch reads the host's own Docker.
func HostContainerWatch() *ContainerWatch {
	return &ContainerWatch{Stream: ShellStreamRunner, Output: hostDockerOutput, Fetch: hostMetricsFetch}
}

// hostDockerOutput returns what a docker command printed, even when it failed after printing some of it: inspecting
// several containers one of which just went still answers for the rest.
func hostDockerOutput(ctx context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, containerCommandWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", args...)
	// A child that keeps stdout open past the kill would otherwise hold Output until it exits.
	cmd.WaitDelay = containerKillWait
	out, err := cmd.Output()
	if err != nil {
		return string(out), fmt.Errorf("docker %s: %w", args[0], err)
	}
	return string(out), nil
}

// watchContainers keeps the host's container events flowing to the server until the connection ends. Each time the
// stream (re)starts it also sends a snapshot, so a death while it was down is still reported.
func (c *Client) watchContainers(ctx context.Context, conn *websocket.Conn) {
	wait := backoff.Backoff{Base: c.cfg.BackoffBase, Max: c.cfg.BackoffMax}
	attempt := 0
	for {
		started := time.Now()
		err := c.streamContainerEvents(ctx, conn)
		if ctx.Err() != nil {
			return
		}
		if time.Since(started) > containerStreamSteady {
			attempt = 0
		}
		attempt++
		c.log.Warn("docker events ended; restarting", "runner", c.cfg.Name, "error", err, "attempt", attempt)
		if !wait.Wait(ctx, attempt) {
			return
		}
	}
}

// streamContainerEvents runs one `docker events` process to its end, forwarding each event, with a snapshot sent
// beside it so no start-up gap goes unreported.
func (c *Client) streamContainerEvents(ctx context.Context, conn *websocket.Conn) error {
	var snapshot sync.WaitGroup
	defer snapshot.Wait()
	snapshot.Go(func() {
		defer logging.Recover(c.log, "container states")
		c.sendContainerStates(ctx, conn, false)
	})
	var lastErr string
	stdout := &lineSplitter{emit: func(raw string) { c.forwardContainerEvent(ctx, conn, raw) }}
	stderr := &lineSplitter{emit: func(line string) { lastErr = line }}
	err := c.cfg.Containers.Stream(ctx, stdout, stderr, "docker", containerEventsArgs...)
	stdout.flush()
	stderr.flush()
	if err != nil && lastErr != "" {
		return fmt.Errorf("%w: %s", err, lastErr)
	}
	return err
}

// dockerEvent is the part of a `docker events --format '{{json .}}'` line the runner reads.
type dockerEvent struct {
	Action string `json:"Action"`
	Actor  struct {
		ID         string            `json:"ID"`
		Attributes map[string]string `json:"Attributes"`
	} `json:"Actor"`
	Time int64 `json:"time"`
}

// forwardContainerEvent sends one event line as a container_event; lines that are not a die, oom, start, kill or stop of a
// container that compose did not start for a one-off command are dropped, and a change of health goes out as a snapshot's entry.
func (c *Client) forwardContainerEvent(ctx context.Context, conn *websocket.Conn, raw string) {
	var ev dockerEvent
	if err := json.Unmarshal([]byte(raw), &ev); err != nil {
		c.log.Warn("docker event unparsable", "runner", c.cfg.Name, "error", err)
		return
	}
	attrs := ev.Actor.Attributes
	if health, ok := strings.CutPrefix(ev.Action, healthEvent); ok && attrs["name"] != "" && !oneOff(attrs) {
		c.sendHealth(ctx, conn, ev, health)
		return
	}
	if !oneOf(ev.Action, ContainerActionDie, ContainerActionOOM, ContainerActionStart, ContainerActionKill, ContainerActionStop) || attrs["name"] == "" || oneOff(attrs) {
		return
	}
	exit, err := strconv.Atoi(attrs["exitCode"])
	if err != nil && attrs["exitCode"] != "" {
		c.log.Warn("docker event exit code unparsable", "runner", c.cfg.Name, "container", attrs["name"], "exit_code", attrs["exitCode"])
	}
	c.sendFrame(ctx, conn, Frame{
		Type: FrameContainerEvent, Container: attrs["name"], Project: attrs[composeProjectLabel], Service: attrs[composeServiceLabel],
		Action: ev.Action, ExitCode: exit, TS: ev.Time, Done: ev.Action == ContainerActionDie && attrs["exitCode"] == "0" && c.isJob(ctx, ev.Actor.ID),
	})
}

// isJob reads a container's restart policy, which its events don't have. One removed as it exits can't be read, and is no job.
func (c *Client) isJob(ctx context.Context, id string) bool {
	policy, err := c.cfg.Containers.Output(ctx, "inspect", "--format", "{{.HostConfig.RestartPolicy.Name}}", id)
	return err == nil && strings.TrimSpace(policy) == jobPolicy
}

// sendHealth reports a container whose health changed the way a snapshot does: the event has no output of the healthcheck, and an
// older server hangs up on a container event it does not know.
func (c *Client) sendHealth(ctx context.Context, conn *websocket.Conn, ev dockerEvent, health string) {
	c.statesMu.Lock()
	defer c.statesMu.Unlock()
	attrs := ev.Actor.Attributes
	out, err := c.cfg.Containers.Output(ctx, "inspect", "--format", inspectTemplate, ev.Actor.ID)
	st, ok := c.containerState(out)
	if err != nil {
		c.log.Warn("inspect of a container whose health changed failed", "runner", c.cfg.Name, "container", attrs["name"], "error", err)
		// It runs, as only a running container has its health checked; for how long is not known.
		st, ok = ContainerState{Container: attrs["name"], Project: attrs[composeProjectLabel], Service: attrs[composeServiceLabel], State: ContainerStateRunning, UpMS: 1, Health: health}, true
	}
	if ok && st.State == ContainerStateRunning {
		c.sendFrame(ctx, conn, Frame{Type: FrameContainerStates, States: []ContainerState{st}})
	}
}

func oneOff(labels map[string]string) bool {
	return strings.EqualFold(labels[composeOneOffLabel], "true")
}

// reportAfterDeploy says what runs once a deploy is over: a swap ends by renaming, which Docker's events don't tell of as the end
// of the old container, and one that turned unhealthy meanwhile is told of only once. What exited is left to the deploy's own result.
func (c *Client) reportAfterDeploy(ctx context.Context, conn *websocket.Conn) {
	if c.cfg.Personal || c.cfg.Containers == nil {
		return
	}
	logging.Go(c.log, "container states", func() { c.sendContainerStates(ctx, conn, true) })
}

// noContainer is the name in the one entry of a report of a host with nothing on it: no stack and no container can have it, and a
// server hangs up on a report with no entry.
const noContainer = "-"

// sendContainerStates reports the host's containers, or only those that run, in frames of containerChunk entries, numbered when
// they are all of them.
func (c *Client) sendContainerStates(ctx context.Context, conn *websocket.Conn, onlyRunning bool) {
	c.statesMu.Lock()
	defer c.statesMu.Unlock()
	states, err := c.containerStates(ctx)
	if err != nil {
		c.log.Warn("container snapshot failed", "runner", c.cfg.Name, "error", err)
	}
	if onlyRunning {
		states = slices.DeleteFunc(states, func(st ContainerState) bool { return st.State != ContainerStateRunning })
	}
	if err == nil && len(states) == 0 {
		states = []ContainerState{{Container: noContainer, State: ContainerStateExited}}
	}
	chunks := slices.Collect(slices.Chunk(states, containerChunk))
	for i, chunk := range chunks {
		f := Frame{Type: FrameContainerStates, States: chunk}
		if err == nil {
			f.Step, f.Total = i+1, len(chunks)
		}
		c.sendFrame(ctx, conn, f)
	}
}

// containerStates inspects every container on the host and keeps those that are running, those somebody stopped, jobs
// that finished and those that are down for a reason a crash explains. Finished jobs come last, so a server has heard of
// another container of the service that is still down before it takes the job for done.
func (c *Client) containerStates(ctx context.Context) ([]ContainerState, error) {
	listed, err := c.cfg.Containers.Output(ctx, "ps", "-a", "-q", "--no-trunc")
	if err != nil {
		return nil, err
	}
	var states []ContainerState
	var firstErr error
	for chunk := range slices.Chunk(strings.Fields(listed), containerChunk) {
		out, err := c.cfg.Containers.Output(ctx, append([]string{"inspect", "--format", inspectTemplate}, chunk...)...)
		if err != nil && firstErr == nil {
			firstErr = err
		}
		for line := range strings.Lines(out) {
			if st, ok := c.containerState(line); ok {
				states = append(states, st)
			}
		}
	}
	slices.SortStableFunc(states, func(a, b ContainerState) int {
		if a.Done == b.Done {
			return 0
		}
		if a.Done {
			return 1
		}
		return -1
	})
	return states, firstErr
}

// inspectedContainer is one line of the inspect template's output.
type inspectedContainer struct {
	Name       string            `json:"name"`
	Labels     map[string]string `json:"labels"`
	State      string            `json:"state"`
	ExitCode   int               `json:"exit_code"`
	OOM        bool              `json:"oom"`
	StartedAt  string            `json:"started_at"`
	FinishedAt string            `json:"finished_at"`
	Policy     string            `json:"policy"`
	// Error is why Docker could not start it.
	Error string `json:"error"`
	// Health is its healthcheck's standing with the last few probes, oldest first; nil without a healthcheck.
	Health *struct {
		Status        string `json:"Status"`
		FailingStreak int    `json:"FailingStreak"`
		Log           []struct {
			End    string `json:"End"`
			Output string `json:"Output"`
		} `json:"Log"`
	} `json:"health"`
	Healthcheck *struct {
		Retries int `json:"Retries"`
	} `json:"healthcheck"`
}

// finishedJob reports whether the container is a job that ran to its end.
func (in inspectedContainer) finishedJob() bool {
	return in.State == "exited" && in.ExitCode == 0 && !in.OOM && in.Error == "" && in.Policy == jobPolicy
}

// healthNow is the container's health and, for an unhealthy one, for how long and what its last probe printed. It counts from the
// probe that made it unhealthy, or from the oldest Docker still keeps when that one is gone.
func (in inspectedContainer) healthNow() (status string, ms int64, output string) {
	h := in.Health
	if h == nil {
		return "", 0, ""
	}
	if h.Status != ContainerUnhealthy || len(h.Log) == 0 {
		return h.Status, 0, ""
	}
	retries := defaultHealthRetries
	if in.Healthcheck != nil && in.Healthcheck.Retries > 0 {
		retries = in.Healthcheck.Retries
	}
	turned := h.Log[min(max(len(h.Log)-h.FailingStreak+retries-1, 0), len(h.Log)-1)]
	if at, err := time.Parse(time.RFC3339Nano, turned.End); err == nil {
		ms = max(time.Since(at).Milliseconds(), 0)
	}
	output, _ = cutToWire(strings.TrimSpace(h.Log[len(h.Log)-1].Output), healthOutputBytes)
	return h.Status, ms, output
}

// stoppedByHand reports whether someone stopped the container: Docker starts one it keeps up again after any crash, so one
// that stays exited was asked to, whatever code its process left with.
func (in inspectedContainer) stoppedByHand() bool {
	return in.State == "exited" && in.Error == "" && oneOf(in.Policy, "always", "unless-stopped")
}

func (c *Client) containerState(line string) (ContainerState, bool) {
	if strings.TrimSpace(line) == "" {
		return ContainerState{}, false
	}
	var in inspectedContainer
	if err := json.Unmarshal([]byte(line), &in); err != nil {
		c.log.Warn("container inspect line unparsable", "runner", c.cfg.Name, "error", err)
		return ContainerState{}, false
	}
	name := strings.TrimPrefix(in.Name, "/")
	if name == "" || oneOff(in.Labels) {
		return ContainerState{}, false
	}
	st := ContainerState{Container: name, Project: in.Labels[composeProjectLabel], Service: in.Labels[composeServiceLabel]}
	if in.State == "running" {
		st.State = ContainerStateRunning
		if started, err := time.Parse(time.RFC3339Nano, in.StartedAt); err == nil && started.Unix() > 0 {
			st.UpMS = max(time.Since(started).Milliseconds(), 1)
		}
		st.Health, st.HealthMS, st.HealthOutput = in.healthNow()
		return st, true
	}
	st.State, st.Stopped = ContainerStateExited, in.stoppedByHand()
	st.Done = in.finishedJob()
	if !st.Stopped && !st.Done {
		if !oneOf(in.State, "exited", "dead", "restarting") || (in.ExitCode == 0 && !in.OOM) {
			return ContainerState{}, false
		}
		st.ExitCode, st.OOM = in.ExitCode, in.OOM
	}
	if finished, err := time.Parse(time.RFC3339Nano, in.FinishedAt); err == nil && finished.Unix() > 0 {
		st.FinishedAt = finished.Unix()
	}
	return st, true
}
