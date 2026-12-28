//go:build linux

package runner

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/shelljob"
)

// dockerScript stands in for Docker on PATH: `docker exec` runs on this host as the leader of the terminal's session, and
// killing it leaves what it started running, as in a container.
const dockerScript = `#!/bin/sh
if [ "$1 $2" = "container inspect" ]; then
  name=${5%-id}
  [ "$name" = gone ] && { echo "Error response from daemon: No such container: gone" >&2; exit 1; }
  up=true; [ "$name" = stopped ] && up=false
  echo "$name-id|2026-12-22T10:00:00Z|$up|{}"; exit
fi
echo "$*" >> "$DOCKER_LOG"
shift
while :; do case "$1" in -it) shift ;; --detach-keys) shift 2 ;; -e) export "$2"; shift 2 ;; -u) shift 2 ;; *) break ;; esac; done
[ "$1" = chatty-id ] && { shift; export WRAPPED=1; echo hello; exec "$@"; }
[ "$1$NEXUL_TERMINAL" = "flood-idleft-by-flood" ] && while :; do printf 'xxxxxxxxxxxxxxxx'; done
[ "$1" = scratch-id ] && { echo "OCI runtime exec failed: exec failed: exec: \"$2\": no such file or directory: unknown"; exit 127; }
shift
exec "$@"
`

// withDockerScript puts the stand-in first on PATH and returns the file that names each exec.
func withDockerScript(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "execs")
	t.Setenv("DOCKER_LOG", log)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "docker"), []byte(dockerScript), 0o700)) //nolint:gosec // a script the test runs
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

// TestStartContainerPty_AnImageThatPrintsFirstHoldsNothing: an image's shell can say anything where the process id would
// be, and then stay, or never end its line. The start gives up in time and what it left in the container is ended.
func TestStartContainerPty_AnImageThatPrintsFirstHoldsNothing(t *testing.T) {
	withDockerScript(t)
	c := &Client{log: testLogger()}
	for _, container := range []string{"chatty", "flood"} {
		ctx, cancel := context.WithTimeout(t.Context(), 700*time.Millisecond)
		defer cancel()
		id := "left-by-" + container
		failed := make(chan error, 1)
		go func() {
			_, err := c.startContainerPty(ctx, Frame{ID: id, Container: container, Cols: 80, Rows: 24})
			failed <- err
		}()
		select {
		case err := <-failed:
			require.Error(t, err, container)
		case <-time.After(10 * time.Second):
			t.Fatalf("the start of %s never ended", container)
		}
		marked, _ := filepath.Glob("/proc/[0-9]*/environ") //nolint:errcheck // the pattern is valid
		for _, f := range marked {
			env, err := os.ReadFile(f) //nolint:gosec // a path /proc listed
			assert.False(t, err == nil && strings.Contains(string(env), containerShellMark+"="+id), "%s still runs in %s", f, container)
		}
	}
}

// TestEndContainerShell_RunsNothingTheImagePutOnItsPath: the last pass is root's, and a folder on an image's PATH can be
// written by the app in it.
func TestEndContainerShell_RunsNothingTheImagePutOnItsPath(t *testing.T) {
	log := withDockerScript(t)
	planted, ran := t.TempDir(), filepath.Join(t.TempDir(), "ran")
	for _, name := range []string{"sh", "grep"} {
		require.NoError(t, os.WriteFile(filepath.Join(planted, name), []byte("#!/bin/sh\necho "+name+" >> "+ran+"\nexit 1\n"), 0o700)) //nolint:gosec // a script the test runs
	}
	t.Setenv("PATH", planted+string(os.PathListSeparator)+os.Getenv("PATH"))
	c := &Client{log: testLogger()}
	in, err := startedContainer(t.Context(), dockerSays, "web", "web")
	require.NoError(t, err)
	require.NoError(t, os.RemoveAll(ran))

	c.endContainerShell(t.Context(), in, Frame{ID: "gone", Container: "web"}, "-")

	assert.NoFileExists(t, ran)
	execs, err := os.ReadFile(log) //nolint:gosec // the test's own file
	require.NoError(t, err)
	assert.Contains(t, string(execs), "exec ")
}

// TestStartContainerPty_LeavesCtrlPToTheShell: Docker's own way out of a terminal is Ctrl+P and Ctrl+Q, which it would
// take from the shell's history.
func TestStartContainerPty_LeavesCtrlPToTheShell(t *testing.T) {
	log := withDockerScript(t)
	c := &Client{log: testLogger()}
	term, err := c.startContainerPty(t.Context(), Frame{ID: "t1", Container: "web", Cols: 80, Rows: 24})
	require.NoError(t, err)
	term.close()
	_ = term.cmd.Wait()            //nolint:errcheck // killed above
	execs, err := os.ReadFile(log) //nolint:gosec // the test's own file
	require.NoError(t, err)
	assert.Contains(t, string(execs), "--detach-keys "+containerDetachKeys)
}

func TestStartContainerPty_SaysWhyNoShellOpens(t *testing.T) {
	withDockerScript(t)
	c := &Client{log: testLogger()}
	for container, want := range map[string]string{
		"gone":    "the container gone was not found",
		"stopped": "the container stopped is not running",
		"other":   "the container other on this machine is not this stack's by its labels or its name; deploy the stack here, or import the container under its own project",
		"scratch": "the image of the container scratch has no shell, so no terminal can open in it",
	} {
		_, err := c.startContainerPty(t.Context(), Frame{ID: "t1", Container: container, StackSlug: strings.ReplaceAll(container, "other", "shop"), Cols: 80, Rows: 24})
		assert.EqualError(t, err, want)
	}
}

// TestContainerTerminal_TheViewerGoingAwayEndsEverythingItStarted: an interactive shell gives each job a process group of
// its own, and setsid leaves the session, so killing the docker command or the shell's group would leave both.
func TestContainerTerminal_TheViewerGoingAwayEndsEverythingItStarted(t *testing.T) {
	withDockerScript(t)
	c := &Client{log: testLogger()}
	// Its end kills every process on this host that carries the id, another run of this test's included.
	term, err := c.startContainerPty(t.Context(), Frame{ID: ids.New(), Container: "web", Cols: 80, Rows: 24})
	require.NoError(t, err)
	relayed := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(relayed)
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		term.relay(context.WithoutCancel(r.Context()), ws)
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	require.NoError(t, err)

	pids := filepath.Join(t.TempDir(), "pids")
	line := `sleep 300 & echo $! >> ` + pids + `; setsid sh -c 'echo $$ >> ` + pids + `; exec sleep 300' & sleep 1; echo rea''dy; sleep 300` + "\r"
	require.NoError(t, conn.Write(ctx, websocket.MessageBinary, []byte(line)))
	var out strings.Builder
	for !strings.Contains(out.String(), "ready") {
		_, p, err := conn.Read(ctx)
		require.NoError(t, err, "read so far: %q", out.String())
		out.Write(p)
	}
	assert.NotRegexp(t, `^\d+\s`, out.String(), "the process id is not the person's to see")
	raw, err := os.ReadFile(pids) //nolint:gosec // the test's own file
	require.NoError(t, err)
	started := strings.Fields(string(raw))
	require.Len(t, started, 2)

	require.NoError(t, conn.CloseNow())
	<-relayed

	for _, p := range started {
		pid, err := strconv.Atoi(p)
		require.NoError(t, err)
		eventually(t, 5*time.Second, func() bool { return syscall.Kill(pid, 0) != nil })
	}
}

// TestHandler_ContainerShellsNeedARunnerThatKnowsThem: an older one is refused by its version and sent nothing, and the
// runner with its own switch on is picked before one with it off.
func TestHandler_ContainerShellsNeedARunnerThatKnowsThem(t *testing.T) {
	h := &Handler{conns: map[string]*runnerConn{
		"a-old":      {id: "a-old", name: "a-old", machine: "prod", version: lastWithoutContainerShell, shell: ShellOn},
		"b-off":      {id: "b-off", name: "b-off", machine: "prod", version: "v9.0.0", shell: ShellOff},
		"c-on":       {id: "c-on", name: "c-on", machine: "prod", version: "v9.0.0", shell: ShellOn},
		"d-personal": {id: "d-personal", machine: "home", version: "v9.0.0", shell: ShellOn, personal: true},
	}}

	assert.Equal(t, "c-on", h.ContainerRunner("prod"))
	assert.Empty(t, h.ContainerRunner("home"), "a person's computer never runs a stack's container")
	delete(h.conns, "c-on")
	assert.Equal(t, "b-off", h.ContainerRunner("prod"))

	_, err := h.OpenContainerTerminal(t.Context(), "a-old", "t1", shelljob.Container{Name: "web"}, shelljob.TerminalSize{Cols: 80, Rows: 24})
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.ErrorContains(t, err, "too old")
	require.ErrorIs(t, h.RunContainerShell(t.Context(), "a-old", shelljob.Container{Name: "web"}, shelljob.Run{ID: "j1", Command: "id"}, newRecordingSink()), apperrs.ErrConflict)
}
