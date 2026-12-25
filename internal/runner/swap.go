package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// How long and how often a swap waits on its new container's healthcheck, and how long a cleanup may take.
const (
	healthyTimeout     = 5 * time.Minute
	healthyPoll        = time.Second
	swapCleanupTimeout = 30 * time.Second
	healthLogEntries   = 3
)

// Why a service restarts in place instead of swapping, written to the deploy log.
const (
	noSwapNoRoute       = "no gateway routes to it"
	noSwapHostPort      = "it publishes a host port"
	noSwapNoHealthcheck = "it has no healthcheck"
	noSwapNotRunning    = "nothing is running yet"
	noSwapReplicas      = "it runs more than one container"
	noSwapFixedName     = "it sets container_name"
	noSwapNameTaken     = "another container has a name the swap needs"
	// noSwapUnchanged is never logged: `up` leaves a service whose container matches its config alone, as it always did.
	noSwapUnchanged = "unchanged"
)

// containerHealth is the part of `docker inspect --format '{{json .State}}'` a swap waits on.
type containerHealth struct {
	Status   string `json:"Status"`
	ExitCode int    `json:"ExitCode"`
	Health   *struct {
		Status string `json:"Status"`
		Log    []struct {
			ExitCode int    `json:"ExitCode"`
			Output   string `json:"Output"`
		} `json:"Log"`
	} `json:"Health"`
}

// healthcheckConfig is a Healthcheck as image inspect and compose config print it.
type healthcheckConfig struct {
	Test    []string `json:"Test"`
	Disable bool     `json:"disable"`
}

func (h *healthcheckConfig) present() bool {
	if h == nil || h.Disable {
		return false
	}
	return len(h.Test) > 0 && h.Test[0] != "NONE"
}

// runContainer deploys a run stack: a swap when its container can run twice, else a fresh `docker run` in its place.
func (e *ShellExecutor) runContainer(ctx context.Context, req DeployRequestedEvent, logs *logStream) error {
	all, err := e.ownedContainers(ctx, stackLabel)
	if err != nil {
		return fmt.Errorf("look for containers an earlier deploy left: %w", err)
	}
	if err := anothers(all, req.StackSlug); err != nil {
		return err
	}
	if err := stranger(all, req.StackSlug, req.OwnContainers); err != nil {
		return err
	}
	own, others := split(all, req.StackSlug, req.StackSlug+"-next", req.StackSlug+"-old")
	sayLeftAlone(logs, others)
	reason := e.runSwapBlocker(ctx, req, len(others) > 0)
	if reason == "" {
		return e.swapRun(ctx, req, own, logs)
	}
	if reason != noSwapNoRoute {
		logs.step(LogPhaseDeploy, req.StackSlug+" restarts in place: "+reason)
	}
	return e.replaceContainer(ctx, req, own, logs)
}

// runSwapBlocker says why a run stack's container cannot be swapped, or "" when it can. taken is that another container
// has one of the names a swap uses.
func (e *ShellExecutor) runSwapBlocker(ctx context.Context, req DeployRequestedEvent, taken bool) string {
	if !slices.Contains(req.SwapServices, req.StackSlug) {
		return noSwapNoRoute
	}
	if len(req.Ports) > 0 {
		return noSwapHostPort
	}
	if taken {
		return noSwapNameTaken
	}
	if status, err := e.output(ctx, "docker", "inspect", "--format", "{{.State.Status}}", req.StackSlug); err != nil || status != "running" {
		return noSwapNotRunning
	}
	if !e.imageHasHealthcheck(ctx, req.Image) {
		return noSwapNoHealthcheck
	}
	return ""
}

func (e *ShellExecutor) imageHasHealthcheck(ctx context.Context, image string) bool {
	out, err := e.output(ctx, "docker", "image", "inspect", "--format", "{{json .Config.Healthcheck}}", image)
	if err != nil {
		return false
	}
	var h *healthcheckConfig
	if err := json.Unmarshal([]byte(out), &h); err != nil {
		return false
	}
	return h.present()
}

// swapRun starts the new container beside the old one under a second name, then hands it to swapIn. leftovers are the ids of
// what a swap the runner died in left.
func (e *ShellExecutor) swapRun(ctx context.Context, req DeployRequestedEvent, leftovers []string, logs *logStream) error {
	old := req.StackSlug
	next := old + "-next"
	if len(leftovers) > 0 {
		_ = e.cmd(ctx, "", discardLog, "docker", append([]string{"rm", "-f"}, leftovers...)...) //nolint:errcheck // one that stays fails the run or the rename below
	}
	e.ensureNetwork(ctx, req.Network)
	label := "start new: docker run --name " + next + " " + req.Image
	if err := e.runStreamed(ctx, "", logs, label, "docker", runArgsNamed(req, next)...); err != nil {
		cctx, cancel := cleanupCtx(ctx)
		defer cancel()
		// Not by its name: the run also fails when another stack's container came by it.
		if rerr := e.removeRunLeftovers(cctx, old); rerr != nil {
			e.log.Warn("remove new container failed", "container", next, "error", rerr)
		}
		return err
	}
	return e.swapIn(ctx, logs, next, old)
}

// swapIn waits for next to turn healthy, gives it old's name, then stops old; until the rename old serves alone.
func (e *ShellExecutor) swapIn(ctx context.Context, logs *logStream, next, old string) error {
	defer logs.flush()
	if err := e.waitHealthy(ctx, logs, next, oldServes); err != nil {
		e.removeContainer(ctx, next)
		return err
	}
	if err := takeOver(ctx); err != nil {
		e.removeContainer(ctx, next)
		return err
	}
	retired := old + "-old"
	stream := logs.step(LogPhaseDeploy, "swap: "+next+" takes the name "+old)
	if err := e.cmd(ctx, "", stream, "docker", "rename", old, retired); err != nil {
		// Killed after Docker did it, the old container would serve under a name no gateway sends to.
		cctx, cancel := cleanupCtx(ctx)
		_ = e.cmd(cctx, "", discardLog, "docker", "rename", retired, old) //nolint:errcheck // no such container is the normal answer
		cancel()
		e.removeContainer(ctx, next)
		return fmt.Errorf("swap %s: %w", old, err)
	}
	if err := e.cmd(ctx, "", stream, "docker", "rename", next, old); err != nil {
		// Give the old container its name back, so it goes on serving under it.
		cctx, cancel := cleanupCtx(ctx)
		back := e.cmd(cctx, "", stream, "docker", "rename", retired, old)
		cancel()
		if back != nil {
			e.retire(ctx, old, retired)
		}
		e.removeContainer(ctx, next)
		return fmt.Errorf("swap %s: %w", old, err)
	}
	e.stopOld(ctx, retired, logs.step(LogPhaseDeploy, "stop old: "+retired))
	return nil
}

// stopOld stops and removes the container a swap replaced. The new one already serves, so one that will not stop is
// reported, never a failed deploy.
func (e *ShellExecutor) stopOld(ctx context.Context, retired string, stop func(string)) {
	cctx, cancel := cleanupCtx(ctx)
	if err := e.cmd(cctx, "", stop, "docker", "stop", retired); err != nil {
		stop("stop old failed: " + err.Error() + "\n")
	}
	cancel()
	// Its own time, or a stop that takes all of it leaves the old container there.
	cctx, cancel = cleanupCtx(ctx)
	defer cancel()
	if err := e.cmd(cctx, "", stop, "docker", "rm", "-f", retired); err != nil {
		stop("remove old failed: " + err.Error() + "\n")
	}
}

// oldServes ends a failed swap's error: the container it would have replaced is still up.
const oldServes = "; the old one goes on serving"

// waitHealthy polls container until it is healthy; unhealthy, stopped or timed out fails with the health log,
// the error ending with after.
func (e *ShellExecutor) waitHealthy(ctx context.Context, logs *logStream, container, after string) error {
	defer logs.flush()
	stream := logs.step(LogPhaseDeploy, "wait healthy: "+container)
	timeout := time.NewTimer(e.healthyTimeout)
	defer timeout.Stop()
	tick := time.NewTicker(e.healthyPoll)
	defer tick.Stop()
	for {
		st, err := e.containerHealth(ctx, container)
		if err != nil {
			return fmt.Errorf("wait for %s to turn healthy: %w", container, err)
		}
		if done, err := healthVerdict(container, st, after); done {
			if err != nil {
				stream(err.Error() + "\n")
			}
			return err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("cancelled: %w", ctx.Err())
		case <-timeout.C:
			err := fmt.Errorf("new container %s was not healthy after %s%s%s", container, e.healthyTimeout, after, healthLog(st))
			stream(err.Error() + "\n")
			return err
		case <-tick.C:
		}
	}
}

// healthVerdict says whether a wait is over: healthy ends it with no error, unhealthy or stopped with one.
func healthVerdict(container string, st containerHealth, after string) (bool, error) {
	if st.Status != "running" {
		return true, fmt.Errorf("new container %s stopped (%s) before it turned healthy%s%s", container, st.Status, after, healthLog(st))
	}
	if st.Health == nil {
		return true, fmt.Errorf("new container %s has no healthcheck to wait on%s", container, after)
	}
	if st.Health.Status == "healthy" {
		return true, nil
	}
	if st.Health.Status == "unhealthy" {
		return true, fmt.Errorf("new container %s turned unhealthy%s%s", container, after, healthLog(st))
	}
	return false, nil
}

// healthLog renders the last few healthcheck results for an error, newest last.
func healthLog(st containerHealth) string {
	if st.Health == nil || len(st.Health.Log) == 0 {
		return ""
	}
	entries := st.Health.Log[max(0, len(st.Health.Log)-healthLogEntries):]
	var b strings.Builder
	b.WriteString("\nhealth log:")
	for _, l := range entries {
		fmt.Fprintf(&b, "\n  exit %d: %s", l.ExitCode, strings.TrimSpace(l.Output))
	}
	return b.String()
}

func (e *ShellExecutor) containerHealth(ctx context.Context, container string) (containerHealth, error) {
	var st containerHealth
	out, err := e.output(ctx, "docker", "inspect", "--format", "{{json .State}}", container)
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		return st, fmt.Errorf("parse %s state: %w", container, err)
	}
	return st, nil
}

// cleanupCtx outlives a cancelled job but not a hung Docker daemon.
func cleanupCtx(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), swapCleanupTimeout)
}

// retire removes the old container when the new one turns out to have its name: the rename was killed after Docker did it.
func (e *ShellExecutor) retire(ctx context.Context, name, retired string) {
	cctx, cancel := cleanupCtx(ctx)
	defer cancel()
	if _, err := e.containerHealth(cctx, name); err == nil {
		e.removeContainer(ctx, retired)
	}
}

// removeContainer drops a new container that will not take over, even when the job was cancelled.
func (e *ShellExecutor) removeContainer(ctx context.Context, container string) {
	ctx, cancel := cleanupCtx(ctx)
	defer cancel()
	if err := e.cmd(ctx, "", discardLog, "docker", "rm", "-f", container); err != nil {
		e.log.Warn("remove new container failed", "container", container, "error", err)
	}
}

// composeService is the part of `docker compose config --format json` a swap decision reads.
type composeService struct {
	Image         string             `json:"image"`
	ContainerName string             `json:"container_name"`
	Healthcheck   *healthcheckConfig `json:"healthcheck"`
	Ports         []json.RawMessage  `json:"ports"`
}

// upArgs renders a compose up. Images built on another machine are here already, and nothing builds here in their place,
// whatever a service's pull_policy says.
func upArgs(req DeployRequestedEvent, args ...string) []string {
	up := []string{"up", "-d"}
	if req.remote != nil {
		up = append(up, "--no-build")
	}
	return composeArgs(req, append(up, args...)...)
}

// composeUp ups the services that do not swap, swaps the rest one at a time, then ups once more to remove orphans.
func (e *ShellExecutor) composeUp(ctx context.Context, req DeployRequestedEvent, checkout string, logs *logStream) error {
	if err := e.refuseStrangersProject(ctx, req.StackSlug, req.OwnContainers); err != nil {
		return err
	}
	swaps, rest := e.composeSwaps(ctx, req, checkout, logs)
	e.pullMissing(ctx, req, checkout, logs)
	if len(swaps) == 0 || len(rest) > 0 {
		if err := takeOver(ctx); err != nil {
			return err
		}
	}
	if len(swaps) == 0 {
		args := upArgs(req, "--remove-orphans")
		if err := e.runStreamed(ctx, checkout, logs, cmdString("docker", args), "docker", args...); err != nil {
			return err
		}
		return e.waitUp(ctx, req, logs)
	}
	if len(rest) > 0 {
		args := upArgs(req, append([]string{"--no-deps"}, rest...)...)
		if err := e.runStreamed(ctx, checkout, logs, cmdString("docker", args), "docker", args...); err != nil {
			return err
		}
	}
	for _, s := range swaps {
		if err := e.swapCompose(ctx, req, checkout, logs, s); err != nil {
			return err
		}
	}
	args := upArgs(req, "--remove-orphans")
	if err := e.runStreamed(ctx, checkout, logs, cmdString("docker", args), "docker", args...); err != nil {
		return err
	}
	return e.waitUp(ctx, req, logs)
}

// waitUp waits on each of the project's containers that has a healthcheck, since `up -d` returns once they start;
// one without a healthcheck fails when it keeps restarting or has already failed, and one that exited with 0 is a job
// that finished.
func (e *ShellExecutor) waitUp(ctx context.Context, req DeployRequestedEvent, logs *logStream) error {
	refs, _ := e.containerRefs(ctx, req)
	for _, ref := range refs {
		container := ref.containerName
		st, err := e.containerHealth(ctx, container)
		if err != nil {
			return fmt.Errorf("wait for %s: %w", container, err)
		}
		if st.Health != nil {
			if err := e.waitHealthy(ctx, logs, container, ""); err != nil {
				return err
			}
			continue
		}
		if st.Status == "restarting" {
			return fmt.Errorf("container %s keeps restarting", container)
		}
		if st.Status == "dead" || st.Status == "exited" && st.ExitCode != 0 {
			return fmt.Errorf("container %s stopped (%s with code %d) right after it started", container, st.Status, st.ExitCode)
		}
	}
	return nil
}

// composeSwap is one compose service a deploy swaps, and the container now serving it.
type composeSwap struct{ service, old string }

// composeSwaps splits the services into those a deploy swaps and the rest; an unreadable config swaps nothing.
func (e *ShellExecutor) composeSwaps(ctx context.Context, req DeployRequestedEvent, checkout string, logs *logStream) ([]composeSwap, []string) {
	if len(req.SwapServices) == 0 {
		return nil, nil
	}
	var cfg struct {
		Services map[string]composeService `json:"services"`
	}
	out, err := e.outputIn(ctx, checkout, "docker", composeArgs(req, "config", "--format", "json")...)
	if err != nil {
		e.log.Warn("compose config failed", "stack", req.StackSlug, "error", err)
		return nil, nil
	}
	if err := json.Unmarshal([]byte(out), &cfg); err != nil {
		e.log.Warn("compose config unparsable", "stack", req.StackSlug, "error", err)
		return nil, nil
	}
	var swaps []composeSwap
	var rest []string
	for _, name := range slices.Sorted(maps.Keys(cfg.Services)) {
		if !slices.Contains(req.SwapServices, name) {
			rest = append(rest, name)
			continue
		}
		old, reason := e.composeSwapBlocker(ctx, req, checkout, name, cfg.Services[name])
		if reason == noSwapUnchanged {
			rest = append(rest, name)
			continue
		}
		if reason == "" {
			_, others, err := e.leftovers(ctx, composeProjectLabel, req.StackSlug, old+"-old")
			sayLeftAlone(logs, others)
			if err != nil || len(others) > 0 {
				reason = noSwapNameTaken
			}
		}
		if reason != "" {
			logs.step(LogPhaseDeploy, name+" restarts in place: "+reason)
			rest = append(rest, name)
			continue
		}
		swaps = append(swaps, composeSwap{service: name, old: old})
	}
	return swaps, rest
}

// composeSwapBlocker says why a compose service cannot be swapped, or returns the one container serving it now.
func (e *ShellExecutor) composeSwapBlocker(ctx context.Context, req DeployRequestedEvent, checkout, name string, svc composeService) (string, string) {
	image := svc.Image
	if image == "" {
		image = req.StackSlug + "-" + name
	}
	running := e.serviceContainers(ctx, req.StackSlug, name)
	if len(running) == 1 && e.composeUnchanged(ctx, req, checkout, name, running[0], image) {
		return "", noSwapUnchanged
	}
	if svc.ContainerName != "" {
		return "", noSwapFixedName
	}
	// A random host port too: the page, which sees only the bindings, says the same.
	if len(svc.Ports) > 0 {
		return "", noSwapHostPort
	}
	if len(running) == 0 {
		return "", noSwapNotRunning
	}
	if len(running) > 1 {
		return "", noSwapReplicas
	}
	if !e.composeHasHealthcheck(ctx, svc, image) {
		return "", noSwapNoHealthcheck
	}
	return running[0], ""
}

// serviceContainers names the running containers of one compose service, or with --all every one; one that
// `docker compose run` started is not the service's.
func (e *ShellExecutor) serviceContainers(ctx context.Context, project, service string, which ...string) []string {
	args := append(append([]string{"ps"}, which...),
		"--filter", "label="+composeProjectLabel+"="+project,
		"--filter", "label="+composeServiceLabel+"="+service,
		"--filter", "label="+composeOneOffLabel+"=False",
		"--format", "{{.Names}}")
	out, err := e.output(ctx, "docker", args...)
	if err != nil || out == "" {
		return nil
	}
	return strings.Fields(out)
}

// pullMissing pulls the images `up` would pull while it replaces containers, so a cancel during a long pull still finds the
// old version up. A compose too old for the flags fails here, and its `up` pulls as before.
func (e *ShellExecutor) pullMissing(ctx context.Context, req DeployRequestedEvent, checkout string, logs *logStream) {
	args := composeArgs(req, "pull", "--ignore-buildable", "--policy", "missing")
	if err := e.runStreamed(ctx, checkout, logs, cmdString("docker", args), "docker", args...); err != nil {
		logs.step(LogPhaseDeploy, "the pull did not finish; up pulls what is still missing")
	}
}

// swapCompose scales the service to two, the second built from the new config, and swaps that one in.
func (e *ShellExecutor) swapCompose(ctx context.Context, req DeployRequestedEvent, checkout string, logs *logStream, s composeSwap) error {
	// One an earlier swap left, stopped or never started, would otherwise be started as the second container, as it was made then.
	e.removeNewReplicas(ctx, req.StackSlug, s)
	args := upArgs(req, "--no-deps", "--no-recreate", "--scale", s.service+"=2", s.service)
	if err := e.runStreamed(ctx, checkout, logs, "start new: "+cmdString("docker", args), "docker", args...); err != nil {
		e.removeNewReplicas(ctx, req.StackSlug, s)
		return err
	}
	var next string
	for _, c := range e.serviceContainers(ctx, req.StackSlug, s.service) {
		if c != s.old {
			next = c
		}
	}
	if next == "" {
		// A cancel during the listing hides a container that did start.
		e.removeNewReplicas(ctx, req.StackSlug, s)
		return fmt.Errorf("start new %s: compose started no second container", s.service)
	}
	defer e.noteSwap(ctx, req.StackSlug, s.old, next)()
	return e.swapIn(ctx, logs, next, s.old)
}

// removeNewReplicas drops every container of the service but the old one, whether it runs or not.
func (e *ShellExecutor) removeNewReplicas(ctx context.Context, project string, s composeSwap) {
	listCtx, cancel := cleanupCtx(ctx)
	defer cancel()
	for _, c := range e.serviceContainers(listCtx, project, s.service, "--all") {
		if c != s.old {
			e.removeContainer(ctx, c)
		}
	}
}

// composeHasHealthcheck reads the service's own healthcheck, which also turns the image's off, else the image's.
func (e *ShellExecutor) composeHasHealthcheck(ctx context.Context, svc composeService, image string) bool {
	if svc.Healthcheck != nil {
		return svc.Healthcheck.present()
	}
	return e.imageHasHealthcheck(ctx, image)
}

// composeUnchanged says whether container already runs the service's current config and image, which `up` leaves alone.
func (e *ShellExecutor) composeUnchanged(ctx context.Context, req DeployRequestedEvent, checkout, service, container, image string) bool {
	hash, err := e.outputIn(ctx, checkout, "docker", composeArgs(req, "config", "--hash", service)...)
	if err != nil {
		return false
	}
	want := strings.Fields(hash)
	if len(want) != 2 {
		return false
	}
	imageID, err := e.output(ctx, "docker", "image", "inspect", "--format", "{{.Id}}", image)
	if err != nil {
		return false
	}
	got, err := e.output(ctx, "docker", "inspect", "--format", `{{index .Config.Labels "com.docker.compose.config-hash"}} {{.Image}}`, container)
	return err == nil && got == want[1]+" "+imageID
}
