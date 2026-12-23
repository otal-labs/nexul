package runner

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/release"
)

// reexecRecorder collects reexecFn invocations under a mutex: the stubbed call runs on the client's background
// goroutine while a test's require.Eventually polls it from another, so a bare slice would race.
type reexecRecorder struct {
	mu    sync.Mutex
	calls []string
}

func (r *reexecRecorder) record(exe string) {
	r.mu.Lock()
	r.calls = append(r.calls, exe)
	r.mu.Unlock()
}

func (r *reexecRecorder) Calls() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.calls...)
}

// stubReexec replaces reexecFn for the duration of the test so applyUpdate's success path never actually
// execs over the test binary.
func stubReexec(t *testing.T) *reexecRecorder {
	t.Helper()
	rec := &reexecRecorder{}
	orig := reexecFn
	reexecFn = func(exe string, _, _ []string) error {
		rec.record(exe)
		return nil
	}
	t.Cleanup(func() { reexecFn = orig })
	return rec
}

func writeExe(t *testing.T, content string) string {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "runner")
	require.NoError(t, os.WriteFile(exe, []byte(content), 0o755))
	return exe
}

// testReleaseKey signs the releases a test serves; newTestClient trusts it.
var testReleaseKey = ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize))

func testReleaseKeys() []ed25519.PublicKey {
	return []ed25519.PublicKey{testReleaseKey.Public().(ed25519.PublicKey)}
}

// testChecksums is the checksums.txt of a release whose runner is body on every target.
func testChecksums(tag, body string) string {
	sum := func(s string) string {
		h := sha256.Sum256([]byte(s))
		return hex.EncodeToString(h[:])
	}
	out := sum(tag+"\n") + "  " + release.VersionFile + "\n"
	for target := range runnerTargets {
		name, _ := AssetName(target)
		out += sum(body) + "  " + name + "\n"
	}
	return out
}

// signedRelease answers for tag's checksums and their signature, and hands every other request to binary.
func signedRelease(tag, body string, binary http.HandlerFunc) http.Handler {
	checksums := testChecksums(tag, body)
	return publishedRelease(checksums, ed25519.Sign(testReleaseKey, []byte(checksums)), binary)
}

func publishedRelease(checksums string, signature []byte, binary http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch path.Base(r.URL.Path) {
		case release.ChecksumsFile:
			_, _ = w.Write([]byte(checksums)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		case release.SignatureFile:
			if signature == nil {
				w.WriteHeader(http.StatusBadRequest)
			}
			_, _ = w.Write(signature) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		default:
			binary(w, r)
		}
	})
}

// applyUpdate is what an idle runner does with an update frame.
func applyUpdate(ctx context.Context, frame Frame, credential, exe string) error {
	newExe, err := downloadUpdate(ctx, frame, credential, exe, testReleaseKeys())
	if err != nil {
		return err
	}
	return swapAndReexec(newExe, exe)
}

func TestApplyUpdate(t *testing.T) {
	t.Run("downloads, verifies, swaps the binary, and re-execs", func(t *testing.T) {
		body := "new-binary-bytes"
		sum := sha256.Sum256([]byte(body))
		sha := hex.EncodeToString(sum[:])
		var gotAuth string
		srv := httptest.NewServer(signedRelease("v0.2.0", body, func(w http.ResponseWriter, r *http.Request) {
			gotAuth = r.Header.Get("Authorization")
			_, _ = w.Write([]byte(body)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		}))
		t.Cleanup(srv.Close)
		exe := writeExe(t, "old-binary")
		calls := stubReexec(t)

		frame := Frame{Type: FrameUpdate, Version: "v0.2.0", URL: srv.URL, Sha256: sha}
		require.NoError(t, applyUpdate(context.Background(), frame, "s3cr3t", exe))

		assert.Equal(t, "Bearer s3cr3t", gotAuth)
		assert.Equal(t, []string{exe}, calls.Calls())

		got, err := os.ReadFile(exe)
		require.NoError(t, err)
		assert.Equal(t, body, string(got))

		old, err := os.ReadFile(exe + ".old")
		require.NoError(t, err)
		assert.Equal(t, "old-binary", string(old))

		_, err = os.Stat(exe + ".new")
		assert.True(t, os.IsNotExist(err), "the .new file must be renamed away, not left behind")
	})

	t.Run("a release whose signature does not check out is never downloaded", func(t *testing.T) {
		good := testChecksums("v0.2.0", "new-binary-bytes")
		signature := ed25519.Sign(testReleaseKey, []byte(good))
		other := testChecksums("v0.1.9", "new-binary-bytes")
		flipped := slices.Clone(signature)
		flipped[0] ^= 1
		for name, tt := range map[string]struct {
			checksums string
			signature []byte
			want      string
		}{
			"changed checksums":       {strings.Replace(good, "a", "b", 1), signature, "does not match checksums.txt"},
			"a changed signature":     {good, flipped, "does not match checksums.txt"},
			"no signature":            {good, nil, "did not give its checksums.txt.sig"},
			"another release's files": {other, ed25519.Sign(testReleaseKey, []byte(other)), "signed for another release"},
		} {
			t.Run(name, func(t *testing.T) {
				srv := httptest.NewServer(publishedRelease(tt.checksums, tt.signature, func(http.ResponseWriter, *http.Request) {
					t.Error("the binary was downloaded")
				}))
				t.Cleanup(srv.Close)
				exe := writeExe(t, "old-binary")
				calls := stubReexec(t)

				sum := sha256.Sum256([]byte("new-binary-bytes"))
				frame := Frame{Type: FrameUpdate, Version: "v0.2.0", URL: srv.URL + "/linux-amd64?version=v0.2.0", Sha256: hex.EncodeToString(sum[:])}
				err := applyUpdate(t.Context(), frame, "s3cr3t", exe)

				require.ErrorIs(t, err, release.ErrUntrusted)
				require.ErrorContains(t, err, tt.want)
				got, err := os.ReadFile(exe)
				require.NoError(t, err)
				assert.Equal(t, "old-binary", string(got))
				assert.Empty(t, calls.Calls())
			})
		}
	})

	t.Run("checksum mismatch deletes the download and leaves the running binary untouched", func(t *testing.T) {
		srv := httptest.NewServer(signedRelease("v0.2.0", "what was signed", func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("new-binary-bytes")) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		}))
		t.Cleanup(srv.Close)
		exe := writeExe(t, "old-binary")

		frame := Frame{Type: FrameUpdate, Version: "v0.2.0", URL: srv.URL}
		err := applyUpdate(context.Background(), frame, "s3cr3t", exe)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "checksum mismatch")

		_, err = os.Stat(exe + ".new")
		assert.True(t, os.IsNotExist(err), "a checksum mismatch must delete the partial download")
		got, err := os.ReadFile(exe)
		require.NoError(t, err)
		assert.Equal(t, "old-binary", string(got), "the running binary must be untouched on a failed verification")
		_, err = os.Stat(exe + ".old")
		assert.True(t, os.IsNotExist(err), "a failed verification must never swap the binary")
	})

	t.Run("non-200 status is an error, nothing touched", func(t *testing.T) {
		srv := httptest.NewServer(signedRelease("v0.2.0", "new-binary-bytes", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusForbidden)
		}))
		t.Cleanup(srv.Close)
		exe := writeExe(t, "old-binary")

		frame := Frame{Type: FrameUpdate, Version: "v0.2.0", URL: srv.URL}
		err := applyUpdate(context.Background(), frame, "s3cr3t", exe)
		require.Error(t, err)
		_, err = os.Stat(exe + ".new")
		assert.True(t, os.IsNotExist(err))
	})

	t.Run("reexec failure surfaces as an error", func(t *testing.T) {
		srv := httptest.NewServer(signedRelease("v0.2.0", "new-binary-bytes", func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("new-binary-bytes")) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		}))
		t.Cleanup(srv.Close)
		exe := writeExe(t, "old-binary")
		orig := reexecFn
		reexecFn = func(string, []string, []string) error { return assert.AnError }
		t.Cleanup(func() { reexecFn = orig })

		frame := Frame{Type: FrameUpdate, Version: "v0.2.0", URL: srv.URL}
		err := applyUpdate(context.Background(), frame, "s3cr3t", exe)
		require.ErrorIs(t, err, assert.AnError)
		got, err := os.ReadFile(exe)
		require.NoError(t, err, "the service starts what is at this path")
		assert.Equal(t, "old-binary", string(got))
	})

	t.Run("a download taken away before the swap leaves the running binary in place", func(t *testing.T) {
		exe := writeExe(t, "old-binary")
		require.Error(t, swapAndReexec(exe+".new", exe))
		got, err := os.ReadFile(exe)
		require.NoError(t, err)
		assert.Equal(t, "old-binary", string(got))
	})
}

// A reconnecting runner gets the update and then the deploys that waited for it. The deploy starts during the download.
func TestClient_Update_WaitsForWorkThatStartsDuringItsDownload(t *testing.T) {
	for name, work := range map[string]func(c *Client, release chan struct{}) (end func()){
		"a deploy": func(c *Client, release chan struct{}) func() {
			c.startJob(t.Context(), nil, Frame{Type: FrameAssignDeploy, ID: "d-1"})
			return func() { c.jobFinished("d-1"); close(release) }
		},
		"a cancelled deploy that has not returned": func(c *Client, release chan struct{}) func() {
			c.startJob(t.Context(), nil, Frame{Type: FrameAssignDeploy, ID: "d-1"})
			c.cancelJob("d-1")
			return func() { close(release) }
		},
		"a shell job": func(c *Client, _ chan struct{}) func() {
			c.shellMu.Lock()
			c.shells["s-1"] = func() {}
			c.shellMu.Unlock()
			return func() { c.shellFinished("s-1") }
		},
	} {
		t.Run(name, func(t *testing.T) {
			downloads := make(chan chan struct{}, 2)
			sum := sha256.Sum256([]byte("new-binary"))
			srv := httptest.NewServer(signedRelease("v0.2.0", "new-binary", func(w http.ResponseWriter, _ *http.Request) {
				finish := make(chan struct{})
				downloads <- finish
				<-finish
				_, _ = w.Write([]byte("new-binary")) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
			}))
			t.Cleanup(srv.Close)
			exe := writeExe(t, "old-binary")
			calls := stubReexec(t)
			origExeFn := runnerExecutableFn
			runnerExecutableFn = func() (string, error) { return exe, nil }
			t.Cleanup(func() { runnerExecutableFn = origExeFn })
			stop := make(chan struct{})
			c := newTestClient("ws://server/ws/runner", &fakeExecutor{deployFn: func(context.Context, DeployRequestedEvent, func(Frame)) { <-stop }})
			c.cfg.Version = "v0.1.6"

			handled := make(chan struct{})
			go func() {
				defer close(handled)
				c.handleUpdate(Frame{Type: FrameUpdate, Version: "v0.2.0", URL: srv.URL, Sha256: hex.EncodeToString(sum[:])})
			}()
			first := <-downloads
			end := work(c, stop)
			close(first)
			<-handled
			assert.Empty(t, calls.Calls(), "the process was replaced under it")

			end()
			eventually(t, 5*time.Second, func() bool { return len(calls.Calls()) == 1 })
			assert.Empty(t, downloads, "the verified download was kept")
		})
	}
}

// A server upgrade drops the connection under a deploy; the runner is back, and sent the update, while that deploy stops.
func TestClient_Update_IsAppliedWhenTheLastConnectionsJobEndsAfterIt(t *testing.T) {
	exe := writeExe(t, "old-binary")
	calls := stubReexec(t)
	origExeFn := runnerExecutableFn
	runnerExecutableFn = func() (string, error) { return exe, nil }
	t.Cleanup(func() { runnerExecutableFn = origExeFn })
	download := httptest.NewServer(signedRelease("v0.2.0", "new-binary", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("new-binary")) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	}))
	t.Cleanup(download.Close)
	started, stopped := make(chan struct{}), make(chan struct{})
	var client *Client
	var connects atomic.Int32
	srv := wsTestServer(t, func(ctx context.Context, conn *websocket.Conn) {
		if connects.Add(1) == 1 {
			_ = wsjson.Write(ctx, conn, Frame{Type: FrameAssignDeploy, ID: "d-1", Service: "api", Image: "acme/api:1", StackSlug: "api"}) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
			<-started
			return
		}
		_ = wsjson.Write(ctx, conn, Frame{Type: FrameUpdate, Version: "v0.2.0", URL: download.URL}) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		eventually(t, 5*time.Second, func() bool {
			client.mu.Lock()
			defer client.mu.Unlock()
			return client.pendingUpdate != nil
		})
		close(stopped)
		for err := error(nil); err == nil; {
			_, _, err = conn.Read(ctx)
		}
	})
	client = newTestClient(wsURL(srv), &fakeExecutor{deployFn: func(context.Context, DeployRequestedEvent, func(Frame)) {
		close(started)
		<-stopped
	}})
	client.cfg.Version = "v0.1.6"
	cancel, done := runClient(t, client)

	eventually(t, 5*time.Second, func() bool { return len(calls.Calls()) == 1 })
	cancel()
	assert.NoError(t, <-done)
}

func TestClient_Update_ThatFailsIsTriedAgainWhenWorkEnds(t *testing.T) {
	exe := writeExe(t, "old-binary")
	calls := stubReexec(t)
	origExeFn := runnerExecutableFn
	runnerExecutableFn = func() (string, error) { return exe, nil }
	t.Cleanup(func() { runnerExecutableFn = origExeFn })
	var tries atomic.Int32
	srv := httptest.NewServer(signedRelease("v0.2.0", "new-binary", func(w http.ResponseWriter, _ *http.Request) {
		if tries.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("new-binary")) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	}))
	t.Cleanup(srv.Close)
	c := newTestClient("ws://server/ws/runner", &fakeExecutor{})
	c.cfg.Version = "v0.1.6"

	c.handleUpdate(Frame{Type: FrameUpdate, Version: "v0.2.0", URL: srv.URL})
	require.Empty(t, calls.Calls())
	c.startJob(t.Context(), nil, Frame{Type: FrameAssignDeploy, ID: "d-1"})
	c.jobFinished("d-1")

	eventually(t, 5*time.Second, func() bool { return len(calls.Calls()) == 1 })
}

func TestClient_handleUpdate(t *testing.T) {
	t.Run("ignored for a dev build", func(t *testing.T) {
		c := newTestClient("ws://server/ws/runner", &fakeExecutor{})
		c.cfg.Version = "dev"

		c.handleUpdate(Frame{Type: FrameUpdate, Version: "v0.2.0", URL: "http://unused"})

		c.mu.Lock()
		defer c.mu.Unlock()
		assert.Nil(t, c.pendingUpdate)
	})

	t.Run("deferred while a job is running, never touching the executable", func(t *testing.T) {
		c := newTestClient("ws://server/ws/runner", &fakeExecutor{})
		c.cfg.Version = "v0.1.6"
		origExeFn := runnerExecutableFn
		runnerExecutableFn = func() (string, error) {
			t.Fatal("applyUpdateFrame must not run while a job is busy")
			return "", nil
		}
		t.Cleanup(func() { runnerExecutableFn = origExeFn })

		_, cancel := context.WithCancel(context.Background())
		c.mu.Lock()
		c.jobID = "d1"
		c.job = &jobStop{end: cancel}
		c.mu.Unlock()
		t.Cleanup(cancel)

		frame := Frame{Type: FrameUpdate, Version: "v0.2.0", URL: "http://unused"}
		c.handleUpdate(frame)

		c.mu.Lock()
		defer c.mu.Unlock()
		require.NotNil(t, c.pendingUpdate)
		assert.Equal(t, frame, *c.pendingUpdate)
		assert.NotNil(t, c.job, "handleUpdate must not touch the running job's state")
	})

	t.Run("applied immediately when idle", func(t *testing.T) {
		body := "new-binary-bytes"
		sum := sha256.Sum256([]byte(body))
		sha := hex.EncodeToString(sum[:])
		srv := httptest.NewServer(signedRelease("v0.2.0", body, func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(body)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		}))
		t.Cleanup(srv.Close)
		exe := writeExe(t, "old-binary")
		calls := stubReexec(t)
		origExeFn := runnerExecutableFn
		runnerExecutableFn = func() (string, error) { return exe, nil }
		t.Cleanup(func() { runnerExecutableFn = origExeFn })

		c := newTestClient("ws://server/ws/runner", &fakeExecutor{})
		c.cfg.Version = "v0.1.6"
		c.handleUpdate(Frame{Type: FrameUpdate, Version: "v0.2.0", URL: srv.URL, Sha256: sha})

		assert.Equal(t, []string{exe}, calls.Calls())
	})
}

func TestClient_jobFinished(t *testing.T) {
	t.Run("clears the job, and the update that waited for it is applied", func(t *testing.T) {
		body := "new-binary-bytes"
		sum := sha256.Sum256([]byte(body))
		sha := hex.EncodeToString(sum[:])
		srv := httptest.NewServer(signedRelease("v0.2.0", body, func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(body)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		}))
		t.Cleanup(srv.Close)
		exe := writeExe(t, "old-binary")
		calls := stubReexec(t)
		origExeFn := runnerExecutableFn
		runnerExecutableFn = func() (string, error) { return exe, nil }
		t.Cleanup(func() { runnerExecutableFn = origExeFn })

		c := newTestClient("ws://server/ws/runner", &fakeExecutor{})
		_, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		frame := Frame{Type: FrameUpdate, Version: "v0.2.0", URL: srv.URL, Sha256: sha}
		c.mu.Lock()
		c.jobID = "d1"
		c.job = &jobStop{end: cancel}
		c.pendingUpdate = &frame
		c.mu.Unlock()

		c.jobFinished("d1")
		c.applyDeferredUpdate()

		c.mu.Lock()
		assert.Nil(t, c.job)
		assert.Empty(t, c.jobID)
		assert.Nil(t, c.pendingUpdate)
		c.mu.Unlock()
		assert.Equal(t, []string{exe}, calls.Calls())
	})

	t.Run("ignores a stale job id", func(t *testing.T) {
		c := newTestClient("ws://server/ws/runner", &fakeExecutor{})
		_, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		c.mu.Lock()
		c.jobID = "current"
		c.job = &jobStop{end: cancel}
		c.mu.Unlock()

		c.jobFinished("stale")

		c.mu.Lock()
		assert.Equal(t, "current", c.jobID)
		assert.NotNil(t, c.job)
		c.mu.Unlock()
	})
}
