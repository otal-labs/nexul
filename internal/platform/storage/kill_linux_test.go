//go:build linux && amd64

package storage

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"hash/maphash"
	"io/fs"
	"log/slog"
	"maps"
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

	"github.com/otal-labs/nexul/internal/backups"
	"github.com/otal-labs/nexul/internal/platform/osfile"
)

// A start, a restore's swap and a rollback are each run in a child process, and a copy of the data folder is taken
// before every system call that changes a file: what a SIGKILL there leaves. Every distinct folder is then started
// from and rolled back in turn, killed at every step again, killRounds deep. In none of them may the live database's rows be gone, and no start may end on an empty instance, or leave something the next one would trust.
func TestDatabaseFiles_KilledAtAnyStep_LoseNoDatabaseAndStartAgain(t *testing.T) {
	t.Parallel()
	needsTrace(t)
	worlds := map[string]func(t *testing.T, dbPath string){
		"an upgrade": func(*testing.T, string) {},
		"an upgrade to roll back": func(t *testing.T, dbPath string) {
			t.Helper()
			require.NoError(t, runOp(t.Context(), "start", dbPath, time.Time{}))
		},
		freedWorld: func(t *testing.T, dbPath string) {
			t.Helper()
			require.NoError(t, runOp(t.Context(), "start", dbPath, time.Time{}))
			freeSome(t, dbPath)
		},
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
	if hasOtherDisk(t) {
		// Another program reads the database, so its log can't be folded in and is moved by itself, after it.
		worlds["a restore staged, with the backups on another disk and a log that stays"] = func(t *testing.T, dbPath string) {
			t.Helper()
			require.NoError(t, os.Symlink(elsewhere(t), filepath.Join(filepath.Dir(dbPath), "backups")))
			require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(dbPath), beingRead), nil, 0o600))
			stageUnchecked(t, dbPath, oldDatabase(t, "restored"))
		}
	}
	for name, prepare := range worlds {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			live := oldDatabase(t, "live")
			keepRowInLog(t, live, "logged")
			since := time.Now().Add(-time.Second)
			prepare(t, live)
			w := &killWorld{t: t, since: since, hash: maphash.MakeSeed(), read: &sync.Map{}, mu: &sync.Mutex{}, seen: map[string]bool{}}
			w.explore(filepath.Dir(live))
			t.Logf("%d distinct folders", len(w.seen))
			assert.Greater(t, len(w.seen), 8, "the kills were seen at all")
			if name == freedWorld {
				killed := slices.ContainsFunc(slices.Collect(maps.Keys(w.seen)), func(shape string) bool {
					return strings.Contains(shape, compactMarker) && strings.Contains(shape, "nexul.db-wal")
				})
				assert.True(t, killed, "some of the kills fell inside the compaction")
			}
		})
	}
}

// beingRead is a file that has the child read the database all along, as a program beside the server would.
const beingRead = "being-read"

// hasOtherDisk reports whether a rename from the tests' folder to elsewhere's fails for being on another disk.
func hasOtherDisk(t *testing.T) bool {
	t.Helper()
	same, err := osfile.SameDisk(t.TempDir(), "/dev/shm")
	return err == nil && !same
}

// copyFolder copies a data folder, and a backups folder that is a link to another disk to a new one there.
func copyFolder(t *testing.T, to, from string) error {
	if err := os.CopyFS(to, os.DirFS(from)); err != nil {
		return err
	}
	link := filepath.Join(to, "backups")
	target, err := os.Readlink(link)
	if err != nil {
		return nil //nolint:nilerr // a folder of its own, copied with the rest
	}
	other := elsewhere(t)
	return errors.Join(os.Remove(link), os.Symlink(other, link), os.CopyFS(other, os.DirFS(target)))
}

// walkFolder visits every file of a data folder, and those its backups link points at as if they were inside.
func walkFolder(dir string, visit func(name, path string) error) error {
	walk := func(root, as string) error {
		return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return err
			}
			name, err := filepath.Rel(root, path)
			return errors.Join(err, visit(filepath.Join(as, name), path))
		})
	}
	err := walk(dir, "")
	if target, lerr := os.Readlink(filepath.Join(dir, "backups")); lerr == nil {
		err = errors.Join(err, walk(target, "backups"))
	}
	return err
}

// oldDatabase writes a database two migrations behind this binary, holding one marked row.
func oldDatabase(t *testing.T, mark string) string {
	t.Helper()
	snapshots, err := migrationSnapshots()
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "data", "nexul.db")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, bytes.Join(snapshots[len(snapshots)-3], nil), 0o600))
	db, err := OpenDB(path)
	require.NoError(t, err)
	_, err = db.Exec(`CREATE TABLE marks (v TEXT); INSERT INTO marks VALUES (?);
		INSERT INTO backup_settings (id, instance_id, updated_at) VALUES (1, 'aaaaaaaa', 0)`, mark)
	require.NoError(t, err)
	require.NoError(t, db.Close())
	return path
}

// freedWorld starts on a database a purge left a quarter empty, so its first start compacts it.
const freedWorld = "a start that gives back what a purge freed"

// freeSome leaves more than a quarter of the database as free pages.
func freeSome(t *testing.T, path string) {
	t.Helper()
	db, err := OpenDB(path)
	require.NoError(t, err)
	_, err = db.Exec(`CREATE TABLE purged (b BLOB); WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 4)
		INSERT INTO purged SELECT zeroblob(1048576) FROM n; DROP TABLE purged`)
	require.NoError(t, err)
	require.NoError(t, db.Close())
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
	mu    *sync.Mutex
	seen  map[string]bool
	read  *sync.Map // what each database file held, by its path, size and time, and by its bytes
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

// killRounds is a kill, and a kill of what recovers from it. No new folder turns up after about six rounds, which takes
// minutes on a busy machine; raise it for that when these files' steps change.
const killRounds = 2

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
	if err := copyFolder(t, r.last, r.from); err != nil {
		return err
	}
	cmd, out := childCommand(t, r.op, r.last, w.since)
	err := beforeEachFileCall(cmd, func() error {
		if !w.isNew(r.last) {
			return nil
		}
		dir := filepath.Join(t.TempDir(), "data")
		r.folders = append(r.folders, dir)
		return copyFolder(t, dir, r.last)
	})
	if err != nil {
		return fmt.Errorf("%s: %w", r.op, err)
	}
	failed, err := os.ReadFile(out)
	r.failed = string(failed)
	return err
}

// childCommand runs op on the data folder dir in a process of its own, which leaves its error in the file out.
func childCommand(t *testing.T, op, dir string, since time.Time) (cmd *exec.Cmd, out string) {
	t.Helper()
	out = filepath.Join(t.TempDir(), "failed")
	cmd = exec.Command(os.Args[0], "-test.run=^TestKilledChild$")
	cmd.Env = append(os.Environ(), "NEXUL_KILL_OP="+op, "NEXUL_KILL_DB="+filepath.Join(dir, "nexul.db"),
		"NEXUL_KILL_OUT="+out, "NEXUL_KILL_SINCE="+since.Format(time.RFC3339))
	return cmd, out
}

// Two of a start, a rollback and a restore at once: the first runs in a child process that stands still before each
// call that changes a file, and there the second runs from beginning to end. It is refused or it is done; either way
// the first goes on, and a start after both ends on a database, with the live one's rows still somewhere.
func TestDatabaseFiles_TwoAtOnce_LoseNoDatabaseAndStartAgain(t *testing.T) {
	t.Parallel()
	needsTrace(t)
	since := time.Now().Add(-time.Second)
	world := killWorld{since: since, hash: maphash.MakeSeed(), read: &sync.Map{}}
	fresh := folderWithBackup(t)
	staged := folderWithBackup(t)
	require.NoError(t, runOp(t.Context(), "start", filepath.Join(staged, "nexul.db"), since))
	require.NoError(t, runOp(t.Context(), "restore", filepath.Join(staged, "nexul.db"), since))
	for _, tt := range []struct {
		first, second string
		folder        string
		// mayOverlap is for two that share nothing: a rollback leaves a staged restore alone, and a start with none
		// staged changes nothing a restore does.
		mayOverlap bool
	}{
		{first: "start", second: "start", folder: fresh},
		{first: "start", second: "rollback", folder: fresh},
		{first: "start", second: "restore", folder: fresh, mayOverlap: true},
		{first: "restore", second: "start", folder: fresh},
		{first: "restore", second: "restore", folder: fresh},
		{first: "start", second: "start", folder: staged},
		{first: "start", second: "rollback", folder: staged},
		{first: "start", second: "restore", folder: staged},
		{first: "rollback", second: "start", folder: staged},
		{first: "rollback", second: "rollback", folder: staged},
		{first: "rollback", second: "restore", folder: staged, mayOverlap: true},
		{first: "restore", second: "start", folder: staged},
		{first: "restore", second: "rollback", folder: staged, mayOverlap: true},
		{first: "restore", second: "restore", folder: staged},
	} {
		when := map[string]string{fresh: "before an upgrade", staged: "upgraded, with a restore staged"}[tt.folder]
		t.Run(when+", a "+tt.first+" and then a "+tt.second, func(t *testing.T) {
			t.Parallel()
			w := world
			w.t = t
			var refused, beside int
			for met, more := map[string]bool{}, true; more; {
				more = w.overlap(tt.folder, tt.first, tt.second, met, &refused, &beside)
			}
			if tt.mayOverlap {
				return
			}
			assert.NotZero(t, refused, "the second never met the first at work")
			if tt.first != "restore" && tt.second != "restore" {
				assert.LessOrEqual(t, beside, 1, "the second ran while the first still had the database, not only once it had let go")
			}
		})
	}
}

// folderWithBackup is the data folder of a server two migrations behind this binary, with a backup file beside it.
func folderWithBackup(t *testing.T) string {
	t.Helper()
	live := oldDatabase(t, "live")
	keepRowInLog(t, live, "logged")
	dir := filepath.Dir(live)
	require.NoError(t, copyFile(oldDatabase(t, "restored"), filepath.Join(filepath.Dir(dir), "backup.db")))
	return dir
}

// overlap runs first on a copy of the folder, and second in the first folder shape where the two have not met yet and
// second is not refused. It reports whether there was one, so whether there may be another.
func (w *killWorld) overlap(from, first, second string, met map[string]bool, refused, beside *int) bool {
	t := w.t
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "data")
	require.NoError(t, copyFolder(t, dir, from))
	require.NoError(t, copyFile(filepath.Join(filepath.Dir(from), "backup.db"), filepath.Join(root, "backup.db")))
	dbPath := filepath.Join(dir, "nexul.db")
	locks := []string{dbPath + ".lock", dbPath + ".restore-lock"}
	for _, lock := range locks {
		require.NoError(t, os.RemoveAll(lock))
	}
	cmd, _ := childCommand(t, first, dir, w.since)
	before, done := "", false
	require.NoError(t, beforeEachFileCall(cmd, func() error {
		if done {
			return nil
		}
		shape := w.shape(dir)
		for _, lock := range locks { // a step with a lock taken is another one, even with nothing else changed
			if info, err := os.Stat(lock); err == nil && info.Size() > 0 {
				shape += "\n" + filepath.Base(lock) + ": taken"
			}
		}
		if met[shape] {
			return nil
		}
		met[shape] = true
		atOnce, cancel := context.WithCancel(t.Context())
		cancel()
		err := runOp(atOnce, second, dbPath, w.since)
		if err != nil && (strings.Contains(err.Error(), "is in use by") || strings.Contains(err.Error(), "is working on the restore files") || strings.Contains(err.Error(), "gave up waiting for")) {
			*refused++
			return nil
		}
		if strings.Contains(shape, "\nnexul.db.lock: taken") {
			*beside++
		}
		before, done = shape, true
		return nil
	}))
	err := runOp(t.Context(), "start", dbPath, w.since)
	why := fmt.Sprintf("the %s met the %s at:\n%s\nthe next start: %v\nand after it:\n%s", second, first, before, err, w.shape(dir))
	require.NoError(t, err, why)
	require.Contains(t, w.shape(dir), ": live and logged, ", why)
	assert.Contains(t, []string{"live and logged, 0 behind, id aaaaaaaa", "restored, 0 behind, id new"}, w.contents(dbPath), why)
	return done
}

// TestKilledChild is the process trace runs: one start or rollback of the server, up to where it would serve.
func TestKilledChild(t *testing.T) {
	op, dbPath := os.Getenv("NEXUL_KILL_OP"), os.Getenv("NEXUL_KILL_DB")
	if op == "" {
		return
	}
	since, err := time.Parse(time.RFC3339, os.Getenv("NEXUL_KILL_SINCE"))
	require.NoError(t, err)
	if exists(filepath.Join(filepath.Dir(dbPath), beingRead)) && exists(dbPath) {
		reader, err := OpenDB(dbPath)
		require.NoError(t, err)
		tx, err := reader.BeginTx(t.Context(), &sql.TxOptions{ReadOnly: true})
		require.NoError(t, err)
		var n int
		require.NoError(t, tx.QueryRow(`SELECT COUNT(*) FROM marks`).Scan(&n)) // held to the process's end
	}
	require.NoError(t, stopAtFileCalls())
	msg := ""
	if err := runOp(context.Background(), op, dbPath, since); err != nil {
		msg = err.Error()
	}
	require.NoError(t, os.WriteFile(os.Getenv("NEXUL_KILL_OUT"), []byte(msg), 0o600))
}

// runOp is what the server binary does: a start up to where it would serve, a rollback, or a restore staged from the
// file beside the data folder.
func runOp(ctx context.Context, op, dbPath string, since time.Time) (err error) {
	switch op {
	case "rollback":
		_, err := RollBackUpgrade(ctx, dbPath, since)
		return err
	case "restore":
		cp, err := prepareFrom(ctx, dbPath, filepath.Join(filepath.Dir(filepath.Dir(dbPath)), "backup.db"))
		if err != nil {
			return err
		}
		return StageRestore(ctx, dbPath, cp.Path, backups.RestoreRequest{Name: "backup.db", SHA256: cp.SHA256})
	}
	lock, err := LockDatabase(ctx, dbPath, "a server")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, lock.Release()) }()
	backupDir := filepath.Join(filepath.Dir(dbPath), "backups")
	if _, err := ApplyPendingRestore(ctx, lock, backupDir); err != nil {
		return err
	}
	db, err := OpenDB(dbPath)
	if err != nil {
		return err
	}
	applied, err := MigrateWithBackup(db, backupDir, "v2", nil)
	if err == nil {
		smallCompactionOf(1<<20).atStart(ctx, db, dbPath, applied > 0, func() {}, slog.New(slog.DiscardHandler))
	}
	return errors.Join(err, db.Close())
}

// beforeEachFileCall runs cmd to its end and calls at while the child stands still before a call that changes a file.
func beforeEachFileCall(cmd *exec.Cmd, at func() error) error {
	runtime.LockOSThread() // ptrace answers only the thread that started the child
	defer runtime.UnlockOSThread()
	cmd.SysProcAttr = &syscall.SysProcAttr{Ptrace: true, Setpgid: true, Pdeathsig: syscall.SIGKILL}
	if err := cmd.Start(); err != nil {
		return errNoTrace{err}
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

// errNoTrace is a machine that won't let a test trace its own child, as some containers don't.
type errNoTrace struct{ error }

// needsTrace skips a test on such a machine.
func needsTrace(t *testing.T) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestKilledChild$")
	if err := beforeEachFileCall(cmd, func() error { return nil }); errors.As(err, &errNoTrace{}) || errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.ENOSYS) {
		t.Skipf("this machine refuses ptrace: %v", err)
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
	err := walkFolder(dir, func(name, path string) error {
		line := stampInName.ReplaceAllString(name, "<time>")
		switch {
		case strings.HasSuffix(name, "-shm") || strings.HasSuffix(name, "lock"): // built again, or empty of meaning
			return nil
		case strings.Contains(name, "-wal"): // its rows are read with its database
			if info, err := os.Stat(path); err != nil || info.Size() == 0 {
				return err
			}
		case strings.Contains(name, ".db"):
			line += ": " + w.contents(path)
		case filepath.Base(name) == pendingMarker:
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
	if !exists(path) {
		return "no file"
	}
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
	var damage string
	if err := db.QueryRow(`PRAGMA quick_check(1)`).Scan(&damage); err != nil || damage != "ok" {
		return "damaged: " + damage
	}
	if id != "aaaaaaaa" {
		id = "new"
	}
	return fmt.Sprintf("%s, %d behind, id %s", marks, len(versions)-applied, id)
}

// startsKilled runs a start on copies of dbPath's folder, killed at about points moments spread over every call that
// changes a file, and returns the database each leaves.
func startsKilled(t *testing.T, dbPath string, points int) []string {
	t.Helper()
	needsTrace(t)
	run := func(at func(dir string, call int) error) (calls int) {
		dir := filepath.Join(t.TempDir(), "data")
		require.NoError(t, copyFolder(t, dir, filepath.Dir(dbPath)))
		cmd, out := childCommand(t, "start", dir, time.Now())
		require.NoError(t, beforeEachFileCall(cmd, func() error {
			calls++
			return at(dir, calls)
		}))
		failed, err := os.ReadFile(out)
		require.NoError(t, err)
		require.Empty(t, string(failed), "a start nothing kills")
		return calls
	}
	every := max(1, run(func(string, int) error { return nil })/points)
	var left []string
	run(func(dir string, call int) error {
		if call%every != 0 {
			return nil
		}
		killed := filepath.Join(t.TempDir(), "data")
		left = append(left, filepath.Join(killed, "nexul.db"))
		return copyFolder(t, killed, dir)
	})
	return left
}

// A start killed while a bulk move runs leaves every row in the old place or every row in the new one, whole, and the
// next start ends with them all.
func TestBulkMoves_KilledAnywhere_TheNextStartHasEveryByte(t *testing.T) {
	t.Parallel()
	const twelve = `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 12) `
	for version, tt := range map[string]struct{ rows, before, after string }{
		"0553_user_pictures": {
			rows:   twelve + `INSERT INTO users (id, login, avatar_override_url, created_at, updated_at) SELECT 'u-' || i, 'person' || i, hex(randomblob(150000)), 1, 1 FROM n`,
			before: `SELECT id, avatar_override_url FROM users`,
			after:  `SELECT user_id, picture FROM user_pictures`,
		},
		"0554_attachments_data_last": {
			rows: `INSERT INTO docs (id, title, body, created_at, updated_at) VALUES ('d-1', 'Spec', '', 1, 1);` + twelve +
				`INSERT INTO attachments (id, doc_id, name, content_type, size, data, created_at) SELECT 'a-' || i, 'd-1', 'shot.png', 'image/png', 300000, randomblob(300000), i FROM n`,
			before: `SELECT id, data FROM attachments`,
			after:  `SELECT id, data FROM attachments`,
		},
	} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			db := migrateBefore(t, version)
			_, err := db.Exec(tt.rows)
			require.NoError(t, err)
			want := sumsOf(t, db, tt.before)
			require.Len(t, want, 12)
			live := filepath.Join(t.TempDir(), "data", "nexul.db")
			require.NoError(t, os.MkdirAll(filepath.Dir(live), 0o700))
			_, err = db.Exec(`VACUUM INTO ?`, live)
			require.NoError(t, err)

			before, after := 0, 0
			for _, killed := range startsKilled(t, live, 40) {
				db, err := OpenDB(killed)
				require.NoError(t, err)
				if len(upgradeColumn(t, db, `SELECT version FROM schema_migrations WHERE version = '`+version+`'`)) == 0 {
					before++
					assert.Equal(t, want, sumsOf(t, db, tt.before))
				} else {
					after++
					assert.Equal(t, want, sumsOf(t, db, tt.after))
				}
				require.NoError(t, db.Close())
				require.NoError(t, runOp(t.Context(), "start", killed, time.Now()))
				db, err = OpenDB(killed)
				require.NoError(t, err)
				assert.Equal(t, want, sumsOf(t, db, tt.after))
				assert.Equal(t, []string{"ok"}, upgradeColumn(t, db, `PRAGMA integrity_check`))
				require.NoError(t, db.Close())
			}
			t.Logf("%d kills before the move was whole, %d after", before, after)
			assert.NotZero(t, before)
			assert.NotZero(t, after)
		})
	}
}
