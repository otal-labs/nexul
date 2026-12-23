package runner

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/otal-labs/nexul/internal/platform/release"
)

// handleUpdate applies an update frame when the runner is idle, or keeps it until its work has ended: replacing the binary
// replaces the process, and the work with it.
func (c *Client) handleUpdate(frame Frame) {
	defer c.contained(frame, nil)
	if c.cfg.Version == "dev" {
		c.log.Info("update frame ignored: dev build", "runner", c.cfg.Name)
		return
	}
	c.mu.Lock()
	c.pendingUpdate = &frame
	c.mu.Unlock()
	c.applyDeferredUpdate()
}

// jobFinished marks the runner idle once id's job sent its result frame or returned. Guarded on id still matching the current job so a
// stale send from a job startJob already superseded can't clear the new job's state (mirrors cancelJob's own id guard).
func (c *Client) jobFinished(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.jobID == id {
		c.job = nil
		c.jobID = ""
	}
}

// jobRunning reports whether a job, a teardown or a build for another machine runs, a cancelled job that has not returned included. Callers hold c.mu.
func (c *Client) jobRunning() bool {
	if len(c.imageBuilds) > 0 {
		return true
	}
	if c.jobDone == nil {
		return c.job != nil
	}
	select {
	case <-c.jobDone:
		return c.job != nil
	default:
		return true
	}
}

// applyDeferredUpdate applies the update that waits, once nothing runs; whatever ends work calls it. One that fails goes on
// waiting, for the next time work ends.
func (c *Client) applyDeferredUpdate() {
	c.updateMu.Lock()
	defer c.updateMu.Unlock()
	c.mu.Lock()
	pending := c.pendingUpdate
	if pending == nil || c.jobRunning() || c.shellsRunning() {
		c.mu.Unlock()
		return
	}
	// The scan calls this again once it is gone, so waiting here for it would wait for ourselves.
	if c.yieldScan() != nil {
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()
	c.applyUpdateFrame(pending)
}

// applyUpdateFrame resolves the running executable and applies frame, logging the outcome; a failed update
// leaves the runner exactly as it was, connected and running the old binary.
func (c *Client) applyUpdateFrame(frame *Frame) {
	defer c.contained(*frame, nil)
	exe, err := runnerExecutableFn()
	if err != nil {
		c.log.Error("update failed: resolve executable", "runner", c.cfg.Name, "error", err)
		return
	}
	ctx, cancel := context.WithTimeout(c.life, updateTimeout)
	defer cancel()
	newExe, err := downloadUpdate(ctx, *frame, c.cfg.Credential, exe, c.cfg.ReleaseKeys)
	if err == nil {
		err = c.replaceWith(frame, newExe, exe)
	}
	if err != nil {
		c.log.Error("update failed", "runner", c.cfg.Name, "version", frame.Version, "keeps", c.cfg.Version, "error", err)
	}
	// The process is replaced in place on success; reaching this line means it wasn't.
}

// updateTimeout bounds one download, which no connection bounds: a stalled one would hold up every later update.
const updateTimeout = 15 * time.Minute

// replaceWith swaps the downloaded binary in and re-execs, unless work started during the download: the update then waits
// for it, and the download with it. Both locks are held to the end, so no job and no shell job starts under the swap.
func (c *Client) replaceWith(frame *Frame, newExe, exe string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.shellMu.Lock()
	defer c.shellMu.Unlock()
	if c.jobRunning() || c.shellsRunningLocked() {
		c.log.Info("update deferred until the running work ends", "runner", c.cfg.Name, "version", frame.Version)
		return nil
	}
	if err := swapAndReexec(newExe, exe); err != nil {
		return err
	}
	if c.pendingUpdate == frame {
		c.pendingUpdate = nil
	}
	return nil
}

// runnerExecutableFn resolves the running binary's path; a package var so tests can point it at a temp file
// instead of the test binary itself.
var runnerExecutableFn = runnerExecutable

// reexecFn replaces the running process with the updated binary; a package var so tests can stub out the actual
// process replacement (reexec never returns on success on unix, which would kill the test binary).
var reexecFn = reexec

// runnerExecutable resolves the running binary's real path, following symlinks so the update swaps the actual
// file rather than a link to it.
func runnerExecutable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("resolve executable: %w", err)
	}
	resolved, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return "", fmt.Errorf("resolve executable symlinks: %w", err)
	}
	return resolved, nil
}

// downloadUpdate downloads frame's binary to "<exe>.new" and checks it against the release's signed checksums, deleting a
// partial or wrong download. One already there with that checksum is used as it is. It never touches exe. The sum in the
// frame is the instance's word only, so it is not used: runners from before signing need it there.
func downloadUpdate(ctx context.Context, frame Frame, credential, exe string, keys []ed25519.PublicKey) (string, error) {
	want, err := signedSum(ctx, frame, credential, keys)
	if err != nil {
		return "", err
	}
	newExe := exe + ".new"
	if fileSum(newExe) == want {
		return newExe, nil
	}
	body, err := getUpdate(ctx, frame.URL, credential)
	if err != nil {
		return "", err
	}
	return newExe, errors.Join(downloadTo(newExe, body, want), body.Close())
}

// signedSum is this machine's runner binary's sha256 in frame's release, from checksums signed with one of keys. The
// instance serves both files beside the binary.
func signedSum(ctx context.Context, frame Frame, credential string, keys []ed25519.PublicKey) (string, error) {
	var files [2][]byte
	for i, name := range []string{release.ChecksumsFile, release.SignatureFile} {
		u, err := url.Parse(frame.URL)
		if err != nil {
			return "", fmt.Errorf("parse the update's address: %w", err)
		}
		body, err := getUpdate(ctx, u.JoinPath("..", name).String(), credential)
		if err != nil {
			return "", fmt.Errorf("%w %s: the instance did not give its %s: %w", release.ErrUntrusted, frame.Version, name, err)
		}
		files[i], err = io.ReadAll(io.LimitReader(body, 1<<20))
		if err = errors.Join(err, body.Close()); err != nil {
			return "", fmt.Errorf("read %s: %w", name, err)
		}
	}
	sums, err := release.VerifyChecksums(keys, frame.Version, files[0], files[1])
	if err != nil {
		return "", err
	}
	name, _ := AssetName(runtime.GOOS + "-" + runtime.GOARCH)
	if sums[name] == "" {
		return "", fmt.Errorf("%w %s: its %s lists no runner for %s/%s", release.ErrUntrusted, frame.Version, release.ChecksumsFile, runtime.GOOS, runtime.GOARCH)
	}
	return sums[name], nil
}

// getUpdate opens one of a release's files on the instance.
func getUpdate(ctx context.Context, address, credential string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, fmt.Errorf("build update request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+credential)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download update: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, errors.Join(fmt.Errorf("download update: status %d", resp.StatusCode), resp.Body.Close())
	}
	return resp.Body, nil
}

// swapAndReexec puts newExe in exe's place, keeping the old binary as "<exe>.old", and re-execs. When either step fails
// the old binary is back at exe, where the service starts it.
func swapAndReexec(newExe, exe string) error {
	oldExe := exe + ".old"
	if err := swapBinary(newExe, exe, oldExe); err != nil {
		_ = os.Remove(newExe) //nolint:errcheck // best-effort: the swap's error is the one to report
		return err
	}
	if err := reexecFn(exe, os.Args[1:], os.Environ()); err != nil {
		return errors.Join(fmt.Errorf("start the new binary: %w", err), os.Rename(oldExe, exe))
	}
	return nil
}

// swapBinary renames newExe over exe, so a binary is there at every moment. Windows cannot replace a running binary, and
// some file systems have no hard links to keep the old one by: there the old one steps aside first, and comes back when
// the new one cannot take its place.
func swapBinary(newExe, exe, oldExe string) error {
	_ = os.Remove(oldExe) //nolint:errcheck // absent before the first update
	if runtime.GOOS != "windows" && os.Link(exe, oldExe) == nil {
		if err := os.Rename(newExe, exe); err != nil {
			return fmt.Errorf("rename new binary into place: %w", err)
		}
		return nil
	}
	if err := os.Rename(exe, oldExe); err != nil {
		return fmt.Errorf("rename current binary: %w", err)
	}
	if err := os.Rename(newExe, exe); err != nil {
		return errors.Join(fmt.Errorf("rename new binary into place: %w", err), os.Rename(oldExe, exe))
	}
	return nil
}

// fileSum is the file's sha256 in hex, or "" when it cannot be read.
func fileSum(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }() //nolint:errcheck // only read from
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

// downloadTo streams body to path as an executable (0755), verifying its sha256 against want. A write failure or checksum mismatch deletes the partial file.
func downloadTo(path string, body io.Reader, want string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	h := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(f, h), body)
	if copyErr == nil {
		// Renamed over the running binary before it is on disk, a power cut would leave an empty file there.
		copyErr = f.Sync()
	}
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(path) //nolint:errcheck // best-effort: the copy error is the one to report
		return fmt.Errorf("write %s: %w", path, copyErr)
	}
	if closeErr != nil {
		_ = os.Remove(path) //nolint:errcheck // best-effort: the close error is the one to report
		return fmt.Errorf("close %s: %w", path, closeErr)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		_ = os.Remove(path) //nolint:errcheck // best-effort: the checksum error is the one to report
		return fmt.Errorf("checksum mismatch: got %s want %s", got, want)
	}
	return nil
}
