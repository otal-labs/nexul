package runner

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/shelljob"
	"github.com/otal-labs/nexul/internal/platform/version"
)

const (
	// lastWithoutContainerShell is the newest release whose runner knows neither container_terminal nor a container_run that asks
	// its own commands switch.
	lastWithoutContainerShell = lastWithout0125
	// containerShellWait is how long Docker may take to start a container's shell, under streamTTL so the reason still arrives.
	containerShellWait = 8 * time.Second
	// containerDetachKeys stands in for Docker's own way out of a terminal, Ctrl+P and Ctrl+Q, which the shell uses: it can't
	// be switched off, and holds its first key back until the next.
	containerDetachKeys = "ctrl-^,ctrl-@,ctrl-^,ctrl-@"
	// containerShellOrphan ends a bash left at its prompt by a runner that was killed outright, in seconds, past
	// shelljob.TerminalIdle so it never ends one the server still holds.
	containerShellOrphan = 35 * 60
	// containerShellMark is the variable everything started in a container's terminal inherits, set to the terminal's id.
	containerShellMark = "NEXUL_TERMINAL"
	// maxDockerComplaint bounds what is read of Docker's reason for not starting a shell.
	maxDockerComplaint = 4 << 10
)

// containerShellScript prints the shell's process id, which leads the terminal's session, then becomes bash or
// stays the shell that runs it, $0, both by path as containerShells are. It is no login shell: /etc/profile would replace the
// PATH the image set.
const containerShellScript = `echo "$$"; for b in /bin/bash /usr/bin/bash /usr/local/bin/bash; do [ -x "$b" ] && exec "$b"; done; exec "$0"`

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

// containerShells are where a container's shell is looked for, by path: what ends a terminal may run as root, and a folder
// on an image's PATH may be writable by the app in it. The second is where images with debugging tools only keep it.
var containerShells = []string{"/bin/sh", "/busybox/sh"}

// cleanUpEnv is what a clean-up runs with in place of the image's: where its commands are found, and nothing loaded into them.
var cleanUpEnv = []string{"-e", "PATH=/usr/sbin:/usr/bin:/sbin:/bin:/busybox", "-e", "LD_PRELOAD=", "-e", "LD_LIBRARY_PATH="}

// cleanUpIn runs script by a shell inside in, as user or the container's own when it is "". It is errNoContainerShell when
// none of containerShells is in the image.
func cleanUpIn(run func(args ...string) error, in containerStart, user, script string, args ...string) error {
	for _, sh := range containerShells {
		exe := append([]string{"exec"}, cleanUpEnv...)
		if user != "" {
			exe = append(exe, "-u", user)
		}
		err := run(append(append(exe, in.id, sh, "-c", script), args...)...)
		if err == nil || !lacksShell(err.Error(), sh) {
			return err
		}
	}
	return errNoContainerShell
}

// lacksShell reports whether said is Docker's answer for an image without sh.
func lacksShell(said, sh string) bool {
	return strings.Contains(said, `exec: "`+sh+`"`)
}

// containerStart is one run of a container. A deploy gives its name to another container, and a restart its process ids to
// other processes, so whatever is stopped in it later is stopped only while both still match.
type containerStart struct{ id, at string }

// startedFormat is a container's id, start, whether it runs, and its labels, which say whose it is.
const startedFormat = `{{.Id}}|{{.State.StartedAt}}|{{.State.Running}}|{{json .Config.Labels}}`

type dockerOutput func(ctx context.Context, name string, args ...string) (string, error)

// startedContainer looks a running container up, by name or id, and refuses one that is not the stack's of slug, when given.
func startedContainer(ctx context.Context, docker dockerOutput, name, slug string) (containerStart, error) {
	out, err := docker(ctx, "docker", "container", "inspect", "--format", startedFormat, name)
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "no such container") {
		return containerStart{}, fmt.Errorf("the container %s was not found", name)
	}
	if err != nil {
		return containerStart{}, fmt.Errorf("Docker did not answer for the container %s", name) //nolint:staticcheck // the runner's sentence to a person, starting with a name
	}
	f := strings.SplitN(strings.TrimSpace(out), "|", 4)
	if len(f) != 4 || f[2] != "true" {
		return containerStart{}, fmt.Errorf("the container %s is not running", name)
	}
	var labels map[string]string
	if err := json.Unmarshal([]byte(f[3]), &labels); err != nil {
		return containerStart{}, fmt.Errorf("read the labels of the container %s: %w", name, err)
	}
	if slug != "" && !isStacks(labels, name, slug) {
		return containerStart{}, fmt.Errorf("the container %s on this machine is not this stack's by its labels or its name; deploy the stack here, or import the container under its own project", name)
	}
	return containerStart{id: f[0], at: f[1]}, nil
}

// isStacks reports whether a container is the stack's of slug. Its own label decides where there is one. Without, the compose
// project or the name may say so: a gateway of a project is imported under its own name, and a container started before
// the label may carry the project its image was built in.
func isStacks(labels map[string]string, name, slug string) bool {
	if stack := labels[stackLabel]; stack != "" {
		return stackSlugOf(stack) == slug
	}
	return stackSlugOf(labels[composeProjectLabel]) == slug || stackSlugOf(name) == slug
}

var notInSlug = regexp.MustCompile("[^a-z0-9]+")

// stackSlugOf is the slug a stack made or imported from name has: the server's rule, at most a hostname label long.
func stackSlugOf(name string) string {
	s := strings.Trim(notInSlug.ReplaceAllString(strings.ToLower(name), "-"), "-")
	return strings.Trim(s[:min(len(s), 63)], "-")
}

// dockerSays is a docker command's output, and what it complained of as its error.
func dockerSays(ctx context.Context, name string, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, name, args...).Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return "", fmt.Errorf("%w: %s%s", err, out, exit.Stderr)
	}
	return string(out), err
}

// errNoContainerShell is Docker's answer for a shell that is not in the image.
var errNoContainerShell = errors.New("no such shell in the image")

// startContainerPty starts a shell inside f's container on a pseudo-terminal of f's size, as the container's own user and
// with its environment.
func (c *Client) startContainerPty(ctx context.Context, f Frame) (*ptyTerminal, error) {
	ctx, cancel := context.WithTimeout(ctx, containerShellWait)
	defer cancel()
	in, err := startedContainer(ctx, dockerSays, f.Container, f.StackSlug)
	if err != nil {
		return nil, err
	}
	for _, sh := range containerShells {
		t, err := c.openContainerShell(ctx, f, in, sh)
		if !errors.Is(err, errNoContainerShell) {
			return t, err
		}
	}
	return nil, fmt.Errorf("the image of the container %s has no shell, so no terminal can open in it", f.Container)
}

// openContainerShell starts sh in in and reads its process id. What it reads was written in the container, so all of it is
// bounded and read within ctx.
func (c *Client) openContainerShell(ctx context.Context, f Frame, in containerStart, sh string) (*ptyTerminal, error) {
	t, err := startPtyCommand(f, "docker", "exec", "-it", "--detach-keys", containerDetachKeys, "-e", "TERM=xterm-256color",
		"-e", "TMOUT="+strconv.Itoa(containerShellOrphan), "-e", containerShellMark+"="+f.ID, in.id, sh, "-c", containerShellScript, sh)
	if err != nil {
		return nil, errors.New("the runner could not run Docker")
	}
	late := context.AfterFunc(ctx, func() {
		defer logging.Recover(c.log, "container terminal start")
		killTerminal(t.cmd.Process.Pid)
	})
	out := bufio.NewReaderSize(t.pty, maxDockerComplaint)
	line, _ := out.ReadSlice('\n') //nolint:errcheck // a shell that never started is told by what was read
	said := strings.TrimSpace(string(line))
	_, err = strconv.Atoi(said)
	if err == nil && late() {
		t.out = out
		t.end = func() { c.endContainerShell(context.WithoutCancel(ctx), in, f, said) }
		t.gone = func() string { return containerGone(context.WithoutCancel(ctx), in, f.Container) }
		return t, nil
	}
	// Whatever this was, it may have started something, or still do so now that nobody waits for it.
	t.end = func() { c.endContainerShell(context.WithoutCancel(ctx), in, f, "-") }
	rest, _ := io.ReadAll(io.LimitReader(out, maxDockerComplaint)) //nolint:errcheck // a terminal ends in an error once its command does
	inTime := late()
	t.close()
	_ = t.cmd.Wait() //nolint:errcheck // killed above; this only collects it
	said = strings.Join(strings.Fields(said+" "+string(rest)), " ")
	if lacksShell(said, sh) {
		return nil, errNoContainerShell
	}
	if !inTime {
		return nil, fmt.Errorf("no shell opened in the container %s within %s", f.Container, containerShellWait)
	}
	if len(said) > 300 {
		said = strings.ToValidUTF8(said[:300], "") + "…"
	}
	return nil, fmt.Errorf("no shell started in the container %s: %s", f.Container, said)
}

// containerGone says that the container a shell ran in stopped or started again, "" while it runs on. Docker reports a
// container down a moment after the processes in it.
func containerGone(ctx context.Context, in containerStart, name string) string {
	ctx, cancel := context.WithTimeout(ctx, containerKillTimeout)
	defer cancel()
	for range 5 {
		if now, err := startedContainer(ctx, dockerSays, in.id, ""); err != nil || now != in {
			return "the container " + name + " stopped, which ended its shell; a deploy may have replaced it"
		}
		time.Sleep(100 * time.Millisecond)
	}
	return ""
}

// endContainerShell kills what f's terminal left in its container, whose own user cannot kill what a sudo started, so
// what is left then goes as root. A container that stopped or started again since took it along.
func (c *Client) endContainerShell(ctx context.Context, in containerStart, f Frame, session string) {
	ctx, cancel := context.WithTimeout(ctx, 2*containerKillTimeout)
	defer cancel()
	if now, err := startedContainer(ctx, dockerSays, in.id, ""); err != nil || now != in {
		return
	}
	run := func(args ...string) error {
		_, err := dockerSays(ctx, "docker", args...)
		return err
	}
	var err error
	for _, user := range []string{"", "0"} {
		if err = cleanUpIn(run, in, user, containerShellEnd, f.ID, session); err == nil {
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
		if c.personal || c.on() != machine {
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

// OpenContainerTerminal opens a terminal inside in on runnerID's machine.
func (h *Handler) OpenContainerTerminal(ctx context.Context, runnerID, id string, in shelljob.Container, size shelljob.TerminalSize) (shelljob.TerminalStream, error) {
	c, err := h.containerShellConn(runnerID)
	if err != nil {
		return nil, err
	}
	return h.sendTerminalOpen(ctx, c, Frame{Type: FrameContainerTerminal, ID: id, Container: in.Name, StackSlug: in.StackSlug, Cols: size.Cols, Rows: size.Rows})
}

// RunContainerShell sends a person's command to runnerID, to run inside in under the runner's own commands switch.
func (h *Handler) RunContainerShell(ctx context.Context, runnerID string, in shelljob.Container, run shelljob.Run, sink shelljob.Sink) error {
	c, err := h.containerShellConn(runnerID)
	if err != nil {
		return err
	}
	return h.subscribeShell(ctx, c, Frame{
		Type: FrameContainerRun, ID: run.ID, Container: in.Name, StackSlug: in.StackSlug, Script: run.Command, TimeoutSeconds: int(run.Timeout / time.Second), Switched: true,
	}, sink)
}
