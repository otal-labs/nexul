package runner

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const freshList = "nexul-scan-list-1799999000"

// TestShellExecutor_ScanImages_WhatStopsTheWholeScan: a machine that can't scan says why and starts no scanner.
func TestShellExecutor_ScanImages_WhatStopsTheWholeScan(t *testing.T) {
	t.Parallel()
	down := errors.New("no route to host")
	for name, tt := range map[string]struct {
		spoil func(*scanDockerHost, *ShellExecutor)
		want  string
	}{
		"no container is there":       {func(d *scanDockerHost, _ *ShellExecutor) { d.broken = map[string]error{"docker inspect": down} }, "none of the stack's containers is on the machine"},
		"Docker says no image":        {func(d *scanDockerHost, _ *ShellExecutor) { d.images = map[string]string{"web": "sha256:aaa"} }, "did not say which image"},
		"Docker is too old":           {func(d *scanDockerHost, _ *ShellExecutor) { d.version = "19.3" }, "scanning needs Docker"},
		"Docker's version is no word": {func(d *scanDockerHost, _ *ShellExecutor) { d.version = "dev" }, "which says nothing"},
		"Docker does not answer":      {func(d *scanDockerHost, _ *ShellExecutor) { d.broken = map[string]error{"docker version": down} }, "no route to host"},
		"the scanner can't be had": {func(d *scanDockerHost, _ *ShellExecutor) {
			d.broken = map[string]error{"image inspect --format {{.Id}}": down, "docker pull": down}
		}, "could not be downloaded from Docker Hub"},
		"the lists can't be read": {func(d *scanDockerHost, _ *ShellExecutor) { d.broken = map[string]error{"volume ls": down} }, "no route to host"},
		"no list, and none to be had": {func(d *scanDockerHost, _ *ShellExecutor) {
			d.volumes, d.broken = nil, map[string]error{"db update": down}
		}, "list of known vulnerabilities could not be downloaded"},
		"no list, and no volume for one": {func(d *scanDockerHost, _ *ShellExecutor) {
			d.volumes, d.broken = nil, map[string]error{"volume create": down}
		}, "could not be downloaded"},
		"no list, and no known disk": {func(d *scanDockerHost, e *ShellExecutor) {
			d.volumes = nil
			e.scans.freeDisk = func(string) (int64, error) { return 0, errors.New("statfs: not permitted") }
		}, "can't be read"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := &scanDockerHost{volumes: []string{freshList}}
			e := scanExecutor(t, d, time.Unix(1_800_000_000, 0))
			tt.spoil(d, e)
			_, err := e.ScanImages(t.Context(), []string{"web"})
			require.ErrorContains(t, err, tt.want)
			assert.Empty(t, d.lines("docker create"), "no image was scanned")
			assert.Empty(t, slices.DeleteFunc(d.volumes, func(v string) bool { return v == freshList }), "a list half fetched is gone")
		})
	}
}

// TestShellExecutor_ScanImages_AnImageThatCannotBeScannedSaysWhy: its row has the reason, so its lack of findings is not read
// as clean, and its copy goes.
func TestShellExecutor_ScanImages_AnImageThatCannotBeScannedSaysWhy(t *testing.T) {
	t.Parallel()
	down := errors.New("no space left on device")
	answer := func(step string, reply func(out io.Writer) error) func(*scanDockerHost, *ShellExecutor) {
		return func(_ *scanDockerHost, e *ShellExecutor) {
			quick := e.pipe
			e.pipe = func(ctx context.Context, in io.Reader, out io.Writer, name string, args ...string) error {
				if args[0] == step {
					return reply(out)
				}
				return quick(ctx, in, out, name, args...)
			}
		}
	}
	for name, tt := range map[string]struct {
		spoil func(*scanDockerHost, *ShellExecutor)
		want  string
	}{
		"its size is no number":     {func(d *scanDockerHost, _ *ShellExecutor) { d.size = "big" }, "read the image's size"},
		"it can't be looked at":     {func(d *scanDockerHost, _ *ShellExecutor) { d.broken = map[string]error{"{{.Size}}": down} }, "no space left"},
		"no container for it":       {func(d *scanDockerHost, _ *ShellExecutor) { d.broken = map[string]error{"docker create": down} }, "no space left"},
		"it could not be saved":     {answer("save", func(io.Writer) error { return down }), "copy the image"},
		"the scanner broke":         {answer("start", func(io.Writer) error { return down }), "the scanner failed"},
		"the scanner says no JSON":  {answer("start", func(out io.Writer) error { _, err := io.WriteString(out, "panic"); return err }), "read the scanner's answer"},
		"the scanner says too much": {answer("start", func(out io.Writer) error { _, err := out.Write(make([]byte, scanOutput+1)); return err }), "the scanner failed"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := &scanDockerHost{volumes: []string{freshList}}
			e := scanExecutor(t, d, time.Unix(1_800_000_000, 0))
			tt.spoil(d, e)
			r, err := e.ScanImages(t.Context(), []string{"web"})
			require.NoError(t, err)
			require.Len(t, r.Images, 1)
			assert.Contains(t, r.Images[0].Error, tt.want)
			assert.False(t, r.Images[0].NotReached)
			assert.Empty(t, r.Findings)
			assert.Equal(t, "docker rm --force --volumes c1", d.ran[len(d.ran)-1])
		})
	}
}

func TestShellExecutor_ScanImages_ACancelIsNoReport(t *testing.T) {
	t.Parallel()
	for _, at := range []string{"docker inspect", "db status", "docker create"} {
		d := &scanDockerHost{volumes: []string{freshList}}
		e := scanExecutor(t, d, time.Unix(1_800_000_000, 0))
		ctx, cancel := context.WithCancel(t.Context())
		run := e.cmd
		e.cmd = func(c context.Context, dir string, logf func(string), name string, args ...string) error {
			if strings.Contains(name+" "+strings.Join(args, " "), at) {
				cancel()
				return c.Err()
			}
			return run(c, dir, logf, name, args...)
		}
		e.rawCmd = e.cmd
		_, err := e.ScanImages(ctx, []string{"web"})
		require.ErrorIs(t, err, context.Canceled, at)
		cancel()
	}
}

func TestClearScanner_LeavesNothingOfItOnTheMachine(t *testing.T) {
	t.Parallel()
	d := &scanDockerHost{volumes: []string{freshList, "nexul-scan-list-1799998000"}}
	e := scanExecutor(t, d, time.Unix(1_800_000_000, 0))
	e.ClearScanner(t.Context())
	assert.Empty(t, d.volumes)
	assert.Len(t, d.lines("docker rm --force --volumes c1"), 1)
	assert.Len(t, d.lines("docker rmi -- "+scannerImage), 1)

	d = &scanDockerHost{volumes: []string{freshList}}
	e = scanExecutor(t, d, time.Unix(1_800_000_000, 0))
	d.broken = map[string]error{"volume ls": errors.New("no route to host")}
	e.ClearScanner(t.Context())
	assert.Empty(t, d.lines("docker rmi"), "the scanner stays with a list it could not name")

	free, err := e.takeScanTurn(t.Context())
	require.NoError(t, err)
	defer free()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	before := len(d.lines("docker"))
	e.ClearScanner(ctx)
	e.FinishScan(ctx)
	_, err = e.ScanImages(ctx, []string{"web"})
	require.Error(t, err)
	assert.Len(t, d.lines("docker rm "), 1, "nothing is taken from a scan another runner has going")
	assert.LessOrEqual(t, before, len(d.lines("docker")))
}

// clearedScanner notes that its scanner was cleared.
type clearedScanner struct {
	*fakeExecutor
	cleared chan struct{}
}

func (c clearedScanner) ClearScanner(context.Context) { c.cleared <- struct{}{} }

func TestHandler_ClearScanners_AsksOnlyRunnersThatKnowIt(t *testing.T) {
	t.Parallel()
	exec := clearedScanner{&fakeExecutor{}, make(chan struct{}, 1)}
	h := connectLogsRunner(t, exec)
	h.connOnMachine("m1").version = lastWithoutImageScan
	h.ClearScanners(t.Context())
	h.connOnMachine("m1").version = "v9.0.0"
	h.ClearScanners(t.Context())
	select {
	case <-exec.cleared:
	case <-time.After(3 * time.Second):
		t.Fatal("the runner was not asked")
	}
	require.NoError(t, h.WakeStack(t.Context(), "m1", "web", "run", "", nil), "a frame sent after it was answered, so no second clear is on its way")
	assert.Empty(t, exec.cleared, "the older one was not asked")
}
