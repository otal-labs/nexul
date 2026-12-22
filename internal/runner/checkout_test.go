//go:build !windows

package runner

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// gitHost is a real git repository answering for github.com/acme/api, whose next pack waits while hold is there.
type gitHost struct {
	t                  *testing.T
	src, hold, sending string
	exec               *ShellExecutor
	req                DeployRequestedEvent
	checkout           string
}

func newGitHost(t *testing.T) *gitHost {
	t.Helper()
	root := t.TempDir()
	h := &gitHost{t: t, src: filepath.Join(root, "acme", "api.git"), hold: filepath.Join(root, "hold"), sending: filepath.Join(root, "sending")}
	hook := filepath.Join(root, "pack")
	require.NoError(t, os.WriteFile(hook, []byte("#!/bin/sh\ntouch "+h.sending+"\nwhile [ -e "+h.hold+" ]; do sleep 0.02; done\nexec \"$@\"\n"), 0o755)) //nolint:gosec // git runs the hook
	config := "[user]\n\temail = alice@example.com\n\tname = alice\n[init]\n\tdefaultBranch = main\n[protocol \"file\"]\n\tallow = always\n" +
		"[url \"file://" + root + "/\"]\n\tinsteadOf = https://github.com/\n[uploadpack]\n\tpackObjectsHook = " + hook + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "gitconfig"), []byte(config), 0o600))
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(root, "gitconfig"))
	require.NoError(t, os.MkdirAll(h.src, 0o755)) //nolint:gosec // a test folder
	h.git(h.src, "init", "--quiet")
	h.commit("one")
	h.exec = NewShellExecutor(ShellCommandRunner, ExecutorConfig{}, testLogger())
	h.req = DeployRequestedEvent{ID: "d-1", Repo: "acme/api", Ref: "main", StackSlug: "api", StackRoot: filepath.Join(root, "nexul")}
	checkout, err := h.exec.checkoutPath(h.req)
	require.NoError(t, err)
	h.checkout = checkout
	return h
}

func (h *gitHost) git(dir string, args ...string) {
	h.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	require.NoError(h.t, err, "git %v: %s", args, out)
}

func (h *gitHost) commit(version string) {
	h.t.Helper()
	require.NoError(h.t, os.WriteFile(filepath.Join(h.src, "version"), []byte(version), 0o600))
	h.git(h.src, "add", ".")
	h.git(h.src, "commit", "--quiet", "-m", version)
}

func (h *gitHost) build(ctx context.Context) error {
	require.NoError(h.t, os.MkdirAll(filepath.Dir(h.checkout), 0o755)) //nolint:gosec // a test folder
	return h.exec.checkoutStep(h.req, h.checkout).run(ctx, discardLog)
}

func (h *gitHost) requireCheckedOut(version string) {
	h.t.Helper()
	got, err := os.ReadFile(filepath.Join(h.checkout, "version"))
	require.NoError(h.t, err)
	require.Equal(h.t, version, string(got))
}

// stoppedMidDownload runs a build and stops it once the server is sending the pack.
func (h *gitHost) stoppedMidDownload() {
	h.t.Helper()
	require.NoError(h.t, os.WriteFile(h.hold, nil, 0o600))
	_ = os.Remove(h.sending) //nolint:errcheck // absent on the first build
	ctx, cancel := context.WithCancel(h.t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- h.build(ctx) }()
	eventually(h.t, 10*time.Second, func() bool { _, err := os.Stat(h.sending); return err == nil })
	cancel()
	// Git is gone once its lock is; only then may the server's side go on, or the download could still finish.
	eventually(h.t, 5*time.Second, func() bool { return len(locksIn(h.t, h.checkout)) == 0 })
	require.NoError(h.t, os.Remove(h.hold))
	require.ErrorIs(h.t, <-done, context.Canceled)
}

func locksIn(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	_ = filepath.WalkDir(dir, func(path string, _ fs.DirEntry, _ error) error { //nolint:errcheck // git removes files under the walk
		if strings.HasSuffix(path, ".lock") {
			out = append(out, path)
		}
		return nil
	})
	return out
}

func TestShellExecutor_Checkout_AStoppedBuildCleansUpAndTheNextOneRuns(t *testing.T) {
	h := newGitHost(t)

	h.stoppedMidDownload()
	assert.Empty(t, locksIn(t, h.checkout), "a stopped clone takes its locks along")
	require.NoError(t, h.build(t.Context()))
	h.requireCheckedOut("one")

	h.commit("two")
	h.stoppedMidDownload()
	assert.Empty(t, locksIn(t, h.checkout), "a stopped fetch takes its lock along")
	require.NoError(t, h.build(t.Context()))
	h.requireCheckedOut("two")
}

// What a git killed outright leaves, by a power cut or an out-of-memory kill: seen by killing a real clone and fetch at
// many moments.
func TestShellExecutor_Checkout_AKilledGitNeverBlocksTheNextBuild(t *testing.T) {
	lock := func(names ...string) func(h *gitHost) {
		return func(h *gitHost) {
			require.NoError(h.t, h.build(h.t.Context()))
			h.git(h.checkout, "branch", "side")
			for _, name := range names {
				require.NoError(h.t, os.WriteFile(filepath.Join(h.checkout, ".git", name), nil, 0o600))
			}
		}
	}
	for name, leave := range map[string]func(h *gitHost){
		"a fetch's locks":    lock("shallow.lock", "config.lock"),
		"a checkout's locks": lock("index.lock", "HEAD.lock", "refs/heads/side.lock"),
		"a clone that made only its first folders": func(h *gitHost) {
			require.NoError(h.t, os.MkdirAll(filepath.Join(h.checkout, ".git", "refs"), 0o755)) //nolint:gosec // a test folder
		},
		"a stopped clone whose child was still writing a pack": func(h *gitHost) {
			pack := filepath.Join(h.checkout, ".git", "objects", "pack")
			require.NoError(h.t, os.MkdirAll(pack, 0o755)) //nolint:gosec // a test folder
			require.NoError(h.t, os.WriteFile(filepath.Join(pack, "tmp_pack_c1p77q"), []byte("PACK"), 0o600))
		},
		"a clone that never named its remote": func(h *gitHost) {
			require.NoError(h.t, os.MkdirAll(h.checkout, 0o755)) //nolint:gosec // a test folder
			h.git(h.checkout, "init", "--quiet")
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newGitHost(t)
			leave(h)
			h.commit("two")
			require.NoError(t, h.build(t.Context()))
			h.requireCheckedOut("two")
		})
	}
}

func TestShellExecutor_Checkout_AStackPointedAtAnotherRepositoryBuildsThatOne(t *testing.T) {
	h := newGitHost(t)
	require.NoError(t, h.build(t.Context()))
	h.git(filepath.Dir(h.src), "clone", "--quiet", h.src, "web.git")
	h.src = filepath.Join(filepath.Dir(h.src), "web.git")
	h.commit("the other one")
	h.req.Repo = "acme/web"

	require.NoError(t, h.build(t.Context()))
	h.requireCheckedOut("the other one")
}

// A cancelled job still stops its git for a moment, in the checkout the next job of the stack works in.
func TestClient_startJob_TheNextJobWaitsForTheCancelledOneToReturn(t *testing.T) {
	stopped, release := make(chan struct{}), make(chan struct{})
	started := make(chan string, 2)
	exec := &fakeExecutor{buildFn: func(ctx context.Context, req DeployRequestedEvent, _ func(Frame)) {
		started <- req.ID
		if req.ID == "d-1" {
			<-ctx.Done()
			close(stopped)
			<-release
			started <- "d-1 returned"
		}
	}}
	c := NewClient(ClientConfig{Executor: exec, Logger: testLogger()})
	c.startJob(t.Context(), nil, Frame{Type: FrameAssignBuild, ID: "d-1"})
	require.Equal(t, "d-1", <-started)
	c.cancelJob("d-1")
	<-stopped
	c.startJob(t.Context(), nil, Frame{Type: FrameAssignBuild, ID: "d-2"})
	close(release)
	assert.Equal(t, "d-1 returned", <-started)
	assert.Equal(t, "d-2", <-started)
}

// TestCheckout_LeavesNoEarlierDeploysVariables: a stack that deployed a compose file builds a Dockerfile now, whose image
// may copy the whole folder.
func TestCheckout_LeavesNoEarlierDeploysVariables(t *testing.T) {
	h := newGitHost(t)
	require.NoError(t, os.WriteFile(filepath.Join(h.src, ".env"), []byte("SHIPPED=1\n"), 0o600))
	h.commit("two")
	require.NoError(t, h.build(t.Context()))
	h.req.Env = map[string]string{"DB_PASSWORD": "s3cret"}
	for _, compose := range []string{"docker-compose.yml", "deploy/docker-compose.yml"} {
		h.req.ComposePath = compose
		require.NoError(t, writeComposeEnv(h.checkout, h.req))
	}
	theirs, data := filepath.Join(h.checkout, "web", ".env"), filepath.Join(h.checkout, "data")
	require.NoError(t, os.MkdirAll(filepath.Dir(theirs), 0o755)) //nolint:gosec // a test folder
	require.NoError(t, os.WriteFile(theirs, []byte("BY_HAND=1\n"), 0o600))
	require.NoError(t, os.Mkdir(data, 0o000))
	t.Cleanup(func() { _ = os.Chmod(data, 0o700) }) //nolint:errcheck,gosec // so the test's folder can be removed

	h.commit("three")
	require.NoError(t, h.build(t.Context()))
	h.requireCheckedOut("three")
	shipped, err := os.ReadFile(filepath.Join(h.checkout, ".env"))
	require.NoError(t, err)
	assert.Equal(t, "SHIPPED=1\n", string(shipped), "the repository's own is back")
	assert.NoFileExists(t, filepath.Join(h.checkout, "deploy", ".env"))
	assert.FileExists(t, theirs, "one a person made stays")
}

// TestEachEnvFile_PassesByWhatItMayNotReadAndWhatGoesMeanwhile: a container has a private .env of its own in a mounted
// folder, and another deletes a folder while the runner is looking.
func TestEachEnvFile_PassesByWhatItMayNotReadAndWhatGoesMeanwhile(t *testing.T) {
	checkout := t.TempDir()
	write := func(name, text string, mode os.FileMode) string {
		path := filepath.Join(checkout, name, ".env")
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755)) //nolint:gosec // a test folder
		require.NoError(t, os.WriteFile(path, []byte(text), mode))
		return path
	}
	private := write("data", "THEIRS=1\n", 0o000)
	write("a", envMark+"KEY=value\n", 0o600)
	write("b", envMark+"KEY=value\n", 0o600)
	last := write("z", envMark+"KEY=value\n", 0o600)
	e := newTestExecutor(nil)
	require.NoError(t, e.eachEnvFile(checkout, func(path string) error {
		if filepath.Base(filepath.Dir(path)) == "a" {
			require.NoError(t, os.RemoveAll(filepath.Join(checkout, "b")))
		}
		return forgetVariables(path)
	}))
	assert.NoFileExists(t, last, "the walk goes on after a folder that is gone")
	assert.FileExists(t, private)
	require.NoError(t, writeComposeEnv(filepath.Dir(private), DeployRequestedEvent{ComposePath: "docker-compose.yml"}))
	require.NoError(t, e.eachEnvFile(filepath.Join(checkout, "never"), forgetVariables))
}
