//go:build !windows

package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/shelljob"
)

// hostDocker stands in for Docker with one container, web, whose commands run on this host as `docker exec` starts them:
// leading a process group, and left running when the docker command itself is killed.
type hostDocker struct {
	t   *testing.T
	env []string

	mu  sync.Mutex
	pid int
	// cleanUps is the shell of each command that was not a streamed one.
	cleanUps []string
}

func (d *hostDocker) streams(ctx context.Context, stdout, stderr io.Writer, _ string, args ...string) error {
	cmd := exec.Command(args[2], args[3:]...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	out, err := cmd.StdoutPipe()
	require.NoError(d.t, err)
	errOut, err := cmd.StderrPipe()
	require.NoError(d.t, err)
	require.NoError(d.t, cmd.Start())
	d.mu.Lock()
	d.pid = cmd.Process.Pid
	d.mu.Unlock()
	ended := make(chan error, 1)
	go func() {
		var printed, complained strings.Builder
		var copies sync.WaitGroup
		copies.Go(func() { _, _ = io.Copy(&printed, out) })       //nolint:errcheck // a killed command's pipe just ends
		copies.Go(func() { _, _ = io.Copy(&complained, errOut) }) //nolint:errcheck // a killed command's pipe just ends
		copies.Wait()
		err := cmd.Wait()
		if ctx.Err() == nil {
			_, _ = io.WriteString(stdout, printed.String())    //nolint:errcheck // the runner's own writers never fail
			_, _ = io.WriteString(stderr, complained.String()) //nolint:errcheck // the runner's own writers never fail
		}
		ended <- err
	}()
	select {
	case err := <-ended:
		return err
	case <-ctx.Done():
		_, _ = fmt.Fprintln(stdout, cmd.Process.Pid) //nolint:errcheck // the runner's own writers never fail
		d.t.Cleanup(func() { <-ended })              //nolint:errcheck // the command was killed, so how it ended says nothing
		return ctx.Err()
	}
}

func (d *hostDocker) command(ctx context.Context, _ string, out func(string), _ string, args ...string) error {
	if args[0] == "container" {
		name := args[len(args)-1]
		if name != "web" && name != "web-id" {
			return fmt.Errorf("Error response from daemon: No such container: %s", name)
		}
		out(`web-id|2026-12-22T10:00:00Z|true|{"com.docker.compose.project":"shop"}` + "\n")
		return nil
	}
	if args[0] == "inspect" {
		raw, err := json.Marshal(d.env)
		out(string(raw))
		return err
	}
	env := []string{}
	for args = args[1:]; args[0] == "-e"; args = args[2:] {
		env = append(env, args[1])
	}
	d.mu.Lock()
	d.cleanUps = append(d.cleanUps, args[1])
	d.mu.Unlock()
	cmd := exec.CommandContext(ctx, args[1], args[2:]...)
	cmd.Env = env
	return cmd.Run()
}

func runInWeb(t *testing.T, container, script string, timeout int) (Frame, *shellFrames, *hostDocker) {
	t.Helper()
	docker := &hostDocker{t: t, env: []string{"API_KEY=s3cr3t-value"}}
	out := &shellFrames{}
	e := NewShellExecutor(docker.command, ExecutorConfig{Streams: docker.streams}, testLogger())
	return e.RunInContainer(t.Context(), Frame{ID: "r1", Container: container, Script: script, TimeoutSeconds: timeout}, out.send), out, docker
}

func TestRunInContainer_ReportsTheExitCodeAndTheLast200LinesWithoutSecrets(t *testing.T) {
	result, out, _ := runInWeb(t, "web", `i=0; while [ $i -lt 250 ]; do i=$((i+1)); echo "line $i"; done; echo 'key s3cr3t-value'; exit 3`, 30)

	assert.Equal(t, Frame{Type: FrameShellResult, ID: "r1", Status: ShellStatusFailed, ExitCode: 3, Truncated: true}, result)
	lines := strings.Split(strings.TrimSpace(out.output()), "\n")
	require.Len(t, lines, ContainerRunLines)
	assert.Equal(t, "stdout:line 52", lines[0], "the process id is never part of the output")
	assert.NotContains(t, out.output(), "s3cr3t-value")
	assert.Contains(t, lines[ContainerRunLines-1], "stdout:key ")
}

func TestRunInContainer_PastItsLimitItIsKilledInsideTheContainer(t *testing.T) {
	result, _, docker := runInWeb(t, "web", "sleep 300 & sleep 300", 1)

	assert.Equal(t, ShellStatusTimedOut, result.Status)
	assert.Equal(t, "stopped after 1s", result.Error)
	eventually(t, 5*time.Second, func() bool { return syscall.Kill(-docker.pid, 0) != nil })
	assert.Equal(t, []string{"/bin/sh"}, docker.cleanUps, "never one an image put on its PATH")
}

// TestRunInContainer_WhatCannotStartNeverRepeatsTheCommand: in an image with no sh Docker prints why on stdout, where the
// process id would be, and its error names the whole command, which may hold a secret.
func TestRunInContainer_WhatCannotStartNeverRepeatsTheCommand(t *testing.T) {
	const said = `OCI runtime exec failed: exec failed: exec: "sh": executable file not found in $PATH`
	exit127 := exec.Command("sh", "-c", "exit 127").Run()
	for name, cause := range map[string]error{"no sh in the image": exit127, "no docker on the machine": exec.ErrNotFound} {
		t.Run(name, func(t *testing.T) {
			docker := &hostDocker{t: t}
			out := &shellFrames{}
			e := NewShellExecutor(docker.command, ExecutorConfig{Streams: func(_ context.Context, stdout, _ io.Writer, name string, args ...string) error {
				_, _ = io.WriteString(stdout, said+"\n") //nolint:errcheck // the runner's own writers never fail
				return fmt.Errorf("%s: %w", cmdString(name, args), cause)
			}}, testLogger())

			result := e.RunInContainer(t.Context(), Frame{ID: "r1", Container: "web", Script: "PGPASSWORD=typed-secret pg_dump", TimeoutSeconds: 5}, out.send)

			assert.Equal(t, ShellStatusFailed, result.Status)
			assert.NotEmpty(t, result.Error)
			assert.NotContains(t, result.Error, "typed-secret")
			assert.Equal(t, "stdout:"+said+"\n", out.output())
		})
	}
}

// TestRunInContainer_OnlyInTheStacksOwn: a stack that moved, or whose container was removed by hand, can name one that
// another stack has now.
func TestRunInContainer_OnlyInTheStacksOwn(t *testing.T) {
	for slug, want := range map[string]string{"shop": ShellStatusSucceeded, "store": ShellStatusFailed} {
		docker, out := &hostDocker{t: t}, &shellFrames{}
		e := NewShellExecutor(docker.command, ExecutorConfig{Streams: docker.streams}, testLogger())
		result := e.RunInContainer(t.Context(), Frame{ID: "r1", Container: "web", StackSlug: slug, Script: "echo ran", TimeoutSeconds: 5}, out.send)
		assert.Equal(t, want, result.Status, slug+": "+result.Error)
		assert.Equal(t, slug == "shop", strings.Contains(out.output(), "ran"))
	}
}

// TestKillInContainer_InAnImageWithShOnlyOnItsPath: the job itself was started by that sh as the same user, so a stop may
// use it too; root never does.
func TestKillInContainer_InAnImageWithShOnlyOnItsPath(t *testing.T) {
	var tried []string
	docker := func(_ context.Context, _ string, out func(string), _ string, args ...string) error {
		if args[0] == "container" {
			out("web-id|at|true|{}\n")
			return nil
		}
		assert.NotContains(t, args, "-u")
		sh := args[slices.Index(args, "-c")-1]
		tried = append(tried, sh)
		if sh != "sh" {
			return fmt.Errorf("OCI runtime exec failed: exec: %q: stat %s: no such file or directory", sh, sh)
		}
		return nil
	}
	e := NewShellExecutor(docker, ExecutorConfig{}, testLogger())
	e.killInContainer(t.Context(), containerStart{id: "web-id", at: "at"}, 7)
	assert.Equal(t, []string{"/bin/sh", "/busybox/sh", "sh"}, tried)

	tried = nil
	refuses := func(ctx context.Context, dir string, out func(string), name string, args ...string) error {
		if args[0] == "exec" {
			tried = append(tried, args[slices.Index(args, "-c")-1])
			return errors.New("exit status 1")
		}
		return docker(ctx, dir, out, name, args...)
	}
	NewShellExecutor(refuses, ExecutorConfig{}, testLogger()).killInContainer(t.Context(), containerStart{id: "web-id", at: "at"}, 7)
	assert.Equal(t, []string{"/bin/sh"}, tried, "a shell that is there and failed is no reason to try another")
}

func TestKillInContainer_SaysThatItCouldNotLook(t *testing.T) {
	var logged strings.Builder
	docker := func(context.Context, string, func(string), string, ...string) error {
		return errors.New("the daemon is away")
	}
	e := NewShellExecutor(docker, ExecutorConfig{}, slog.New(slog.NewTextHandler(&logged, nil)))
	e.killInContainer(t.Context(), containerStart{id: "web-id", at: "at"}, 7)
	assert.Contains(t, logged.String(), "level=WARN")
}

func TestStartedContainer_WhoseItIs(t *testing.T) {
	for _, tt := range []struct {
		name, stackLabel, project, slug string
		theirs                          bool
	}{
		{"shop", "shop", "", "shop", true},
		{"shop-web-1", "", "shop", "shop", true},
		{"my_app-web-1", "", "my_app", "my-app", true},
		{"standalone", "", "", "standalone", true},
		{"shop", "shop", "built-elsewhere", "shop", true},
		{"infra-proxy-1", "", "infra", "infra-proxy-1", true}, // a gateway is imported under its own name
		{"shop", "", "built-by-compose", "shop", true},        // a label its image brought along
		{"shop", "other", "", "shop", false},
		{"shop-web-1", "", "other", "shop", false},
		{"shop-web-1", "", "", "shop", false},
	} {
		docker := func(context.Context, string, ...string) (string, error) {
			labels := map[string]string{"maintainer": "a|b"}
			if tt.stackLabel != "" {
				labels[stackLabel] = tt.stackLabel
			}
			if tt.project != "" {
				labels[composeProjectLabel] = tt.project
			}
			raw, err := json.Marshal(labels)
			return "id|at|true|" + string(raw) + "\n", err
		}
		_, err := startedContainer(t.Context(), docker, tt.name, tt.slug)
		assert.Equal(t, tt.theirs, err == nil, "%+v: %v", tt, err)
	}
}

func TestRunInContainer_AMissingContainerSaysSo(t *testing.T) {
	result, out, _ := runInWeb(t, "gone", "true", 5)

	assert.Equal(t, Frame{Type: FrameShellResult, ID: "r1", Status: ShellStatusFailed, Error: "the container gone was not found"}, result)
	assert.Empty(t, out.output())
}

// TestHandler_RunInContainer sends a command to a machine's runner: one that is not connected or too old is named as why,
// a current one runs it in the container asked for, and a personal runner refuses the frame.
func TestHandler_RunInContainer(t *testing.T) {
	asked := make(chan Frame, 1)
	h := connectLogsRunner(t, &fakeExecutor{containerRun: func(_ context.Context, f Frame, send func(Frame)) Frame {
		asked <- f
		send(Frame{Type: FrameShellOutput, ID: f.ID, Lines: []ContainerLogLine{{TS: "t", Stream: LogStreamStdout, Line: "done"}}})
		return Frame{Type: FrameShellResult, ID: f.ID, Status: ShellStatusSucceeded}
	}})
	run := shelljob.Run{ID: "r1", Command: "true", Timeout: time.Minute}

	require.ErrorIs(t, h.RunInContainer(t.Context(), shelljob.Container{Machine: "elsewhere", Name: "web"}, run, newRecordingSink()), apperrs.ErrRetryable)

	h.connOnMachine("m1").version = lastWithoutContainerRun
	err := h.RunInContainer(t.Context(), shelljob.Container{Machine: "m1", Name: "web"}, run, newRecordingSink())
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Contains(t, err.Error(), "too old to run jobs")

	h.connOnMachine("m1").version = "v9.0.0"
	sink := newRecordingSink()
	require.NoError(t, h.RunInContainer(t.Context(), shelljob.Container{Machine: "m1", Name: "web"}, run, sink))
	assert.Equal(t, shelljob.End{Status: ShellStatusSucceeded}, <-sink.done)
	assert.Equal(t, "done", sink.lines[0].Line)
	f := <-asked
	assert.Equal(t, []any{"web", "true", 60}, []any{f.Container, f.Script, f.TimeoutSeconds})

	refused, ok := refusal(f)
	assert.True(t, ok)
	assert.Equal(t, ShellStatusRefused, refused.Status)
}

func TestRunInContainer_AValueTheLinesCutGoesThroughIsHidden(t *testing.T) {
	_, out, _ := runInWeb(t, "web", fmt.Sprintf(`printf '%%%ds' x | tr ' ' x; echo s3cr3t-value`, logLineMaxBytes-4), 30)
	got := out.output()
	assert.Equal(t, "xxx•…", strings.TrimSpace(got[max(len(got)-len("xxx•…\n"), 0):]))
}
