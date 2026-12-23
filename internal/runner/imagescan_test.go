package runner

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/imagescan"
)

const grypeSays = `{"matches":[
 {"vulnerability":{"id":"CVE-2026-1","severity":"Critical","dataSource":"https://example.com/1","fix":{"versions":["3.1"],"state":"fixed"}},"artifact":{"name":"openssl","version":"3.0","type":"deb"}},
 {"vulnerability":{"id":"CVE-2026-1","severity":"Critical","dataSource":"https://example.com/1","fix":{"versions":["3.1"],"state":"fixed"}},"artifact":{"name":"openssl","version":"2.9","type":"deb"}},
 {"vulnerability":{"id":"CVE-2026-2","severity":"High","fix":{"versions":[],"state":"wont-fix"}},"artifact":{"name":"zlib","version":"1.2","type":"deb"}}],
 "distro":{"name":"debian","version":"11"}}`

// scanDockerHost is a machine's Docker as a scan sees it.
type scanDockerHost struct {
	mu      sync.Mutex
	ran     []string
	volumes []string
	version string
	// broken names what fails: a command that starts so answers its error.
	broken map[string]error
	size   string
	// images is what each container runs; one it does not name runs acme/api.
	images map[string]string
}

func (d *scanDockerHost) run(_ context.Context, _ string, logf func(string), name string, args ...string) error {
	line := name + " " + strings.Join(args, " ")
	d.mu.Lock()
	defer d.mu.Unlock()
	d.ran = append(d.ran, line)
	for part, err := range d.broken {
		if strings.Contains(line, part) {
			return err
		}
	}
	switch {
	case strings.HasPrefix(line, "docker inspect"):
		logf(cmp.Or(d.images[args[len(args)-1]], "sha256:aaa acme/api:1.2") + "\n")
	case strings.HasPrefix(line, "docker version"):
		logf(d.version)
	case strings.HasPrefix(line, "docker info"):
		logf("/var/lib/docker")
	case strings.HasPrefix(line, "docker image inspect --format {{.Size}}"):
		logf(d.size + " linux/arm64/v8")
	case strings.HasPrefix(line, "docker volume ls"):
		logf(strings.Join(d.volumes, "\n"))
	case strings.HasPrefix(line, "docker volume create"):
		d.volumes = append(d.volumes, args[len(args)-1])
	case strings.HasPrefix(line, "docker volume rm"):
		d.volumes = without(d.volumes, args[len(args)-1])
	case strings.HasPrefix(line, "docker ps"):
		logf("c1")
	case strings.Contains(line, "db status"):
		if strings.Contains(line, "-1000:") {
			return errors.New("no database")
		}
		logf(`{"built":"2026-12-22T06:20:55Z","valid":true}`)
	}
	return nil
}

func without(all []string, name string) []string {
	var out []string
	for _, v := range all {
		if v != name {
			out = append(out, v)
		}
	}
	return out
}

func (d *scanDockerHost) lines(part string) []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []string
	for _, l := range d.ran {
		if strings.Contains(l, part) {
			out = append(out, l)
		}
	}
	return out
}

func scanExecutor(t *testing.T, d *scanDockerHost, now time.Time) *ShellExecutor {
	t.Helper()
	d.version, d.size = "29.1.3", "1000"
	e := newTestExecutor(d.run)
	e.stateDir = t.TempDir()
	e.scans = scanHost{
		diskEvery: time.Millisecond,
		freeDisk:  func(string) (int64, error) { return 100 << 30, nil }, freeMemory: func() (int64, bool) { return 8 << 30, true },
		now: func() time.Time { return now },
	}
	e.pipe = func(_ context.Context, in io.Reader, out io.Writer, _ string, args ...string) error {
		d.mu.Lock()
		d.ran = append(d.ran, "pipe docker "+strings.Join(args, " "))
		d.mu.Unlock()
		if in != nil {
			_, err := io.Copy(io.Discard, in)
			return err
		}
		_, err := io.WriteString(out, map[string]string{"save": "layers", "start": grypeSays}[args[0]])
		return err
	}
	return e
}

// TestShellExecutor_ScanImages: the scanner has the image's copy and the list, no network and no way to Docker, one image is
// scanned once for the containers that run it, and nothing but the newest list is left.
func TestShellExecutor_ScanImages(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	d := &scanDockerHost{volumes: []string{"nexul-scan-list-1000", "nexul-scan-list-1799999000", "nexul-scan-list-1799998000"}}
	e := scanExecutor(t, d, now)
	r, err := e.ScanImages(t.Context(), []string{"api-web-1", "api-worker-1"})
	require.NoError(t, err)

	require.Len(t, r.Images, 1)
	assert.Equal(t, imagescan.Image{Image: "acme/api", Ref: "acme/api:1.2", Containers: []string{"api-web-1", "api-worker-1"}, OS: "debian 11"}, r.Images[0])
	require.Len(t, r.Findings, 2)
	assert.Equal(t, "3.0, 2.9", r.Findings[0].Installed)
	assert.Equal(t, "3.1", r.Findings[0].Fixed)
	assert.Equal(t, imagescan.Critical, r.Findings[0].Severity)
	assert.Empty(t, r.Findings[1].Fixed, "one the distribution won't fix has no fixed version")

	created := d.lines("docker create")
	require.Len(t, created, 1)
	for _, held := range []string{"--network none", "--memory 1073741824", "--cap-drop ALL", "--read-only", "nexul-scan-list-1799999000:/list:ro", scannerImage + " oci-dir:/work"} {
		assert.Contains(t, created[0], held)
	}
	assert.Len(t, d.lines("save --platform linux/arm64/v8 -- sha256:aaa"), 1, "by its id: an image built here has no registry's name")
	assert.Empty(t, d.lines("docker.sock"))
	assert.Empty(t, d.lines("db update"), "the list is not a day old")
	assert.Equal(t, []string{"nexul-scan-list-1799999000"}, d.volumes)
	assert.Equal(t, "docker rm --force --volumes c1", d.ran[len(d.ran)-1])
}

func TestShellExecutor_ScanImages_WithoutANewList(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	offline := map[string]error{"db update": errors.New("no route to host")}

	d := &scanDockerHost{broken: offline}
	_, err := scanExecutor(t, d, now).ScanImages(t.Context(), []string{"web"})
	require.ErrorContains(t, err, "could not be downloaded: no route to host")
	assert.Empty(t, d.volumes, "the volume of a failed download goes")
	assert.Empty(t, d.lines("docker create"))

	d = &scanDockerHost{broken: offline, volumes: []string{"nexul-scan-list-1799000000"}}
	r, err := scanExecutor(t, d, now).ScanImages(t.Context(), []string{"web"})
	require.NoError(t, err)
	assert.Contains(t, r.ListNote, "no route to host")
	assert.Equal(t, 2026, r.ListBuiltAt.Year())
	assert.Equal(t, []string{"nexul-scan-list-1799000000"}, d.volumes)

	d = &scanDockerHost{volumes: []string{"nexul-scan-list-1799000000"}}
	_, err = scanExecutor(t, d, now).ScanImages(t.Context(), []string{"web"})
	require.NoError(t, err)
	assert.Equal(t, []string{"nexul-scan-list-1800000000"}, d.volumes, "a new list takes the old one's place")
}

func TestShellExecutor_ScanImages_LeavesASmallMachineAlone(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	d := &scanDockerHost{}
	e := scanExecutor(t, d, now)
	e.scans.freeMemory = func() (int64, bool) { return 500 << 20, true }
	_, err := e.ScanImages(t.Context(), []string{"web"})
	require.ErrorContains(t, err, "the machine has 0.5 GB free")

	e = scanExecutor(t, d, now)
	e.scans.freeDisk = func(string) (int64, error) { return 9 << 30, nil }
	_, err = e.ScanImages(t.Context(), []string{"web"})
	require.ErrorContains(t, err, "needs 10.0 GB of free disk")

	e = scanExecutor(t, d, now)
	e.scans.freeDisk = func(string) (int64, error) { return 0, errors.New("permission denied") }
	_, err = e.ScanImages(t.Context(), []string{"web"})
	require.ErrorContains(t, err, "can't be read", "nothing would stop an image that unpacks without end")

	e = scanExecutor(t, d, now)
	d.version = "24.0.7"
	_, err = e.ScanImages(t.Context(), []string{"web"})
	require.ErrorContains(t, err, "needs Docker 25 or newer")

	e = scanExecutor(t, d, now)
	d.size = "21474836480"
	r, err := e.ScanImages(t.Context(), []string{"web"})
	require.NoError(t, err)
	assert.Contains(t, r.Images[0].Error, "images over 10.0 GB are not scanned")
	assert.Empty(t, d.lines("docker create"))
}

// TestClient_AScanGivesWayToADeploy: a scan never shares the machine with a build. The deploy waits until nothing of the scan
// is left, and a scan asked for while a deploy runs does not start.
func TestClient_AScanGivesWayToADeploy(t *testing.T) {
	exec := &orderExecutor{letGo: map[string]chan struct{}{"d1": make(chan struct{})}, done: make(chan string, 4)}
	exec.scanStarted, exec.scanCleaned, exec.scanGate = make(chan []string, 2), make(chan struct{}), make(chan struct{})
	close(exec.letGo["d1"])
	c := NewClient(ClientConfig{Executor: exec, Logger: testLogger()})
	answers := make(chan Frame, 2)
	c.startScan(t.Context(), Frame{Type: FrameImageScan, ID: "s1", ScanContainers: []string{"web"}}, func(a Frame) { answers <- a })
	assert.Equal(t, []string{"web"}, <-exec.scanStarted)

	c.startJob(t.Context(), nil, Frame{Type: FrameAssignBuild, ID: "d1", StackSlug: "api"})
	select {
	case got := <-exec.done:
		t.Fatalf("%s ran beside the scan", got)
	case <-time.After(50 * time.Millisecond):
	}
	c.startScan(t.Context(), Frame{Type: FrameImageScan, ID: "s2", ScanContainers: []string{"web"}}, func(a Frame) { answers <- a })
	assert.True(t, (<-answers).Interrupted)
	assert.Empty(t, exec.scanStarted)
	close(exec.scanCleaned)
	assert.True(t, (<-answers).Interrupted, "the server asks for the first one again")
	assert.Equal(t, "d1", <-exec.done)
}

func TestScanAnswer(t *testing.T) {
	exec := &fakeExecutor{scanStarted: make(chan []string, 1), scanCleaned: make(chan struct{}), scanGate: make(chan struct{})}
	close(exec.scanCleaned)
	ctx, cancel := context.WithCancelCause(t.Context())
	cancel(errScanYields)
	a := scanAnswer(ctx, exec, []string{"web"})
	assert.True(t, a.Interrupted)
	assert.Equal(t, "a deploy took the machine over", a.Error)

	ctx, cancel = context.WithCancelCause(t.Context())
	cancel(errors.New("the scan took longer than 30m0s"))
	<-exec.scanStarted
	a = scanAnswer(ctx, exec, []string{"web"})
	assert.False(t, a.Interrupted)
	assert.Contains(t, a.Error, "took longer")
}

func TestLastSaid_IsTheReasonWithoutTheCommand(t *testing.T) {
	args := []string{"run", "--rm", scannerImage, "db", "update"}
	err := lastSaid(fmt.Errorf("%s: %s", cmdString("docker", args), "[0000]  WARN no update\n[0002] ERROR no route to host"), args)
	assert.Equal(t, "no route to host", err.Error())
	require.NoError(t, lastSaid(nil, args))
}

// TestHandler_ScanImages goes over a runner's real connection: the report fits its frames, and a runner of a release from before
// scans is never asked.
func TestHandler_ScanImages(t *testing.T) {
	exec := &fakeExecutor{scanStarted: make(chan []string, 1), scanGate: make(chan struct{}), scanCleaned: make(chan struct{})}
	close(exec.scanGate)
	h := connectLogsRunner(t, exec)
	h.connOnMachine("m1").version = lastWithoutImageScan
	_, interrupted, err := h.ScanImages(t.Context(), "m1", []string{"web"})
	require.NoError(t, err)
	assert.True(t, interrupted, "it is asked again once it has updated itself")
	assert.False(t, h.CanScanOn("m1"))
	assert.Empty(t, exec.scanStarted)

	h.connOnMachine("m1").version = "v9.0.0"
	r, interrupted, err := h.ScanImages(t.Context(), "m1", []string{"web"})
	require.NoError(t, err)
	assert.False(t, interrupted)
	assert.Equal(t, []string{"web"}, <-exec.scanStarted)
	assert.Equal(t, "acme/api", r.Images[0].Image)
}

// TestShellExecutor_ScanImages_EndsWhenTheDiskRunsLow: an image can unpack to any size, so what is free is watched while the
// scanner writes, on the disk Docker keeps its volumes on.
func TestShellExecutor_ScanImages_EndsWhenTheDiskRunsLow(t *testing.T) {
	for _, step := range []string{"cp", "start"} {
		t.Run(step, func(t *testing.T) {
			d := &scanDockerHost{volumes: []string{"nexul-scan-list-1799999000"}}
			e := scanExecutor(t, d, time.Unix(1_800_000_000, 0))
			var low atomic.Bool
			e.scans.freeDisk = func(path string) (int64, error) {
				assert.Equal(t, "/var/lib/docker", path)
				if low.Load() {
					return scanSpareDisk - 1, nil
				}
				return 100 << 30, nil
			}
			quick := e.pipe
			e.pipe = func(ctx context.Context, in io.Reader, out io.Writer, name string, args ...string) error {
				if args[0] != step {
					return quick(ctx, in, out, name, args...)
				}
				low.Store(true)
				<-ctx.Done()
				return ctx.Err()
			}
			r, err := e.ScanImages(t.Context(), []string{"web"})
			require.NoError(t, err)
			assert.Equal(t, "scanning it left less than 2.0 GB of disk free, so it was ended", r.Images[0].Error)
			assert.Equal(t, "docker rm --force --volumes c1", d.ran[len(d.ran)-1], "its copy goes at once")
		})
	}
}

// TestShellExecutor_ScanImages_SaysWhatItDidNotRead: a container that can't be looked at is no clean one, and when the time is
// over what was read is kept and the rest named.
func TestShellExecutor_ScanImages_SaysWhatItDidNotRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := &scanDockerHost{volumes: []string{"nexul-scan-list-1799999000"}, broken: map[string]error{"-- broken": errors.New("daemon is busy")},
			images: map[string]string{"web": "sha256:aaa acme/web:1", "api": "sha256:bbb acme/api:1", "db": "sha256:ccc acme/db:1"}}
		e := scanExecutor(t, d, time.Unix(1_800_000_000, 0))
		e.stateDir = "" // the lock's own wait needs no clock of its own here
		e.tempDir = t.TempDir()
		quick, scans := e.pipe, 0
		e.pipe = func(ctx context.Context, in io.Reader, out io.Writer, name string, args ...string) error {
			if args[0] == "start" {
				if scans++; scans == 2 {
					<-ctx.Done()
					return ctx.Err()
				}
			}
			return quick(ctx, in, out, name, args...)
		}
		ctx, cancel := context.WithTimeoutCause(t.Context(), time.Minute, errScanLimit)
		defer cancel()
		r, err := e.ScanImages(ctx, []string{"broken", "web", "api", "db"})
		require.NoError(t, err)
		require.Len(t, r.Images, 4)
		assert.Equal(t, []string{"broken"}, r.Images[0].Containers)
		assert.Contains(t, r.Images[0].Error, "could not be looked at: daemon is busy")
		assert.Equal(t, "acme/web", r.Images[1].Image)
		assert.Empty(t, r.Images[1].Error)
		assert.Len(t, r.Findings, 2)
		for _, im := range r.Images[2:] {
			assert.True(t, im.NotReached)
			assert.Contains(t, im.Error, "30 minutes were over")
		}
	})
}

// TestShellExecutor_ScanImages_KeepsWhyItFailed: ending the watch on the disk is no reason of its own.
func TestShellExecutor_ScanImages_KeepsWhyItFailed(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	d := &scanDockerHost{volumes: []string{"nexul-scan-list-1799999000"}, broken: map[string]error{"docker create": errors.New("no such runtime")}}
	r, err := scanExecutor(t, d, now).ScanImages(t.Context(), []string{"web"})
	require.NoError(t, err)
	assert.Equal(t, "no such runtime", r.Images[0].Error)

	d = &scanDockerHost{volumes: []string{"nexul-scan-list-1799999000"}}
	e := scanExecutor(t, d, now)
	quick := e.pipe
	e.pipe = func(ctx context.Context, in io.Reader, out io.Writer, name string, args ...string) error {
		if args[0] == "start" {
			return errors.New("unreadable layer")
		}
		return quick(ctx, in, out, name, args...)
	}
	r, err = e.ScanImages(t.Context(), []string{"web"})
	require.NoError(t, err)
	assert.Equal(t, "the scanner failed: unreadable layer", r.Images[0].Error)
}
