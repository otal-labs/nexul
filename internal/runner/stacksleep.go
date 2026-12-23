package runner

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/coder/websocket"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/version"
)

const (
	// lastWithoutStackSleep is the newest release whose runner answers neither stack_sleep nor stack_wake, and drops a route's middlewares.
	lastWithoutStackSleep = lastWithout0124
	// routesSettle is what a gateway's Traefik may take to act on a changed route: it reloads at most every two seconds.
	routesSettle = 3 * time.Second
	// stackSleepTimeout bounds a stop, which gives each container ten seconds, and stackWakeTimeout a start with its healthchecks.
	stackSleepTimeout = 2 * time.Minute
	stackWakeTimeout  = 3 * time.Minute
	// portWait is how long a woken service without a healthcheck may take to listen before it is taken for up.
	portWait      = 45 * time.Second
	readyEvery    = 500 * time.Millisecond
	healthFormat  = "{{.State.Running}} {{if .State.Health}}{{.State.Health.Status}}{{end}}"
	healthWaiting = "true starting"
)

// SleepStack implements Executor.SleepStack: it stops the stack's containers and removes none, so what they hold stays.
func (e *ShellExecutor) SleepStack(ctx context.Context, slug, strategy string) error {
	if strategy == "compose" {
		return e.cmd(ctx, "", discardLog, "docker", "compose", "-p", slug, "stop")
	}
	return e.cmd(ctx, "", discardLog, "docker", "stop", slug)
}

// WakeStack implements Executor.WakeStack: it starts the stack's containers again and returns once the services behind
// upstreams (container:port) answer their gateway, so nobody is sent to an app that is still booting.
func (e *ShellExecutor) WakeStack(ctx context.Context, f Frame) error {
	start := []string{"start", f.StackSlug}
	if f.Strategy == "compose" {
		start = []string{"compose", "-p", f.StackSlug, "start"}
	}
	if err := e.cmd(ctx, "", discardLog, "docker", start...); err != nil {
		return err
	}
	for _, up := range f.Upstreams {
		e.awaitUpstream(ctx, f.GatewayContainer, up)
	}
	return nil
}

// awaitUpstream waits for a container's healthcheck to settle, then for its port to accept a connection from the gateway.
// One that comes up broken is let through: what it answers says more than a page that waits for it.
func (e *ShellExecutor) awaitUpstream(ctx context.Context, gateway, upstream string) {
	container, port, err := net.SplitHostPort(upstream)
	if err != nil {
		return
	}
	for {
		state, err := e.output(ctx, "docker", "inspect", "--format", healthFormat, container)
		if err != nil || state != healthWaiting || pause(ctx, readyEvery) != nil {
			break
		}
	}
	listening, cancel := context.WithTimeout(ctx, portWait)
	defer cancel()
	for gateway != "" && e.cmd(listening, "", discardLog, "docker", "exec", gateway, "nc", "-z", "-w", "1", container, port) != nil {
		if pause(listening, readyEvery) != nil {
			return
		}
	}
}

func pause(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// startSleepOrWake runs a stack_sleep or stack_wake in the stack's turn; a deploy at work leaves the stack awake.
func (c *Client) startSleepOrWake(ctx context.Context, f Frame, reply func(error)) {
	c.inTurn(f, reply, func() { reply(c.sleepOrWake(ctx, f)) })
}

// inTurn runs fn in turn with the stack's other work, so a stop never lands on what a deploy just started. It is refused while
// a deploy of the stack is at work.
func (c *Client) inTurn(f Frame, refuse func(error), fn func()) {
	c.mu.Lock()
	if c.job != nil && c.jobSlug == f.StackSlug {
		c.mu.Unlock()
		refuse(errors.New("a deploy of the stack is running"))
		return
	}
	own, done := c.stackDone[f.StackSlug], make(chan struct{})
	c.stackDone[f.StackSlug] = done
	c.mu.Unlock()
	c.work("runner "+string(f.Type), done, func() {
		defer c.contained(f, func(msg string) { refuse(errors.New(msg)) })
		awaitJob(own)
		fn()
	})
}

// answerSleepOrWake is the reply startSleepOrWake gives the server.
func (c *Client) answerSleepOrWake(ctx context.Context, conn *websocket.Conn, f Frame) func(error) {
	return func(err error) {
		answer := Frame{Type: FrameStackSleepResult, ID: f.ID}
		if err != nil {
			c.log.Warn("stack sleep or wake failed", "type", f.Type, "slug", f.StackSlug, "error", err)
			answer.Error = err.Error()
		}
		c.sendFrame(ctx, conn, answer)
	}
}

func (c *Client) sleepOrWake(ctx context.Context, f Frame) error {
	// Halfway through, a dropped connection must not leave half a stack running.
	work, cancel := context.WithTimeout(context.WithoutCancel(ctx), stackWakeTimeout)
	defer cancel()
	if f.Type == FrameStackWake {
		return c.cfg.Executor.WakeStack(work, f)
	}
	if err := pause(work, c.routesSettle); err != nil {
		return err
	}
	return c.cfg.Executor.SleepStack(work, f.StackSlug, f.Strategy)
}

// ---- server side ----

// CanSleepOn reports whether a runner connected on machine stops and starts stacks on request.
func (h *Handler) CanSleepOn(machine string) bool {
	return h.connThatSleeps(machine) != nil
}

func (h *Handler) connThatSleeps(machine string) *runnerConn {
	c := h.connOnMachine(machine)
	if c == nil || c.version == "" || !version.Newer(c.version, lastWithoutStackSleep) {
		return nil
	}
	return c
}

// SleepStack has the machine's runner stop the stack's containers, and returns once they are stopped.
func (h *Handler) SleepStack(ctx context.Context, machine, slug, strategy string) error {
	return h.askSleep(ctx, machine, Frame{Type: FrameStackSleep, StackSlug: slug, Strategy: strategy}, stackSleepTimeout)
}

// WakeStack has the machine's runner start the stack's containers, and returns once each upstream answers gateway.
func (h *Handler) WakeStack(ctx context.Context, machine, slug, strategy, gateway string, upstreams []string) error {
	return h.askSleep(ctx, machine, Frame{Type: FrameStackWake, StackSlug: slug, Strategy: strategy, GatewayContainer: gateway, Upstreams: upstreams}, stackWakeTimeout)
}

func (h *Handler) askSleep(ctx context.Context, machine string, f Frame, timeout time.Duration) error {
	c := h.connThatSleeps(machine)
	if c == nil {
		return fmt.Errorf("%w: no runner on %s that can stop and start a stack is connected", apperrs.ErrConflict, machine)
	}
	if err := f.Validate(); err != nil {
		return err
	}
	answer, err := h.ask(ctx, c, f, timeout+15*time.Second)
	if errors.Is(err, errRunnerGone) {
		return fmt.Errorf("%w: the runner on %s disconnected before it answered", apperrs.ErrConflict, machine)
	}
	if err != nil {
		return fmt.Errorf("%s on %s: %w", f.Type, machine, err)
	}
	if answer.Error != "" {
		return fmt.Errorf("%w: %s", apperrs.ErrConflict, answer.Error)
	}
	return nil
}
