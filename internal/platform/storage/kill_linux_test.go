//go:build linux && amd64

package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"hash/maphash"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"
)

// A start, a restore's swap and a rollback are each run in a child process, and a copy of the data folder is taken
// before every system call that changes a file: what a SIGKILL there leaves. Every distinct folder is then started
// from and rolled back in turn, killed at every step again, killRounds deep. In none of them may the live database's rows be gone, and no start may end on an empty instance, or leave something the next one would trust.
func TestDatabaseFiles_KilledAtAnyStep_LoseNoDatabaseAndStartAgain(t *testing.T) {
	t.Parallel()
	worlds := map[string]func(t *testing.T, dbPath string){
		"an upgrade": func(*testing.T, string) {},
		"a restore staged before an upgrade": func(t *testing.T, dbPath string) {
			t.Helper()
			stageUnchecked(t, dbPath, oldDatabase(t, "restored"))
		},
		"a restore staged too long ago": func(t *testing.T, dbPath string) {
			t.Helper()
			stageUnchecked(t, dbPath, oldDatabase(t, "restored"))
			m := markerOf(t, dbPath)
			m.StagedAt = m.StagedAt.Add(-2 * RestoreLifetime)
			require.NoError(t, writeMarker(filepath.Join(restoreDir(dbPath), pendingMarker), m))
		},
	}
	for name, prepare := range worlds {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			live := oldDatabase(t, "live")
			keepRowInLog(t, live, "logged")
			prepare(t, live)
			w := &killWorld{t: t, since: time.Now().Add(-time.Second), hash: maphash.MakeSeed(), seen: map[string]bool{}}
			w.explore(filepath.Dir(live))
			t.Logf("%d distinct folders", len(w.seen))
			assert.Greater(t, len(w.seen), 20, "the kills were seen at all")
		})
	}
}

// oldDatabase writes a database two migrations behind this binary, holding one marked row.
func oldDatabase(t *testing.T, mark string) string {
	t.Helper()
	paths, err := migrationSnapshots()
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "data", "nexul.db")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, copyFile(paths[len(paths)-3], path))
	db, err := OpenDB(path)
	require.NoError(t, err)
	_, err = db.Exec(`CREATE TABLE marks (v TEXT); INSERT INTO marks VALUES (?);
		INSERT INTO backup_settings (id, instance_id, updated_at) VALUES (1, 'aaaaaaaa', 0)`, mark)
	require.NoError(t, err)
	require.NoError(t, db.Close())
	return path
}

// keepRowInLog adds a row that only the write-ahead log holds, as a killed server leaves it.
func keepRowInLog(t *testing.T, path, mark string) {
	t.Helper()
	db, err := OpenDB(path)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO marks VALUES (?)`, mark)
	require.NoError(t, err)
	held, err := os.ReadFile(path + "-wal")
	require.NoError(t, err)
	before, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, db.Close())
	require.NoError(t, os.WriteFile(path, before, 0o600))
	require.NoError(t, os.WriteFile(path+"-wal", held, 0o600))
}

type killWorld struct {
	t     *testing.T
	since time.Time
	mu    sync.Mutex
	seen  map[string]bool
	read  sync.Map // what each database file held, by its path, size and time, and by its bytes
	hash  maphash.Seed
}

// isNew says whether no folder shaped like dir has turned up before.
func (w *killWorld) isNew(dir string) bool {
	shape := w.shape(dir)
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.seen[shape] {
		return false
	}
	w.seen[shape] = true
	return true
}

// killRounds is a kill, a kill of what recovers from it, and one of what recovers from that. No new folder turns up after
// about six, which takes minutes on a busy machine; raise it for that when these files' steps change.
const killRounds = 3

type killRun struct {
	from, op string
	// folders is what a kill at each step leaves that had not turned up yet, and last what the run ends on.
	folders []string
	last    string
	failed  string
}

// explore runs both operations from every folder reachable from start.
func (w *killWorld) explore(start string) {
	frontier := []string{start}
	for range killRounds {
		runs := make([]killRun, 0, 2*len(frontier))
		for _, dir := range frontier {
			for _, op := range []string{"start", "rollback"} {
				runs = append(runs, killRun{from: dir, op: op})
			}
		}
		var g errgroup.Group
		g.SetLimit(8)
		for i := range runs {
			g.Go(func() error { return runs[i].trace(w) })
		}
		require.NoError(w.t, g.Wait())
		frontier = nil
		for _, r := range runs {
			w.checkEnd(r)
			if w.isNew(r.last) {
				r.folders = append(r.folders, r.last)
			}
			for _, dir := range r.folders {
				require.Contains(w.t, w.shape(dir), ": live and logged, ", "a %s stopped here leaves the live database's rows nowhere", r.op)
			}
			frontier = append(frontier, r.folders...)
		}
	}
}

func (w *killWorld) checkEnd(r killRun) {
	w.t.Helper()
	from, end := w.shape(r.from), w.shape(r.last)
	dbPath := filepath.Join(r.last, "nexul.db")
	held := w.contents(dbPath)
	if r.op == "start" {
		require.Empty(w.t, r.failed, "a start from:\n%s", from)
		assert.Contains(w.t, []string{"live and logged, 0 behind, id aaaaaaaa", "restored, 0 behind, id new"}, held, "a start from:\n%s", from)
		assert.NotContains(w.t, end, upgradeMarker, "the next upgrade would go back to this one's snapshot; a start from:\n%s", from)
		assert.NotContains(w.t, end, rollbackSuffix, "a later rollback would swap an old copy in; a start from:\n%s", from)
		assert.NotContains(w.t, end, pendingMarker, "a start from:\n%s", from)
		return
	}
	if r.failed != "" { // refused while a restore is half swapped in: the start finishes it
		assert.Contains(w.t, r.failed, "start the server, which finishes it", "a rollback from:\n%s", from)
		assert.Equal(w.t, from, end, "a refused rollback changes nothing")
		return
	}
	assert.Contains(w.t, held, ", 2 behind", "the release from before opens the database after a rollback from:\n%s", from)
}

// trace runs op on a copy of the folder in a child process, and copies the folder before every call that changes a file.
func (r *killRun) trace(w *killWorld) error {
	t := w.t
	r.last = filepath.Join(t.TempDir(), "data")
	if err := os.CopyFS(r.last, os.DirFS(r.from)); err != nil {
		return err
	}
	out := filepath.Join(t.TempDir(), "failed")
	cmd := exec.Command(os.Args[0], "-test.run=^TestKilledChild$")
	cmd.Env = append(os.Environ(), "NEXUL_KILL_OP="+r.op, "NEXUL_KILL_DB="+filepath.Join(r.last, "nexul.db"),
		"NEXUL_KILL_OUT="+out, "NEXUL_KILL_SINCE="+w.since.Format(time.RFC3339))
	err := beforeEachFileCall(cmd, func() error {
		if !w.isNew(r.last) {
			return nil
		}
		dir := filepath.Join(t.TempDir(), "data")
		r.folders = append(r.folders, dir)
		return os.CopyFS(dir, os.DirFS(r.last))
	})
	if err != nil {
		return fmt.Errorf("%s: %w", r.op, err)
	}
	failed, err := os.ReadFile(out)
	r.failed = string(failed)
	return err
}

// TestKilledChild is the process trace runs: one start or rollback of the server, up to where it would serve.
func TestKilledChild(t *testing.T) {
	op, dbPath := os.Getenv("NEXUL_KILL_OP"), os.Getenv("NEXUL_KILL_DB")
	if op == "" {
		return
	}
	run := map[string]func() error{
		"start": func() error {
			backupDir := filepath.Join(filepath.Dir(dbPath), "backups")
			if _, err := ApplyPendingRestore(context.Background(), dbPath, backupDir); err != nil {
				return err
			}
			db, err := OpenDB(dbPath)
			if err != nil {
				return err
			}
			_, err = MigrateWithBackup(db, backupDir, "v2", nil)
			return errors.Join(err, db.Close())
		},
		"rollback": func() error {
			since, err := time.Parse(time.RFC3339, os.Getenv("NEXUL_KILL_SINCE"))
			if err != nil {
				return err
			}
			_, err = RollBackUpgrade(dbPath, "v2", since)
			return err
		},
	}[op]
	require.NoError(t, stopAtFileCalls())
	msg := ""
	if err := run(); err != nil {
		msg = err.Error()
	}
	require.NoError(t, os.WriteFile(os.Getenv("NEXUL_KILL_OUT"), []byte(msg), 0o600))
}

// beforeEachFileCall runs cmd to its end and calls at while the child stands still before a call that changes a file.
func beforeEachFileCall(cmd *exec.Cmd, at func() error) error {
	runtime.LockOSThread() // ptrace answers only the thread that started the child
	defer runtime.UnlockOSThread()
	cmd.SysProcAttr = &syscall.SysProcAttr{Ptrace: true, Setpgid: true, Pdeathsig: syscall.SIGKILL}
	if err := cmd.Start(); err != nil {
		return err
	}
	pid := cmd.Process.Pid
	var ws syscall.WaitStatus
	if _, err := syscall.Wait4(pid, &ws, 0, nil); err != nil {
		return err
	}
	if err := syscall.PtraceSetOptions(pid, syscall.PTRACE_O_TRACECLONE|ptraceTraceSeccomp); err != nil {
		return err
	}
	for tid := pid; ; {
		sig, err := resumeWith(tid, ws, at)
		if err != nil {
			return errors.Join(err, cmd.Process.Kill())
		}
		// A thread that ended meanwhile answers ESRCH, and its exit is the next thing waited for.
		if err := syscall.PtraceCont(tid, sig); err != nil && !errors.Is(err, syscall.ESRCH) {
			return err
		}
		if tid, err = syscall.Wait4(-pid, &ws, syscall.WALL, nil); err != nil {
			return err
		}
		if tid != pid || ws.Stopped() {
			continue
		}
		if ws.ExitStatus() != 0 {
			return fmt.Errorf("the child ended with %d", ws.ExitStatus())
		}
		return nil
	}
}

// resumeWith looks at why a thread stands still, calls at when a file is about to change, and returns the signal the
// thread is owed.
func resumeWith(tid int, ws syscall.WaitStatus, at func() error) (int, error) {
	if ws.Stopped() && int(ws)>>16 == ptraceEventSeccomp {
		var regs syscall.PtraceRegs
		if err := syscall.PtraceGetRegs(tid, &regs); err != nil {
			return 0, err
		}
		if regs.Orig_rax == syscall.SYS_OPENAT && regs.Rdx&(syscall.O_CREAT|syscall.O_TRUNC) == 0 {
			return 0, nil
		}
		return 0, at()
	}
	if ws.Stopped() && ws.StopSignal() != syscall.SIGTRAP && ws.StopSignal() != syscall.SIGSTOP {
		return int(ws.StopSignal()), nil
	}
	return 0, nil
}

// From linux/ptrace.h, linux/prctl.h, linux/seccomp.h and the amd64 call table; package syscall has none of them.
const (
	ptraceTraceSeccomp   = 1 << 7
	ptraceEventSeccomp   = 7
	prSetNoNewPrivs      = 38
	sysSeccomp           = 317
	seccompSetModeFilter = 1
	seccompFilterTsync   = 1
	seccompRetErrno      = 0x00050000 // with errno 0: the call answers that it worked, without running
	seccompRetTrace      = 0x7ff00000
	seccompRetAllow      = 0x7fff0000
	sysRenameat2         = 316
	sysCopyFileRange     = 326
)

// stopAtFileCalls has the kernel hand this process to its tracer before each call that can change a file, and only
// then: stopping at every call takes a hundred times as long.
func stopAtFileCalls() error {
	filter := []syscall.SockFilter{{Code: syscall.BPF_LD | syscall.BPF_W | syscall.BPF_ABS, K: 0}} // the call's number
	on := func(answer uint32, calls ...uint32) {
		for _, nr := range calls {
			filter = append(filter, syscall.SockFilter{Code: syscall.BPF_JMP | syscall.BPF_JEQ | syscall.BPF_K, Jf: 1, K: nr},
				syscall.SockFilter{Code: syscall.BPF_RET | syscall.BPF_K, K: answer})
		}
	}
	on(seccompRetTrace, syscall.SYS_RENAME, syscall.SYS_RENAMEAT, sysRenameat2, syscall.SYS_UNLINK, syscall.SYS_UNLINKAT, syscall.SYS_FTRUNCATE,
		syscall.SYS_WRITE, syscall.SYS_OPENAT, sysCopyFileRange)
	// A kill loses nothing the kernel holds, so a flush changes no folder here and only waits for the disk.
	on(seccompRetErrno, syscall.SYS_FSYNC, syscall.SYS_FDATASYNC)
	filter = append(filter, syscall.SockFilter{Code: syscall.BPF_RET | syscall.BPF_K, K: seccompRetAllow})
	prog := syscall.SockFprog{Len: uint16(len(filter)), Filter: &filter[0]}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if _, _, errno := syscall.RawSyscall6(syscall.SYS_PRCTL, prSetNoNewPrivs, 1, 0, 0, 0, 0); errno != 0 {
		return errno
	}
	if _, _, errno := syscall.RawSyscall(sysSeccomp, seccompSetModeFilter, seccompFilterTsync, uintptr(unsafe.Pointer(&prog))); errno != 0 {
		return errno
	}
	return nil
}

var stampInName = regexp.MustCompile(`\d{8}T\d{6}`)

// shape is what tells two folders apart: each kind of file in it, what each database holds, and how a marker reads.
func (w *killWorld) shape(dir string) string {
	var lines []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasSuffix(path, "-wal") || strings.HasSuffix(path, "-shm") { // read with their database
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		line := stampInName.ReplaceAllString(rel, "<time>")
		switch {
		case strings.Contains(d.Name(), ".db"):
			line += ": " + w.contents(path)
		case d.Name() == pendingMarker:
			body, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			line += fmt.Sprintf(": began %t", strings.Contains(string(body), `"began":true`))
		}
		lines = append(lines, line)
		return nil
	})
	require.NoError(w.t, err)
	slices.Sort(lines)
	return strings.Join(slices.Compact(lines), "\n")
}

// contents says what a database file holds, with the log beside it; one a copy or a snapshot is still writing holds nothing.
func (w *killWorld) contents(path string) string {
	var key string
	for _, suffix := range []string{"", "-wal"} {
		if info, err := os.Stat(path + suffix); err == nil && info.Size() > 0 {
			key += fmt.Sprintf("%s %d %d\n", path+suffix, info.Size(), info.ModTime().UnixNano())
		}
	}
	if held, ok := w.read.Load(key); ok {
		return held.(string)
	}
	// Most files are copies of a few, and opening one parses the whole schema.
	body, err := os.ReadFile(path)
	require.NoError(w.t, err)
	log, err := os.ReadFile(path + "-wal")
	if err != nil {
		require.ErrorIs(w.t, err, fs.ErrNotExist)
	}
	sum := [2]uint64{maphash.Bytes(w.hash, body), maphash.Bytes(w.hash, log)}
	held, ok := w.read.Load(sum)
	if !ok {
		held = readMarks(w.t, body, log)
		w.read.Store(sum, held)
	}
	w.read.Store(key, held)
	return held.(string)
}

// readMarks opens a database from its bytes and its log's: its marked rows, how many migrations it is behind, and whose
// backups it writes.
func readMarks(t *testing.T, body, log []byte) string {
	t.Helper()
	dst := filepath.Join(t.TempDir(), "read.db")
	require.NoError(t, os.WriteFile(dst, body, 0o600))
	require.NoError(t, os.WriteFile(dst+"-wal", log, 0o600))
	db, err := sql.Open("sqlite", dst)
	require.NoError(t, err)
	defer func() { require.NoError(t, db.Close()) }()
	versions, err := embeddedVersions()
	require.NoError(t, err)
	var marks, id string
	var applied int
	if err := db.QueryRow(`SELECT (SELECT group_concat(v, ' and ') FROM marks), (SELECT COUNT(*) FROM schema_migrations), (SELECT instance_id FROM backup_settings)`).Scan(&marks, &applied, &id); err != nil {
		return "nothing yet"
	}
	if id != "aaaaaaaa" {
		id = "new"
	}
	return fmt.Sprintf("%s, %d behind, id %s", marks, len(versions)-applied, id)
}
