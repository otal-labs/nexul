package runner

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/coder/websocket"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/version"
)

// lastWithoutStackStop is the newest release whose runner does not know stack_stop.
const lastWithoutStackStop = lastWithout0126

// leftFormat is what StopLeft reads of each running container: whose it says it is, and when it was made.
const leftFormat = `{{.ID}}|{{.Names}}|{{.CreatedAt}}|{{.Label "` + stackLabel + `"}}|{{.Label "` + composeProjectLabel + `"}}|{{.Label "` + composeServiceLabel + `"}}|{{.Label "com.docker.compose.oneoff"}}|{{.Label "com.docker.compose.project.working_dir"}}`

type leftContainer struct {
	id, name, service string
	compose, ours     bool
}

// DockerID implements Executor.DockerID: it tells one Docker from another, whatever the machines are called.
func (e *ShellExecutor) DockerID(ctx context.Context) (string, error) {
	return e.output(ctx, "docker", "info", "--format", "{{.ID}}")
}

// StopLeft implements Executor.StopLeft: it stops what a stack that moved away left running, removes nothing, and says what it
// did (ADR 0593). A container that does not show that Nexul started it for the stack before the move goes on running.
func (e *ShellExecutor) StopLeft(ctx context.Context, slug string, olderThan time.Duration) (string, error) {
	all, err := e.leftContainers(ctx, slug, olderThan)
	if err != nil {
		return "", err
	}
	var runs, services, stopped, others []string
	foreign := map[string]bool{}
	for _, c := range all {
		if !c.ours {
			others, foreign[c.service] = append(others, c.name), true
		}
	}
	for _, c := range all {
		switch {
		case !c.ours:
			continue
		case !c.compose:
			runs = append(runs, c.id)
		case foreign[c.service]:
			others = append(others, c.name)
			continue
		case !slices.Contains(services, c.service):
			services = append(services, c.service)
		}
		stopped = append(stopped, c.name)
	}
	if len(services) > 0 {
		err = e.cmd(ctx, "", discardLog, "docker", append([]string{"compose", "-p", slug, "stop"}, services...)...)
	}
	if len(runs) > 0 {
		err = errors.Join(err, e.cmd(ctx, "", discardLog, "docker", append([]string{"stop"}, runs...)...))
	}
	if err != nil {
		return "", err
	}
	var said []string
	if len(stopped) > 0 {
		said = append(said, "stopped "+strings.Join(stopped, ", ")+"; nothing was removed")
	}
	if len(others) > 0 {
		said = append(said, "left running, since Nexul did not start them for this stack before it moved: "+strings.Join(others, ", "))
	}
	return strings.Join(said, "; "), nil
}

// leftContainers lists the running containers that have the stack's name in one way or another.
func (e *ShellExecutor) leftContainers(ctx context.Context, slug string, olderThan time.Duration) ([]leftContainer, error) {
	out, err := e.output(ctx, "docker", "ps", "--no-trunc", "--format", leftFormat)
	if err != nil {
		return nil, err
	}
	var left []leftContainer
	for line := range strings.Lines(out) {
		f := strings.SplitN(strings.TrimSpace(line), "|", 8)
		if len(f) != 8 {
			continue
		}
		name, stack, project := f[1], f[3], f[4]
		if name != slug && stack != slug && project != slug {
			continue
		}
		c := leftContainer{id: f[0], name: name, service: f[5], compose: project != "", ours: stack == slug}
		if c.compose {
			// Compose names the folder it was started from, and only Nexul starts a stack from its own.
			c.ours = project == slug && f[6] != "True" && strings.Contains(filepath.ToSlash(f[7])+"/", "/stacks/"+slug+"/")
		}
		c.ours = c.ours && madeBefore(f[2], olderThan)
		left = append(left, c)
	}
	return left, nil
}

// madeBefore reports whether a container is older than age by the host's own clock; one whose time can't be read is not.
func madeBefore(created string, age time.Duration) bool {
	const layout = "2006-01-02 15:04:05 -0700"
	if len(created) < len(layout) {
		return false
	}
	at, err := time.Parse(layout, created[:len(layout)])
	return err == nil && time.Since(at) > age
}

// startStackStop answers a stack_stop. Without the Docker of the machine the stack moved to it only says which one this is, and
// on that very Docker it stops nothing: the containers there are the new ones.
func (c *Client) startStackStop(ctx context.Context, conn *websocket.Conn, f Frame) {
	reply := func(answer Frame, err error) {
		answer.Type, answer.ID = FrameStackStopResult, f.ID
		if err != nil {
			c.log.Warn("stack stop failed", "slug", f.StackSlug, "error", err)
			answer.Error = err.Error()
		}
		c.sendFrame(ctx, conn, answer)
	}
	stop := func() {
		work, cancel := context.WithTimeout(context.WithoutCancel(ctx), stackSleepTimeout)
		defer cancel()
		here, err := c.cfg.Executor.DockerID(work)
		if err == nil && here == "" {
			err = errors.New("docker did not say which Docker it is")
		}
		if err != nil || f.DockerID == "" || f.DockerID == here {
			reply(Frame{DockerID: here}, err)
			return
		}
		said, err := c.cfg.Executor.StopLeft(work, f.StackSlug, time.Duration(f.OlderThanSeconds)*time.Second)
		reply(Frame{DockerID: here, Log: said}, err)
	}
	refuse := func(err error) { reply(Frame{}, err) }
	if f.DockerID != "" {
		c.inTurn(f, refuse, stop)
		return
	}
	go func() {
		defer c.contained(f, func(msg string) { refuse(errors.New(msg)) })
		stop()
	}()
}

// ---- server side ----

// StopLeft has the runner on from stop what the stack slug left there before it moved to the machine to, age ago, and returns
// what the runner says it did, "" when nothing ran.
func (h *Handler) StopLeft(ctx context.Context, from, to, slug string, age time.Duration) (string, error) {
	now, err := h.askStackStop(ctx, to, Frame{StackSlug: slug})
	if err != nil {
		return "", err
	}
	left, err := h.askStackStop(ctx, from, Frame{StackSlug: slug, DockerID: now.DockerID, OlderThanSeconds: int64(age / time.Second)})
	if err != nil {
		return "", err
	}
	if left.DockerID == now.DockerID {
		return "nothing was stopped, since it is the same Docker as " + to, nil
	}
	return left.Log, nil
}

func (h *Handler) askStackStop(ctx context.Context, machine string, f Frame) (Frame, error) {
	c := h.connOnMachine(machine)
	if c == nil || c.version == "" || !version.Newer(c.version, lastWithoutStackStop) {
		return Frame{}, fmt.Errorf("%w: no runner on %s that can do it is connected", apperrs.ErrConflict, machine)
	}
	f.Type = FrameStackStop
	if err := f.Validate(); err != nil {
		return Frame{}, err
	}
	answer, err := h.ask(ctx, c, f, stackSleepTimeout+15*time.Second)
	if err != nil {
		return Frame{}, fmt.Errorf("%s on %s: %w", f.Type, machine, err)
	}
	if answer.Error != "" {
		return Frame{}, fmt.Errorf("%w: %s", apperrs.ErrConflict, answer.Error)
	}
	if answer.DockerID == "" {
		return Frame{}, fmt.Errorf("%w: the runner on %s did not say which Docker it uses", apperrs.ErrConflict, machine)
	}
	return answer, nil
}
