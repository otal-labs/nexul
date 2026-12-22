//go:build !windows

package runner

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/secretref"
)

// childPID is the process a test's script wrote down as its child; it is killed when the test ends.
func childPID(t *testing.T, file string) int {
	t.Helper()
	var pid int
	eventually(t, 5*time.Second, func() bool {
		data, _ := os.ReadFile(file)                           //nolint:errcheck // absent until the script gets there
		pid, _ = strconv.Atoi(strings.TrimSpace(string(data))) //nolint:errcheck // half written is not there yet
		return pid > 0
	})
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) }) //nolint:errcheck // usually gone
	return pid
}

// Docker's compose and buildx run as children that hold the command's output. A cancelled job whose command waits for
// one to let go would hold up every later job of the machine.
func TestClient_startJob_StartsThoughTheCancelledJobLeftAChildHoldingItsOutput(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child")
	started := make(chan string, 2)
	exec := &fakeExecutor{buildFn: func(ctx context.Context, req DeployRequestedEvent, _ func(Frame)) {
		started <- req.ID
		if req.ID == "d-1" {
			// The child writes its own pid, so the job is never cancelled before the child has left its process group.
			err := runStoppable(ctx, 200*time.Millisecond, "", discardLog, "sh", "-c", "setsid sh -c 'echo $$ > "+pidFile+"; exec sleep 60' & wait")
			assert.ErrorIs(t, err, context.Canceled)
		}
	}}
	c := NewClient(ClientConfig{Executor: exec, Logger: testLogger()})
	c.startJob(t.Context(), nil, Frame{Type: FrameAssignBuild, ID: "d-1"})
	require.Equal(t, "d-1", <-started)
	pid := childPID(t, pidFile)

	c.startJob(t.Context(), nil, Frame{Type: FrameAssignBuild, ID: "d-2"})
	select {
	case id := <-started:
		assert.Equal(t, "d-2", id)
	case <-time.After(5 * time.Second):
		t.Fatal("the next job still waits for the child")
	}
	assert.NoError(t, syscall.Kill(pid, 0), "the child is still there, so it was not its end that let the job go")
}

func TestRunStoppable_ACancelStopsWhatTheCommandStarted(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child")
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- ShellCommandRunner(ctx, "", discardLog, "sh", "-c", "sleep 60 & echo $! > "+pidFile+"; wait")
	}()
	pid := childPID(t, pidFile)
	cancel()
	require.ErrorIs(t, <-done, context.Canceled)
	eventually(t, 5*time.Second, func() bool { return syscall.Kill(pid, 0) != nil })
}

func TestRunStoppable_ACommandThatEndsWellBesideALingeringChildSucceeds(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child")
	require.NoError(t, runStoppable(t.Context(), 100*time.Millisecond, "", discardLog, "sh", "-c", "sleep 60 & echo $! > "+pidFile))
	childPID(t, pidFile)
}

// deafResolver never answers, whatever happens to the caller.
type deafResolver struct{ asked, release chan struct{} }

func (deafResolver) Scheme() string { return "op" }

func (r deafResolver) ResolveAll(context.Context, []string) ([]secretref.Result, error) {
	close(r.asked)
	<-r.release
	return nil, nil
}

func TestResolveEnv_ACancelEndsTheWaitForASecretsManager(t *testing.T) {
	res := deafResolver{asked: make(chan struct{}), release: make(chan struct{})}
	defer close(res.release)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		_, err := resolveEnv(ctx, secretref.Registry{"op": res}, DeployRequestedEvent{Env: map[string]string{"DB_PASSWORD": "op://vault/item/password"}})
		done <- err
	}()
	<-res.asked
	cancel()
	assert.Error(t, <-done)
}
