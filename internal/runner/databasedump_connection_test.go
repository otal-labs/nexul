//go:build !windows

package runner

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// connectDumps is a server with a runner on box that works on the rig's folder and shell.
func connectDumps(t *testing.T, r *dumpRig) *Handler {
	t.Helper()
	repo := newFakeRunnerRepo()
	h := NewHandler(HandlerConfig{Bus: newFakeBus(), Repo: repo, Machines: repo.machines, Logger: testLogger(), HeartbeatInterval: time.Second, MissedHeartbeats: 3, WriteTimeout: time.Second})
	srv := serveRunners(t, streamMux(h))
	startHandler(t, h, t.Context())
	credential := repo.enrolled("r-box", "box", "box")
	require.NoError(t, repo.machines.Update(t.Context(), "m-box", MachinePatch{StackRoot: r.root}))
	runClient(t, NewClient(ClientConfig{
		URL: wsURL(srv) + "/ws/runner", StreamURL: wsURL(srv) + "/api/runners/streams", Credential: credential, Name: "box", Logger: testLogger(), Executor: r.e,
		HeartbeatInterval: time.Second, ConnectTimeout: 2 * time.Second, BackoffBase: 5 * time.Millisecond, BackoffMax: 50 * time.Millisecond,
	}))
	eventually(t, 3*time.Second, func() bool { return h.connOnMachine("box") != nil })
	h.connOnMachine("box").version = "v9.0.0"
	return h
}

func dumpWork(action, file, script string) DumpWork {
	return DumpWork{Machine: "box", Slug: "shop", Container: "web", Script: script, Timeout: 20 * time.Second, Dump: Dump{Action: action, File: file, Marker: testMarker}}
}

func TestDatabaseDump_RefusesAnIncompleteAsk(t *testing.T) {
	t.Parallel()
	good := func() Frame {
		return Frame{Type: FrameDatabaseDump, ID: "d1", StackSlug: "shop", Container: "web", Script: "true", TimeoutSeconds: 5, Dump: &Dump{Action: DumpSave, File: "a.sql.gz", Marker: testMarker}}
	}
	whole := good()
	require.NoError(t, whole.Validate())
	for name, spoil := range map[string]func(*Frame){
		"no id":                    func(f *Frame) { f.ID = "" },
		"no work":                  func(f *Frame) { f.Dump = nil },
		"a slug that is a path":    func(f *Frame) { f.StackSlug = "../shop" },
		"an unknown action":        func(f *Frame) { f.Dump.Action = "format" },
		"no container":             func(f *Frame) { f.Container = "" },
		"an option for a name":     func(f *Frame) { f.Container = "--privileged" },
		"no script":                func(f *Frame) { f.Script = "" },
		"no limit":                 func(f *Frame) { f.TimeoutSeconds = 0 },
		"no sign of a whole dump":  func(f *Frame) { f.Dump.Marker = "" },
		"a run without its script": func(f *Frame) { f.Dump.Action, f.Script = DumpRun, "" },
	} {
		f := good()
		spoil(&f)
		require.ErrorIs(t, f.Validate(), apperrs.ErrInvalid, name)
	}
}

func TestWorkOnDatabase_AsksOnlyARunnerThatCan(t *testing.T) {
	t.Parallel()
	r := newDumpRig(t)
	h := connectDumps(t, r)
	away := dumpWork(DumpSave, "new.sql.gz", "true")
	away.Machine = "elsewhere"
	_, err := h.WorkOnDatabase(t.Context(), away)
	require.ErrorIs(t, err, apperrs.ErrRetryable, "it may come back")

	h.connOnMachine("box").version = lastWithoutDatabases
	_, err = h.WorkOnDatabase(t.Context(), dumpWork(DumpSave, "new.sql.gz", "true"))
	require.ErrorIs(t, err, apperrs.ErrConflict)
	_, _, err = h.OpenDump(t.Context(), "box", "shop", "good.sql.gz")
	require.ErrorIs(t, err, apperrs.ErrConflict)
	require.ErrorIs(t, h.PutDump(t.Context(), "box", "shop", "new.sql.gz", "", 1, strings.NewReader("x")), apperrs.ErrConflict)
	assert.Equal(t, []string{"good.sql.gz"}, r.files(t))
}

func TestWorkOnDatabase_SavesLoadsAndDropsOverTheConnection(t *testing.T) {
	t.Parallel()
	r := newDumpRig(t)
	h := connectDumps(t, r)
	saved, err := h.WorkOnDatabase(t.Context(), dumpWork(DumpSave, "new.sql.gz", `echo "CREATE TABLE a();"; echo "-- dump complete"`))
	require.NoError(t, err)
	require.Empty(t, saved.Error)
	assert.Equal(t, 1, saved.Dump.Tables)

	load := dumpWork(DumpLoad, "new.sql.gz", `test "$(head -n1)" = "CREATE TABLE a();"`)
	load.Dump.SHA256 = saved.Dump.SHA256
	loaded, err := h.WorkOnDatabase(t.Context(), load)
	require.NoError(t, err)
	assert.Empty(t, loaded.Error, "the script got the dump unpacked")

	load.Dump.SHA256 = strings.Repeat("0", 64)
	loaded, err = h.WorkOnDatabase(t.Context(), load)
	require.NoError(t, err)
	assert.Contains(t, loaded.Error, "its checksum differs")

	for range 2 {
		dropped, err := h.WorkOnDatabase(t.Context(), dumpWork(DumpDrop, "new.sql.gz", ""))
		require.NoError(t, err)
		assert.Empty(t, dropped.Error, "one that is gone already is dropped too")
	}
	assert.Equal(t, []string{"good.sql.gz"}, r.files(t))
	loaded, err = h.WorkOnDatabase(t.Context(), load)
	require.NoError(t, err)
	assert.Contains(t, loaded.Error, "no such file")
	assert.NotContains(t, loaded.Error, r.root, "the machine's folders are not told")
}

func TestWorkOnDatabase_OneAtATimeForAStack(t *testing.T) {
	t.Parallel()
	r := newDumpRig(t)
	started, letGo := make(chan struct{}), make(chan struct{})
	feed := r.e.feed
	r.e.feed = func(ctx context.Context, in io.Reader, out, complaints io.Writer, name string, args ...string) error {
		close(started)
		<-letGo
		return feed(ctx, in, out, complaints, name, args...)
	}
	h := connectDumps(t, r)
	first := make(chan Frame, 1)
	go func() {
		f, _ := h.WorkOnDatabase(t.Context(), dumpWork(DumpRun, "", "true")) //nolint:errcheck // an empty answer fails the assertion below
		first <- f
	}()
	<-started
	second, err := h.WorkOnDatabase(t.Context(), dumpWork(DumpRun, "", "true"))
	require.NoError(t, err)
	assert.Equal(t, ShellStatusRefused, second.Status)
	assert.True(t, second.Dump.NeverStarted)
	close(letGo)
	assert.Equal(t, ShellStatusSucceeded, (<-first).Status)
}

func TestWorkOnDatabase_ARunnerThatGoesAwayLeavesTheOutcomeUnknown(t *testing.T) {
	t.Parallel()
	r := newDumpRig(t)
	started, letGo := make(chan struct{}), make(chan struct{})
	r.e.feed = func(context.Context, io.Reader, io.Writer, io.Writer, string, ...string) error {
		close(started)
		<-letGo
		return nil
	}
	h := connectDumps(t, r)
	t.Cleanup(func() { close(letGo) })
	ended := make(chan error, 1)
	go func() {
		_, err := h.WorkOnDatabase(t.Context(), dumpWork(DumpRun, "", "true"))
		ended <- err
	}()
	<-started
	require.NoError(t, h.connOnMachine("box").ws.CloseNow())
	require.ErrorIs(t, <-ended, ErrDumpOutcomeUnknown, "a swap may still be going on there")
}

func TestDumps_MoveWholeBetweenTheServerAndAMachine(t *testing.T) {
	t.Parallel()
	r := newDumpRig(t)
	h := connectDumps(t, r)
	want, err := os.ReadFile(filepath.Join(r.dir, "good.sql.gz"))
	require.NoError(t, err)

	file, size, err := h.OpenDump(t.Context(), "box", "shop", "good.sql.gz")
	require.NoError(t, err)
	assert.Equal(t, int64(len(want)), size)
	got := make([]byte, size)
	_, err = io.ReadFull(file, got)
	require.NoError(t, err)
	require.NoError(t, file.Close())
	assert.Equal(t, want, got)
	_, _, err = h.OpenDump(t.Context(), "box", "shop", "gone.sql.gz")
	require.ErrorContains(t, err, "no such file")

	sum := sha256.Sum256(want)
	put := func(file, sum string, size int64) error {
		return h.PutDump(t.Context(), "box", "shop", file, sum, size, bytes.NewReader(want))
	}
	require.ErrorContains(t, put("damaged.sql.gz", strings.Repeat("0", 64), size), "its checksum differs")
	require.ErrorContains(t, put("cut.sql.gz", hex.EncodeToString(sum[:]), size+1), "broke off")
	require.ErrorContains(t, put("good.sql.gz", hex.EncodeToString(sum[:]), size), "is there already", "a good dump is never written over")
	require.NoError(t, put("copy.sql.gz", hex.EncodeToString(sum[:]), size))
	eventually(t, 3*time.Second, func() bool { return len(r.files(t)) == 2 })
	assert.Equal(t, []string{"copy.sql.gz", "good.sql.gz"}, r.files(t))
}

func TestDatabase_SaysWhyItDidNothing(t *testing.T) {
	t.Parallel()
	r := newDumpRig(t)
	require.NoError(t, os.MkdirAll(filepath.Join(r.dir, "folder.sql.gz", "x"), 0o700))
	assert.NotEmpty(t, r.do(t, DumpDrop, "folder.sql.gz", "").Error)
	assert.Contains(t, r.e.Database(t.Context(), Frame{StackSlug: "shop", Dump: &Dump{Action: DumpSend, File: "good.sql.gz"}}).Error, "needs a stream")

	r.e.feed = func(context.Context, io.Reader, io.Writer, io.Writer, string, ...string) error {
		return errors.New("exec: docker: not found")
	}
	got := r.do(t, DumpRun, "", "true")
	assert.Contains(t, got.Error, "could not run Docker")
	assert.False(t, got.Dump.NeverStarted, "what a broken input left behind is not known")

	// A file where the stack's folder should be: no dump can be kept there.
	blocked := newDumpRig(t)
	require.NoError(t, os.RemoveAll(blocked.dir))
	require.NoError(t, os.WriteFile(blocked.dir, nil, 0o600))
	got = blocked.do(t, DumpSave, "new.sql.gz", "true")
	assert.Contains(t, got.Error, "not a directory")
	assert.NotContains(t, got.Error, blocked.root)
}

func TestDatabase_StoppedWithItsServerSaysSo(t *testing.T) {
	t.Parallel()
	r := newDumpRig(t)
	ctx, cancel := context.WithCancel(t.Context())
	feed := r.e.feed
	r.e.feed = func(ctx context.Context, in io.Reader, out, complaints io.Writer, name string, args ...string) error {
		cancel()
		return feed(ctx, in, out, complaints, name, args...)
	}
	got := r.e.Database(ctx, Frame{ID: "d1", StackSlug: "shop", Container: "web", Script: "sleep 5", TimeoutSeconds: 20, Dump: &Dump{Action: DumpSave, File: "new.sql.gz", Marker: testMarker}})
	assert.Contains(t, got.Error, "stopped before it ended")
	assert.Equal(t, []string{"good.sql.gz"}, r.files(t))
}

func TestReceiveDump_RefusesWhatTheDiskHasNoRoomFor(t *testing.T) {
	t.Parallel()
	r := newDumpRig(t)
	var answer bytes.Buffer
	err := r.e.ReceiveDump(Frame{StackSlug: "shop", Dump: &Dump{File: "huge.sql.gz", Size: 1 << 60}}, duplex{strings.NewReader("x"), &answer})
	require.ErrorContains(t, err, "disk is too full")
	assert.True(t, strings.HasPrefix(answer.String(), "error "), "the server hears why")
	assert.Equal(t, []string{"good.sql.gz"}, r.files(t))
}
