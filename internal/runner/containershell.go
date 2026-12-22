package runner

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/shelljob"
	"github.com/otal-labs/nexul/internal/platform/version"
)

const (
	// containerShellWait is how long Docker may take to start a container's shell, under streamTTL so the reason still arrives.
	containerShellWait = 8 * time.Second
	// containerShellOrphan ends a bash left at its prompt by a runner that was killed outright, in seconds, past
	// shelljob.TerminalIdle so it never ends one the server still holds.
	containerShellOrphan = 35 * 60
	// containerShellMark is the variable everything started in a container's terminal inherits, set to the terminal's id.
	containerShellMark = "NEXUL_TERMINAL"
	// maxDockerComplaint bounds what is read of Docker's reason for not starting a shell.
	maxDockerComplaint = 4 << 10
)

// containerShellScript prints the shell's process id, which leads the terminal's session, then becomes bash or sh. It is
// no login shell: /etc/profile would replace the PATH the image set.
const containerShellScript = `echo "$$"; command -v bash >/dev/null 2>&1 && exec bash; exec sh`

// containerShellEnd kills what the terminal $0 left in its container: every process in its session, $1 or "-" when it is
// not known, and every one that carries its mark, which finds what left the session. An interactive shell gives each
// job a process group of its own, so killing the shell's group is not enough. It fails while something is left.
const containerShellEnd = `id=$0 s=$1
for round in 1 2 3; do
  left=
  marked=$(grep -ls "` + containerShellMark + `=$id" /proc/[0-9]*/environ)
  for d in /proc/[0-9]*; do
    p=${d#/proc/}
    read -r stat < "$d/stat" || continue
    set -- ${stat##*) }
    [ "$1" = Z ] && continue
    case "$4 $marked" in "$s "*|*"$d/environ"*) ;; *) continue ;; esac
    left=1
    [ "$p" = "$s" ] || kill -s KILL "$p"
  done
  [ "$left" ] || exit 0
  [ "$s" = - ] || kill -s KILL "$s"
done 2>/dev/null
exit 1`

// ---- runner side ----

// containerStart is one run of a container. A deploy gives its name to another container, and a restart its process ids to
// other processes, so whatever is stopped in it later is stopped only while both still match.
type containerStart struct{ id, at string }

func startedContainer(ctx context.Context, name string) (containerStart, error) {
	out, err := exec.CommandContext(ctx, "docker", "container", "inspect", "--format", "{{.Id}} {{.State.StartedAt}} {{.State.Running}}", name).CombinedOutput()
	said := strings.TrimSpace(string(out))
	var exit *exec.ExitError
	if errors.As(err, &exit) && strings.Contains(strings.ToLower(said), "no such container") {
		return containerStart{}, fmt.Errorf("the container %s was not found", name)
	}
	if err != nil {
		return containerStart{}, fmt.Errorf("Docker did not answer for the container %s", name) //nolint:staticcheck // the runner's sentence to a person, starting with a name
	}
	f := strings.Fields(said)
	if len(f) != 3 || f[2] != "true" {
		return containerStart{}, fmt.Errorf("the container %s is not running", name)
	}
	return containerStart{id: f[0], at: f[1]}, nil
}

// startContainerPty starts a shell inside f's container on a pseudo-terminal of f's size, as the container's own user and
// with its environment.
func (c *Client) startContainerPty(ctx context.Context, f Frame) (*ptyTerminal, error) {
	ctx, cancel := context.WithTimeout(ctx, containerShellWait)
	defer cancel()
	in, err := startedContainer(ctx, f.Container)
	if err != nil {
		return nil, err
	}
	t, err := startPtyCommand(f, "docker", "exec", "-it", "-e", "TERM=xterm-256color", "-e", "TMOUT="+strconv.Itoa(containerShellOrphan),
		"-e", containerShellMark+"="+f.ID, in.id, "sh", "-c", containerShellScript)
	if err != nil {
		return nil, errors.New("the runner could not run Docker")
	}
	late := context.AfterFunc(ctx, func() {
		defer logging.Recover(c.log, "container terminal start")
		killTerminal(t.cmd.Process.Pid)
	})
	out := bufio.NewReader(t.pty)
	first, _ := out.ReadString('\n') //nolint:errcheck // a shell that never started is told by what was read
	first = strings.TrimSpace(first)
	session := first
	if _, err := strconv.Atoi(first); err != nil {
		session = "-"
	}
	inTime := late()
	if session != "-" || !inTime {
		// Out of time, Docker may still start it now that nobody waits for it.
		t.end = func() { c.endContainerShell(context.WithoutCancel(ctx), in, f, session) }
	}
	if session != "-" && inTime {
		t.out = out
		t.gone = func() string { return containerGone(context.WithoutCancel(ctx), in, f.Container) }
		return t, nil
	}
	rest, _ := io.ReadAll(io.LimitReader(out, maxDockerComplaint)) //nolint:errcheck // a terminal ends in an error once its command does
	t.close()
	_ = t.cmd.Wait() //nolint:errcheck // killed above; this only collects it
	if !inTime {
		return nil, fmt.Errorf("Docker opened no shell in the container %s within %s", f.Container, containerShellWait) //nolint:staticcheck // the runner's sentence to a person, starting with a name
	}
	return nil, errors.New(noContainerShell(f.Container, first+" "+strings.TrimSpace(string(rest))))
}

// containerGone says that the container a shell ran in stopped or started again, "" while it runs on. Docker reports a
// container down a moment after the processes in it.
func containerGone(ctx context.Context, in containerStart, name string) string {
	ctx, cancel := context.WithTimeout(ctx, containerKillTimeout)
	defer cancel()
	for range 5 {
		if now, err := startedContainer(ctx, in.id); err != nil || now != in {
			return "the container " + name + " stopped, which ended its shell; a deploy may have replaced it"
		}
		time.Sleep(100 * time.Millisecond)
	}
	return ""
}

// noContainerShell is why Docker started no shell in container, from what it printed.
func noContainerShell(container, said string) string {
	if strings.Contains(said, `exec: "sh"`) || strings.Contains(said, "exec sh:") {
		return fmt.Sprintf("the image of the container %s has no shell, so no terminal can open in it", container)
	}
	said = strings.Join(strings.Fields(said), " ")
	if len(said) > 300 {
		said = strings.ToValidUTF8(said[:300], "") + "…"
	}
	return fmt.Sprintf("no shell started in the container %s: %s", container, said)
}

// endContainerShell kills what f's terminal left in its container, whose own user cannot kill what a sudo started, so
// what is left then goes as root. A container that stopped or started again since took it along.
func (c *Client) endContainerShell(ctx context.Context, in containerStart, f Frame, session string) {
	ctx, cancel := context.WithTimeout(ctx, 2*containerKillTimeout)
	defer cancel()
	if now, err := startedContainer(ctx, in.id); err != nil || now != in {
		return
	}
	var err error
	for _, as := range [][]string{nil, {"-u", "0"}} {
		args := append(append([]string{"exec"}, as...), in.id, "sh", "-c", containerShellEnd, f.ID, session)
		if err = exec.CommandContext(ctx, "docker", args...).Run(); err == nil {
			return
		}
	}
	c.log.Warn("could not end everything a terminal started in its container", "container", f.Container, "terminal", f.ID, "error", err)
}

// holdContainerShell keeps an update from replacing this process while a terminal is open in a container: a process that
// is replaced cannot end what the terminal started. The returned function lets go.
func (c *Client) holdContainerShell(id string) func() {
	c.shellMu.Lock()
	c.containerShells[id] = struct{}{}
	c.shellMu.Unlock()
	return func() { c.shellFinished(id) }
}

// ---- server side ----

// ContainerRunner is the connected runner on machine a terminal or a command in one of its containers goes to, "" when
// there is none: one that can take it before one whose own switch is off, and that before one that is too old.
func (h *Handler) ContainerRunner(machine string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	best, bestRank := "", -1
	for id, c := range h.conns {
		if c.personal || c.machine != machine {
			continue
		}
		rank := 0
		if c.knowsContainerShell() {
			rank = 1
		}
		if rank == 1 && c.shell == ShellOn {
			rank = 2
		}
		if rank > bestRank || (rank == bestRank && id < best) {
			best, bestRank = id, rank
		}
	}
	return best
}

func (c *runnerConn) knowsContainerShell() bool {
	return c.version != "" && version.Newer(c.version, lastWithoutContainerShell)
}

// containerShellConn is runnerID's connection when it can open a shell in a container. An older runner is refused here and
// never asked: it must not take a container for its own machine.
func (h *Handler) containerShellConn(runnerID string) (*runnerConn, error) {
	h.mu.Lock()
	c := h.conns[runnerID]
	h.mu.Unlock()
	if c == nil || c.personal {
		return nil, apperrs.Retryable(fmt.Errorf("runner %s is not connected", runnerID))
	}
	if !c.knowsContainerShell() {
		return nil, fmt.Errorf("%w: the runner %s is too old to run anything in a container for a person; it updates itself, then try again", apperrs.ErrConflict, c.name)
	}
	return c, nil
}

// OpenContainerTerminal opens a terminal inside container on runnerID's machine.
func (h *Handler) OpenContainerTerminal(ctx context.Context, runnerID, id, container string, size shelljob.TerminalSize) (shelljob.TerminalStream, error) {
	c, err := h.containerShellConn(runnerID)
	if err != nil {
		return nil, err
	}
	return h.sendTerminalOpen(ctx, c, Frame{Type: FrameContainerTerminal, ID: id, Container: container, Cols: size.Cols, Rows: size.Rows})
}

// RunContainerShell sends a person's command to runnerID, to run in container under the runner's own commands switch.
func (h *Handler) RunContainerShell(ctx context.Context, runnerID, container string, run ShellRun, sink ShellSink) error {
	c, err := h.containerShellConn(runnerID)
	if err != nil {
		return err
	}
	return h.subscribeShell(ctx, c, Frame{
		Type: FrameContainerRun, ID: run.ID, Container: container, Script: run.Script, TimeoutSeconds: int(run.Timeout / time.Second), Switched: true,
	}, sink)
}
