package runner

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/otal-labs/nexul/internal/platform/containerlog"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/shelljob"
	"github.com/otal-labs/nexul/internal/platform/version"
)

const (
	// MaxContainerRuns is how many commands one runner runs in its containers at a time.
	MaxContainerRuns = 20
	// ContainerRunLines is how many of a command's last output lines the runner sends back.
	ContainerRunLines = 200
	// containerCommandLines is ContainerRunLines for a command a person or an agent runs and reads back at once.
	containerCommandLines = 2000
	// containerKillTimeout is how long stopping a command inside its container may take.
	containerKillTimeout = 10 * time.Second
	// lastWithoutContainerRun is the newest release whose runner does not answer container_run.
	lastWithoutContainerRun = lastWithout0124
)

// containerRunScript prints the command's process id before it becomes the command: killing `docker exec` leaves what it
// started running, so stopping a command takes its id inside the container. The id leads a process group of its own.
const containerRunScript = `echo "$$"; exec sh -c "$0"`

// ---- runner side ----

// startContainerRun runs one container_run in its own goroutine; a dropped connection or a stopping runner stops it, which
// the runner waits for so that nothing is left behind in the container.
func (c *Client) startContainerRun(ctx context.Context, conn *websocket.Conn, f Frame) {
	send := func(fr Frame) { c.sendFrame(ctx, conn, fr) }
	if off := c.shellOff(); f.Switched && off != "" {
		send(Frame{Type: FrameShellResult, ID: f.ID, Status: ShellStatusRefused, Error: off})
		return
	}
	jobCtx, cancel := context.WithCancel(ctx)
	c.shellMu.Lock()
	if len(c.containerRuns) >= MaxContainerRuns {
		c.shellMu.Unlock()
		cancel()
		send(Frame{Type: FrameShellResult, ID: f.ID, Status: ShellStatusRefused, Error: fmt.Sprintf("this runner already runs %d commands in containers", MaxContainerRuns)})
		return
	}
	c.containerRuns[f.ID] = cancel
	c.shellMu.Unlock()
	c.streams.Go(func() {
		defer c.shellFinished(f.ID)
		defer c.contained(f, func(msg string) {
			send(Frame{Type: FrameShellResult, ID: f.ID, Status: ShellStatusFailed, Error: msg})
		})
		send(c.cfg.Executor.RunInContainer(jobCtx, f, send))
	})
}

// RunInContainer runs f's command in a running container, as that container's own user and with its environment, whose
// values are hidden in what it prints. It sends the last lines once the command ends and returns how it ended.
func (e *ShellExecutor) RunInContainer(ctx context.Context, f Frame, send func(Frame)) Frame {
	result := Frame{Type: FrameShellResult, ID: f.ID, Status: ShellStatusFailed}
	// By its id from here on: a deploy can give the name to a new container while the command runs or is stopped.
	in, err := startedContainer(ctx, e.output, f.Container, f.StackSlug)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	mask, err := e.containerEnvMask(ctx, in.id)
	if err != nil {
		result.Error = fmt.Sprintf("the container %s was not found", f.Container)
		return result
	}
	timeout := time.Duration(f.TimeoutSeconds) * time.Second
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out := &runTail{mask: mask, keep: ContainerRunLines}
	if f.Switched {
		out.keep = containerCommandLines
	}
	stdout := &lineSplitter{emit: out.stdout}
	stderr := &lineSplitter{emit: func(line string) { out.add(LogStreamStderr, line) }}
	err = e.streams(runCtx, stdout, stderr, "docker", "exec", in.id, "sh", "-c", containerRunScript, f.Script)
	stdout.flush()
	stderr.flush()
	pid, lines, dropped := out.end()
	result.Truncated = dropped
	if runCtx.Err() != nil {
		e.killInContainer(ctx, in, pid)
	}
	batch := &containerLogStream{id: f.ID, send: send, frame: FrameShellOutput}
	for _, line := range lines {
		batch.addLine(line)
	}
	batch.close()
	if ctx.Err() != nil {
		result.Status = ShellStatusCancelled
		return result
	}
	if runCtx.Err() != nil {
		result.Status, result.Error = ShellStatusTimedOut, fmt.Sprintf("stopped after %s", timeout)
		return result
	}
	var exit *exec.ExitError
	exited := errors.As(err, &exit)
	if err == nil {
		result.Status = ShellStatusSucceeded
		return result
	}
	// err names the whole command, which may hold a secret, so none of it leaves this function.
	if !exited {
		e.log.Warn("a command in a container could not be run", "container", f.Container, "error", errors.Unwrap(err))
		result.Error = "the runner could not run Docker"
		return result
	}
	if pid == 0 {
		result.Error = "the command did not start in the container; its output says why"
		return result
	}
	result.ExitCode = exit.ExitCode()
	return result
}

// killInContainer kills the process group pid leads inside container; ctx may already have ended, which is why it is
// killed at all.
func (e *ShellExecutor) killInContainer(ctx context.Context, in containerStart, pid int) {
	if pid == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), containerKillTimeout)
	defer cancel()
	now, err := startedContainer(ctx, e.output, in.id, "")
	if err != nil {
		e.log.Warn("could not look for a command to stop in its container", "container", in.id, "error", err)
		return
	}
	if now != in {
		return
	}
	run := func(args ...string) error {
		_, err := e.output(ctx, "docker", args...)
		return err
	}
	kill := "kill -KILL -" + strconv.Itoa(pid) // busybox takes "--" for a process and calls the stop failed
	err = cleanUpIn(run, in, "", kill)
	if errors.Is(err, errNoContainerShell) {
		// The sh on the image's PATH, which started the command as this same user.
		err = run("exec", in.id, "sh", "-c", kill)
	}
	if err != nil {
		e.log.Warn("could not stop a command in its container", "container", in.id, "error", err)
	}
}

// runTail keeps a command's process id, its first line, and then its last keep lines.
type runTail struct {
	mask *containerlog.Mask
	keep int

	mu      sync.Mutex
	started bool
	pid     int
	dropped bool
	lines   []ContainerLogLine
}

func (t *runTail) stdout(line string) {
	t.mu.Lock()
	pid, err := strconv.Atoi(line)
	named := !t.started && err == nil
	if named {
		t.pid = pid
	}
	t.started = true
	t.mu.Unlock()
	// Docker prints why it could not start the command where the process id would be.
	if !named {
		t.add(LogStreamStdout, line)
	}
}

func (t *runTail) add(stream, line string) {
	l := ContainerLogLine{TS: time.Now().UTC().Format(time.RFC3339Nano), Stream: stream, Line: headString(t.mask.Replace(line), logLineMaxBytes)}
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.lines) == t.keep {
		t.lines, t.dropped = t.lines[1:], true
	}
	t.lines = append(t.lines, l)
}

func (t *runTail) end() (pid int, lines []ContainerLogLine, dropped bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.pid, t.lines, t.dropped
}

// ---- server side ----

// RunInContainer sends run to a runner on machine, to run in in; sink gets its last lines and then its end, which a
// dropped connection also ends. The machine's commands switch is not asked: this reaches only a container the caller
// may already deploy.
func (h *Handler) RunInContainer(ctx context.Context, in shelljob.Container, run shelljob.Run, sink shelljob.Sink) error {
	machine := in.Machine
	c := h.connOnMachine(machine)
	if c == nil {
		return apperrs.Retryable(fmt.Errorf("no runner on %s is connected", machine))
	}
	if c.version == "" || !version.Newer(c.version, lastWithoutContainerRun) {
		return fmt.Errorf("%w: the runner on %s is too old to run jobs; it updates itself, then the next run goes through", apperrs.ErrConflict, machine)
	}
	return h.subscribeShell(ctx, c, Frame{
		Type: FrameContainerRun, ID: run.ID, Container: in.Name, StackSlug: in.StackSlug, Script: run.Command, TimeoutSeconds: int(run.Timeout / time.Second),
	}, sink)
}
