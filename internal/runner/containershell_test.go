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
	"github.com/otal-labs/nexul/internal/platform/shelljob"
)

// dockerScript stands in for Docker on PATH: `docker exec` runs on this host as the leader of the terminal's session, and
// killing it leaves what it started running, as in a container.
const dockerScript = `#!/bin/sh
if [ "$1 $2" = "container inspect" ]; then
  name=${5%-id}
  [ "$name" = gone ] && { echo "Error response from daemon: No such container: gone"; exit 1; }
  up=true; [ "$name" = stopped ] && up=false
  echo "$name-id 2026-12-22T10:00:00Z $up"; exit
fi
shift
while :; do case "$1" in -it) shift ;; -e) export "$2"; shift 2 ;; -u) shift 2 ;; *) break ;; esac; done
[ "$1" = scratch-id ] && { echo 'OCI runtime exec failed: exec failed: exec: "sh": executable file not found in $PATH: unknown'; exit 127; }
shift
exec "$@"
`

func withDockerScript(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "docker"), []byte(dockerScript), 0o700)) //nolint:gosec // a script the test runs
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestStartContainerPty_SaysWhyNoShellOpens(t *testing.T) {
	withDockerScript(t)
	c := &Client{log: testLogger()}
	for container, want := range map[string]string{
		"gone":    "the container gone was not found",
		"stopped": "the container stopped is not running",
		"scratch": "the image of the container scratch has no shell, so no terminal can open in it",
	} {
		_, err := c.startContainerPty(t.Context(), Frame{ID: "t1", Container: container, Cols: 80, Rows: 24})
		assert.EqualError(t, err, want)
	}
}

// TestContainerTerminal_TheViewerGoingAwayEndsEverythingItStarted: an interactive shell gives each job a process group of
// its own, and setsid leaves the session, so killing the docker command or the shell's group would leave both.
func TestContainerTerminal_TheViewerGoingAwayEndsEverythingItStarted(t *testing.T) {
	withDockerScript(t)
	c := &Client{log: testLogger()}
	term, err := c.startContainerPty(t.Context(), Frame{ID: "terminal-under-test", Container: "web", Cols: 80, Rows: 24})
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

	_, err := h.OpenContainerTerminal(t.Context(), "a-old", "t1", "web", shelljob.TerminalSize{Cols: 80, Rows: 24})
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.ErrorContains(t, err, "too old")
	require.ErrorIs(t, h.RunContainerShell(t.Context(), "a-old", "web", ShellRun{ID: "j1", Script: "id"}, newRecordingSink()), apperrs.ErrConflict)
}
