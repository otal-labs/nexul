//go:build !windows

package runner

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

const testMarker = "-- dump complete"

// dumpRig is an executor whose container web is this host's shell, with a good dump of last night already in the folder.
type dumpRig struct {
	e    *ShellExecutor
	root string
	dir  string
}

func newDumpRig(t *testing.T) *dumpRig {
	t.Helper()
	docker := &hostDocker{t: t, env: []string{"DB_PASSWORD=s3cr3t-value"}}
	r := &dumpRig{root: t.TempDir()}
	r.dir = filepath.Join(r.root, "stacks", "shop", dumpsDir)
	r.e = NewShellExecutor(docker.command, ExecutorConfig{StackRoot: r.root}, testLogger())
	r.e.feed = func(ctx context.Context, in io.Reader, out, complaints io.Writer, _ string, args ...string) error {
		args = args[1:]
		if args[0] == "-i" {
			args = args[1:]
		}
		cmd := exec.CommandContext(ctx, args[1], args[2:]...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = in, out, complaints
		return cmd.Run()
	}
	require.NoError(t, os.MkdirAll(r.dir, 0o700))
	r.put(t, "good.sql.gz", "CREATE TABLE a();\n"+testMarker+"\n")
	return r
}

func (r *dumpRig) put(t *testing.T, name, text string) {
	t.Helper()
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	_, err := io.WriteString(gz, text)
	require.NoError(t, err)
	require.NoError(t, gz.Close())
	require.NoError(t, os.WriteFile(filepath.Join(r.dir, name), b.Bytes(), 0o600))
}

func (r *dumpRig) files(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(r.dir)
	require.NoError(t, err)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func (r *dumpRig) do(t *testing.T, action, file, script string) Frame {
	t.Helper()
	f := Frame{Type: FrameDatabaseDump, ID: "d1", StackSlug: "shop", Container: "web", Script: script, TimeoutSeconds: 20,
		Dump: &Dump{Action: action, File: file, Marker: testMarker}}
	require.NoError(t, f.Validate())
	return r.e.Database(t.Context(), f)
}

// TestDatabase_OnlyAWholeDumpIsKept: whatever a dump tool leaves behind that is not a whole dump has no file afterwards, says
// why, and last night's is untouched.
func TestDatabase_OnlyAWholeDumpIsKept(t *testing.T) {
	for _, tt := range []struct{ name, script, want string }{
		{"the command failed after it printed everything", `echo "CREATE TABLE a();"; echo "-- dump complete"; exit 4`, "the database's tool ended with exit code 4"},
		{"cut, though the command ended well", `echo "CREATE TABLE a();"; echo "INSERT INTO a"`, "the line that ends a whole one is missing"},
		{"data after the words a whole one ends with", `echo "-- dump complete"; echo "INSERT INTO a"`, "the line that ends a whole one is missing"},
		{"nothing at all", `true`, "the dump is empty"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := newDumpRig(t)
			require.NoError(t, os.WriteFile(filepath.Join(r.dir, "old.sql.gz"+partSuffix), []byte("x"), 0o600))
			got := r.do(t, DumpSave, "new.sql.gz", tt.script)
			assert.Equal(t, ShellStatusFailed, got.Status)
			assert.Contains(t, got.Error, tt.want)
			assert.Equal(t, []string{"good.sql.gz"}, r.files(t))
		})
	}
}

func TestDatabase_AWholeDumpIsReadBackAndSaysWhatItIs(t *testing.T) {
	r := newDumpRig(t)
	got := r.do(t, DumpSave, "new.sql.gz", `echo "CREATE TABLE a();"; echo "CREATE UNLOGGED TABLE b();"; echo "-- dump complete on 1 May"; echo "--"; echo '\unrestrict x'
		echo "ERROR: login s3cr3t-value" >&2; echo "INSERT INTO people VALUES ('alice')" >&2`)
	require.Empty(t, got.Error)
	raw, err := os.ReadFile(filepath.Join(r.dir, "new.sql.gz"))
	require.NoError(t, err)
	sum := sha256.Sum256(raw)
	assert.Equal(t, hex.EncodeToString(sum[:]), got.Dump.SHA256)
	assert.Equal(t, int64(len(raw)), got.Dump.Size)
	assert.Equal(t, 2, got.Dump.Tables)
	require.Len(t, got.Dump.Says, 1, "the statement a client repeats beside its error holds people's rows")
	assert.NotContains(t, got.Dump.Says[0], "s3cr3t-value")

	assert.Contains(t, r.do(t, DumpSave, "new.sql.gz", `echo "CREATE TABLE a();"; echo "-- dump complete"`).Error, "is there already")
}

// TestDatabase_ADamagedDumpIsNeverLoaded: psql ends well on a dump that stops half way, so the file is checked first.
func TestDatabase_ADamagedDumpIsNeverLoaded(t *testing.T) {
	r := newDumpRig(t)
	loaded := filepath.Join(r.root, "loaded")
	script := "cat > " + loaded
	r.put(t, "cut.sql.gz", "CREATE TABLE a();\n")
	raw, err := os.ReadFile(filepath.Join(r.dir, "good.sql.gz"))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(r.dir, "torn.sql.gz"), raw[:len(raw)-6], 0o600))
	for file, want := range map[string]string{"cut.sql.gz": "the dump is cut", "torn.sql.gz": "cut or damaged", "gone.sql.gz": "no such file"} {
		got := r.do(t, DumpLoad, file, script)
		assert.Contains(t, got.Error, want, file)
		assert.Zero(t, got.ExitCode)
		assert.NotContains(t, got.Error, r.root)
	}
	other := Frame{ID: "d1", StackSlug: "shop", Container: "web", Script: script, TimeoutSeconds: 20,
		Dump: &Dump{Action: DumpLoad, File: "good.sql.gz", Marker: testMarker, SHA256: strings.Repeat("0", 64)}}
	assert.Contains(t, r.e.Database(t.Context(), other).Error, "its checksum differs")
	assert.NoFileExists(t, loaded)

	require.Empty(t, r.do(t, DumpLoad, "good.sql.gz", script).Error)
	text, err := os.ReadFile(loaded)
	require.NoError(t, err)
	assert.Equal(t, "CREATE TABLE a();\n"+testMarker+"\n", string(text))
}

type duplex struct {
	io.Reader
	io.Writer
}

func TestReceiveDump_KeepsOnlyTheDumpThatWasSaved(t *testing.T) {
	r := newDumpRig(t)
	sum := sha256.Sum256([]byte("the dump"))
	receive := func(sent string, size int64) string {
		var answer bytes.Buffer
		_ = r.e.ReceiveDump(Frame{StackSlug: "shop", Dump: &Dump{File: "in.sql.gz", SHA256: hex.EncodeToString(sum[:]), Size: size}}, //nolint:errcheck // the answer on the stream is what the server reads
			duplex{strings.NewReader(sent), &answer})
		return answer.String()
	}
	assert.Contains(t, receive("another!", 8), "error what arrived is not the dump that was saved")
	assert.Contains(t, receive("the d", 8), "error ")
	assert.Equal(t, []string{"good.sql.gz"}, r.files(t))
	assert.Equal(t, "ok 0\n", receive("the dump", 8))
	assert.Equal(t, []string{"good.sql.gz", "in.sql.gz"}, r.files(t))

	var sent bytes.Buffer
	require.NoError(t, r.e.SendDump(Frame{StackSlug: "shop", Dump: &Dump{File: "in.sql.gz"}}, duplex{nil, &sent}))
	assert.Equal(t, "ok 8\nthe dump", sent.String())
}

func TestDatabaseDump_RefusesFilesOutsideItsFolder(t *testing.T) {
	for _, file := range []string{"../x.sql.gz", "a/b.sql.gz", ".sql.gz", "x.sql", ""} {
		f := Frame{Type: FrameDatabaseDump, ID: "d", StackSlug: "shop", Dump: &Dump{Action: DumpDrop, File: file}}
		require.ErrorIs(t, f.Validate(), apperrs.ErrInvalid, file)
	}
}

// TestDatabase_ARunnerThatLosesItsServerAsItReadsBackKeepsNoFile: the server has the dump down as failed by then.
func TestDatabase_ARunnerThatLosesItsServerAsItReadsBackKeepsNoFile(t *testing.T) {
	r := newDumpRig(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err := writeWhole(r.dir, "new.sql.gz", func(out io.Writer) error {
		gz := gzip.NewWriter(out)
		_, err := io.WriteString(gz, "CREATE TABLE a();\n"+testMarker+"\n")
		cancel()
		return errors.Join(err, gz.Close())
	}, func(path string) error {
		_, err := checkDump(ctx, path, testMarker)
		return err
	})
	require.ErrorContains(t, err, "stopped before it ended")
	assert.Equal(t, []string{"good.sql.gz"}, r.files(t))
}

// TestDatabase_SaysWhetherItsScriptRanAtAll: a stopped container, a time that ran out and a script killed half way look alike by
// their exit code, and only the first leaves the database as it was for certain.
func TestDatabase_SaysWhetherItsScriptRanAtAll(t *testing.T) {
	r := newDumpRig(t)
	run := func(container, script string, seconds int) Frame {
		return r.e.Database(t.Context(), Frame{ID: "d1", StackSlug: "shop", Container: container, Script: script, TimeoutSeconds: seconds, Dump: &Dump{Action: DumpRun}})
	}
	gone := run("other", "true", 5)
	assert.True(t, gone.Dump.NeverStarted)
	others := r.e.Database(t.Context(), Frame{ID: "d1", StackSlug: "blog", Container: "web", Script: "echo ran", TimeoutSeconds: 5, Dump: &Dump{Action: DumpRun}})
	assert.Contains(t, others.Error, "is not this stack's")
	assert.True(t, others.Dump.NeverStarted)
	assert.Empty(t, others.Dump.Prints)
	late := run("web", "sleep 5", 1)
	assert.False(t, late.Dump.NeverStarted)
	assert.Zero(t, late.ExitCode)
	assert.Contains(t, late.Error, "had not ended after 1s")
	killed := run("web", "kill -KILL $$", 5)
	assert.False(t, killed.Dump.NeverStarted)
	assert.NotEmpty(t, killed.Error)

	stopped := *r.e
	stopped.feed = func(_ context.Context, _ io.Reader, _, complaints io.Writer, _ string, _ ...string) error {
		_, _ = io.WriteString(complaints, "Error response from daemon: container x is not running\n") //nolint:errcheck // the runner's own writers never fail
		return exec.Command("sh", "-c", "exit 1").Run()
	}
	r.e = &stopped
	assert.True(t, run("web", "true", 5).Dump.NeverStarted)
}

func TestDatabase_ReadsTheSizeAndWhatALookPrints(t *testing.T) {
	r := newDumpRig(t)
	got := r.do(t, DumpSave, "new.sql.gz", `echo "NEXUL-SIZE 8042175" >&2; echo "CREATE TABLE a();"; echo "-- dump complete"`)
	assert.EqualValues(t, 8042175, got.Dump.Data)
	assert.Empty(t, got.Dump.Says)
	got = r.do(t, DumpRun, "", `echo "nexul_replaced_ab12cd34 5000"`)
	assert.Equal(t, []string{"nexul_replaced_ab12cd34 5000"}, got.Dump.Prints)
}
