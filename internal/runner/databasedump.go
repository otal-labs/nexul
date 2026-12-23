package runner

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/version"
)

const (
	// lastWithoutDatabases is the newest release whose runner does not know database_dump.
	lastWithoutDatabases = lastWithout0125
	// maxDump is the largest dump kept, compressed.
	maxDump = 50 << 30
	// dumpRoom is what a dump and a restore leave free: a disk that is full stops the database itself.
	dumpRoom = 1 << 30
	// dumpRoomEvery is how much is written between two looks at the free space.
	dumpRoomEvery = 64 << 20
	// dumpSays is how many of a database's own last messages come back.
	dumpSays = 20
	// dumpAnswer is how long past its limit the server waits for a runner's answer.
	dumpAnswer = 2 * time.Minute
	// dumpHandover is how long work waits for the one before: the server asks for the next on an answer sent just before its end.
	dumpHandover = 750 * time.Millisecond
	dumpsDir     = "dumps"
	partSuffix   = ".part"
)

// What a database_dump does. A script comes with the first three, so a new database kind needs no new runner.
const (
	// DumpSave writes what the script prints to File, checks it and keeps it whole or not at all.
	DumpSave = "save"
	// DumpLoad checks File again and gives it to the script as its input.
	DumpLoad = "load"
	// DumpRun only runs the script, and a dropped connection does not stop it: it is the step that swaps databases.
	DumpRun = "run"
	// DumpSend and DumpReceive move File over a stream, and DumpDrop removes it.
	DumpSend    = "send"
	DumpReceive = "receive"
	DumpDrop    = "drop"
)

// Dump is one database_dump's work, and in its result what the dump turned out to be.
type Dump struct {
	Action string `json:"action,omitempty"`
	// File is the dump's name in the stack's own folder on the machine.
	File string `json:"file,omitempty"`
	// Marker starts the line the database's tool ends every whole dump with.
	Marker string `json:"marker,omitempty"`
	SHA256 string `json:"sha256,omitempty"`
	// Size is the file's, and Tables how many tables it creates.
	Size   int64 `json:"size,omitempty"`
	Tables int   `json:"tables,omitempty"`
	// Data is how large the database was as it was dumped, indexes included; its script says so.
	Data int64 `json:"data,omitempty"`
	// Prints is what a run's script printed.
	Prints []string `json:"prints,omitempty"`
	// NeverStarted is that the script did not run at all, which nothing else about a failure proves.
	NeverStarted bool `json:"never_started,omitempty"`
	// Says is the database's own last errors and warnings, never the statement or the row one was about.
	Says []string `json:"says,omitempty"`
}

var (
	dumpFile = regexp.MustCompile(`^[0-9a-zA-Z][0-9a-zA-Z-]{0,99}\.sql\.gz$`)
	// dumpComplaint keeps the lines that say what went wrong: MariaDB's client prints the whole statement beside them.
	dumpSize      = regexp.MustCompile(`^NEXUL-SIZE ([0-9]{1,18})$`)
	dumpComplaint = regexp.MustCompile(`^(ERROR|WARNING|FATAL|pg_dump: |mariadb-dump: |psql:.*(ERROR|WARNING|FATAL)|OCI runtime |Error response from daemon)`)
)

func (f *Frame) validateDatabaseDump() error {
	d := f.Dump
	if f.ID == "" || d == nil || !slugPattern.MatchString(f.StackSlug) {
		return fmt.Errorf("%w: database_dump requires id, dump and a stack_slug", apperrs.ErrInvalid)
	}
	if !oneOf(d.Action, DumpSave, DumpLoad, DumpRun, DumpSend, DumpReceive, DumpDrop) {
		return fmt.Errorf("%w: database_dump does not know the action %q", apperrs.ErrInvalid, d.Action)
	}
	if d.Action != DumpRun && !dumpFile.MatchString(d.File) {
		return fmt.Errorf("%w: database_dump requires the dump's file name", apperrs.ErrInvalid)
	}
	scripted := oneOf(d.Action, DumpSave, DumpLoad, DumpRun)
	if scripted && (f.Container == "" || strings.HasPrefix(f.Container, "-") || f.Script == "" || f.TimeoutSeconds < 1) {
		return fmt.Errorf("%w: database_dump %s requires a container, a script and a timeout", apperrs.ErrInvalid, d.Action)
	}
	if oneOf(d.Action, DumpSave, DumpLoad) && d.Marker == "" {
		return fmt.Errorf("%w: database_dump %s requires the marker a whole dump ends with", apperrs.ErrInvalid, d.Action)
	}
	return nil
}

// ---- the files ----

// feedRunner runs a command with in as its input, and what it prints and what it complains of apart.
type feedRunner func(ctx context.Context, in io.Reader, out, complaints io.Writer, name string, args ...string) error

func shellFeed(ctx context.Context, in io.Reader, out, complaints io.Writer, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in, out, complaints
	killTree(cmd)
	cmd.WaitDelay = commandStopWait
	return cmd.Run()
}

// Database implements Executor.Database.
func (e *ShellExecutor) Database(ctx context.Context, f Frame) Frame {
	d := *f.Dump
	d.Says = nil
	d.Prints, d.NeverStarted = nil, false
	result := Frame{Type: FrameDatabaseDumpResult, ID: f.ID, Status: ShellStatusFailed, Dump: &d}
	err := e.database(ctx, f, &result)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	result.Status = ShellStatusSucceeded
	return result
}

func (e *ShellExecutor) database(ctx context.Context, f Frame, result *Frame) error {
	dir := e.dumpDir(f)
	path := filepath.Join(dir, f.Dump.File)
	switch f.Dump.Action {
	case DumpSave:
		return e.saveDump(ctx, f, dir, result)
	case DumpLoad:
		return e.loadDump(ctx, f, dir, result)
	case DumpRun:
		prints := &lineSplitter{emit: func(line string) {
			if len(result.Dump.Prints) < dumpSays {
				result.Dump.Prints = append(result.Dump.Prints, line)
			}
		}}
		defer prints.flush()
		return e.runOnDatabase(ctx, f, nil, prints, result)
	case DumpDrop:
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return plainPath(err)
		}
		return nil
	}
	return fmt.Errorf("%s needs a stream", f.Dump.Action)
}

func (e *ShellExecutor) dumpDir(f Frame) string {
	root := f.StackRoot
	if root == "" {
		root = e.stackRoot
	}
	return filepath.Join(root, "stacks", f.StackSlug, dumpsDir)
}

// plainPath is err without the machine's folders in it.
func plainPath(err error) error {
	var p *os.PathError
	if errors.As(err, &p) {
		return fmt.Errorf("%s %s: %w", p.Op, filepath.Base(p.Path), p.Err)
	}
	return err
}

// saveDump writes the dump beside its name and gives it the name once the script ended well and the file, read back from the
// disk, is a whole dump. Nothing else ever has that name, so a good dump is never written over.
func (e *ShellExecutor) saveDump(ctx context.Context, f Frame, dir string, result *Frame) error {
	return writeWhole(dir, f.Dump.File, func(out io.Writer) error {
		gz, err := gzip.NewWriterLevel(out, gzip.DefaultCompression)
		if err != nil {
			return err
		}
		if err := e.runOnDatabase(ctx, f, nil, gz, result); err != nil {
			return err
		}
		return gz.Close()
	}, func(path string) error {
		got, err := checkDump(ctx, path, f.Dump.Marker)
		result.Dump.Size, result.Dump.SHA256, result.Dump.Tables = got.size, got.sum, got.tables
		return err
	})
}

// writeWhole has write fill a file of its own in dir, and names it name only when check, reading it back, finds it good.
func writeWhole(dir, name string, write func(io.Writer) error, check func(path string) error) (err error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return plainPath(err)
	}
	if left, err := filepath.Glob(filepath.Join(dir, "*"+partSuffix)); err == nil {
		for _, p := range left {
			_ = os.Remove(p) //nolint:errcheck // a stopped runner left it; one that stays only takes room
		}
	}
	path := filepath.Join(dir, name)
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%s is there already", name)
	}
	file, err := os.OpenFile(path+partSuffix, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return plainPath(err)
	}
	defer func() {
		_ = file.Close() //nolint:errcheck // closed below when it matters
		if err != nil {
			_ = os.Remove(path + partSuffix) //nolint:errcheck // the next one removes what stays
		}
	}()
	buf := bufio.NewWriterSize(&roomWriter{w: file, dir: dir}, 1<<20)
	if err := write(buf); err != nil {
		return err
	}
	if err := buf.Flush(); err != nil {
		return plainPath(err)
	}
	if err := errors.Join(file.Sync(), file.Close()); err != nil {
		return plainPath(err)
	}
	if err := check(path + partSuffix); err != nil {
		return err
	}
	if err := os.Rename(path+partSuffix, path); err != nil {
		return plainPath(err)
	}
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()  //nolint:errcheck // some file systems refuse it; the name is then written a little later
		_ = d.Close() //nolint:errcheck // it was only read
	}
	return nil
}

// roomWriter stops a file at maxDump, and before it leaves the disk without dumpRoom.
type roomWriter struct {
	w             io.Writer
	dir           string
	written, look int64
}

func (r *roomWriter) Write(p []byte) (int, error) {
	if r.written >= r.look {
		if err := roomFor(r.dir, 0); err != nil {
			return 0, err
		}
		r.look = r.written + dumpRoomEvery
	}
	if r.written+int64(len(p)) > maxDump {
		return 0, fmt.Errorf("the dump is larger than %d GB", int64(maxDump>>30))
	}
	n, err := r.w.Write(p)
	r.written += int64(n)
	return n, err
}

// roomFor refuses when the disk dir is on would be left with less than dumpRoom after need more bytes.
func roomFor(dir string, need int64) error {
	free, err := freeDisk(dir)
	if err != nil {
		return nil //nolint:nilerr // a file system that does not say how full it is still says when it is full
	}
	if free-need < dumpRoom {
		return fmt.Errorf("the machine's disk is too full: %d MB are free, and this needs %d MB and leaves 1 GB", free>>20, need>>20)
	}
	return nil
}

// checked is what reading a dump back found.
type checked struct {
	size   int64
	sum    string
	tables int
	// raw is its size once unpacked.
	raw int64
}

// checkDump reads the dump at path to its end: the packing's own checksum has to hold, and the database tool's last line has
// to be there with nothing of the data after it. Once ctx is over nobody hears of the dump, so it is no good one.
func checkDump(ctx context.Context, path, marker string) (checked, error) {
	var c checked
	file, err := os.Open(path)
	if err != nil {
		return c, plainPath(err)
	}
	defer func() { _ = file.Close() }() //nolint:errcheck // it is only read
	sum := sha256.New()
	counted := &countingReader{r: io.TeeReader(whileWanted{ctx, file}, sum)}
	packed := bufio.NewReaderSize(counted, 1<<20)
	gz, err := gzip.NewReader(packed)
	if err != nil {
		return c, fmt.Errorf("the dump cannot be unpacked: %w", err)
	}
	lines := &dumpLines{marker: marker}
	if c.raw, err = io.Copy(lines, gz); err != nil {
		return c, fmt.Errorf("the dump is cut or damaged: %w", err)
	}
	if _, err := io.Copy(io.Discard, packed); err != nil {
		return c, plainPath(err)
	}
	lines.line()
	c.size, c.sum, c.tables = counted.n, hex.EncodeToString(sum.Sum(nil)), lines.tables
	if c.raw == 0 {
		return c, errors.New("the dump is empty")
	}
	if !lines.ended {
		return c, errors.New("the dump is cut: the line that ends a whole one is missing")
	}
	return c, nil
}

// whileWanted reads r until ctx is over.
type whileWanted struct {
	ctx context.Context //nolint:containedctx // it is one read's
	r   io.Reader
}

func (w whileWanted) Read(p []byte) (int, error) {
	if w.ctx.Err() != nil {
		return 0, errors.New("it was stopped before it ended")
	}
	return w.r.Read(p)
}

// dumpLines reads a dump by the start of each line: whether its last words are the marker, and how many tables it creates.
type dumpLines struct {
	marker string
	head   []byte
	ended  bool
	tables int
}

const lineHead = 80

func (l *dumpLines) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) > 0 {
		end := bytes.IndexByte(p, '\n')
		part := p
		if end >= 0 {
			part = p[:end]
		}
		if room := lineHead - len(l.head); room > 0 {
			l.head = append(l.head, part[:min(room, len(part))]...)
		}
		if end < 0 {
			return n, nil
		}
		l.line()
		p = p[end+1:]
	}
	return n, nil
}

func (l *dumpLines) line() {
	line := strings.TrimSpace(string(l.head))
	l.head = l.head[:0]
	if strings.HasPrefix(line, l.marker) {
		l.ended = true
		return
	}
	// pg_dump ends with a comment's border and, since 2025, the end of its restricted mode.
	if line != "" && line != "--" && !strings.HasPrefix(line, `\unrestrict `) {
		l.ended = false
	}
	if what, ok := strings.CutPrefix(line, "CREATE "); ok && strings.Contains(" "+what, " TABLE ") {
		l.tables++
	}
}

func (e *ShellExecutor) loadDump(ctx context.Context, f Frame, dir string, result *Frame) error {
	path := filepath.Join(dir, f.Dump.File)
	got, err := checkDump(ctx, path, f.Dump.Marker)
	if err != nil {
		return err
	}
	if f.Dump.SHA256 != "" && got.sum != f.Dump.SHA256 {
		return errors.New("the dump's file is not the one that was saved: its checksum differs")
	}
	result.Dump.Size, result.Dump.SHA256, result.Dump.Tables = got.size, got.sum, got.tables
	file, err := os.Open(path)
	if err != nil {
		return plainPath(err)
	}
	defer func() { _ = file.Close() }() //nolint:errcheck // it is only read
	gz, err := gzip.NewReader(bufio.NewReaderSize(file, 1<<20))
	if err != nil {
		return err
	}
	return e.runOnDatabase(ctx, f, gz, io.Discard, result)
}

// runOnDatabase runs f's script inside its container, as a job's command is (containerrun.go).
func (e *ShellExecutor) runOnDatabase(ctx context.Context, f Frame, in io.Reader, out io.Writer, result *Frame) error {
	// By its id from here on, and only a container of this stack: a deploy can give the name to a new one meanwhile.
	db, err := startedContainer(ctx, e.output, f.Container, f.StackSlug)
	if err != nil {
		result.Dump.NeverStarted = true
		return err
	}
	mask, err := e.containerEnvMask(ctx, db.id)
	if err != nil {
		result.Dump.NeverStarted = true
		return fmt.Errorf("the container %s was not found", f.Container)
	}
	timeout := time.Duration(f.TimeoutSeconds) * time.Second
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	stdout := &afterPID{w: out}
	says := &runTail{mask: mask, keep: dumpSays}
	complaints := &lineSplitter{emit: func(line string) {
		if size := dumpSize.FindStringSubmatch(line); size != nil {
			result.Dump.Data, _ = strconv.ParseInt(size[1], 10, 64) //nolint:errcheck // the pattern holds it to what fits
			return
		}
		if dumpComplaint.MatchString(line) {
			says.add(LogStreamStderr, line)
		}
	}}
	args := []string{"exec", db.id, "sh", "-c", containerRunScript, f.Script}
	if in != nil {
		args = append([]string{"exec", "-i"}, args[1:]...)
	}
	err = e.feed(runCtx, in, stdout, complaints, "docker", args...)
	complaints.flush()
	_, lines, _ := says.end()
	for _, l := range lines {
		result.Dump.Says = append(result.Dump.Says, l.Line)
	}
	if runCtx.Err() != nil {
		e.killInContainer(ctx, db, stdout.pid)
	}
	if ctx.Err() != nil {
		return errors.New("it was stopped before it ended")
	}
	if runCtx.Err() != nil {
		return fmt.Errorf("it was stopped: it had not ended after %s", timeout)
	}
	return e.howItEnded(f.Container, stdout, err, result)
}

// howItEnded is why a script that was neither stopped nor out of time failed, nil when it did not.
func (e *ShellExecutor) howItEnded(container string, stdout *afterPID, err error, result *Frame) error {
	if stdout.err != nil {
		return stdout.err
	}
	var exit *exec.ExitError
	exited := errors.As(err, &exit)
	if stdout.pid == 0 && (exited || err == nil) {
		result.Dump.NeverStarted = true
		return errors.New("its container is not running, or has no shell")
	}
	if exited {
		result.ExitCode = exit.ExitCode()
		return fmt.Errorf("the database's tool ended with exit code %d", exit.ExitCode())
	}
	if err != nil {
		e.log.Warn("work on a database could not be run", "container", container, "error", errors.Unwrap(err))
		return errors.New("the runner could not run Docker, or its input broke off")
	}
	return nil
}

// afterPID keeps the process id a command prints as its first line and passes on the rest as it is.
type afterPID struct {
	w    io.Writer
	head []byte
	done bool
	pid  int
	err  error
}

func (a *afterPID) Write(p []byte) (int, error) {
	n := len(p)
	if !a.done {
		end := bytes.IndexByte(p, '\n')
		if end < 0 {
			a.head = append(a.head, p...)
			return n, nil
		}
		a.pid, _ = strconv.Atoi(string(append(a.head, p[:end]...))) //nolint:errcheck // zero says the command never started
		a.done, p = true, p[end+1:]
	}
	if len(p) == 0 {
		return n, nil
	}
	if _, err := a.w.Write(p); err != nil {
		a.err = err
		return 0, err
	}
	return n, nil
}

// ---- moving a dump ----

// SendDump implements Executor.SendDump: a line saying how long the file is, or why there is none, and then the file.
func (e *ShellExecutor) SendDump(f Frame, stream io.ReadWriter) error {
	file, err := os.Open(filepath.Join(e.dumpDir(f), f.Dump.File))
	if err != nil {
		return refuseDump(stream, plainPath(err))
	}
	defer func() { _ = file.Close() }() //nolint:errcheck // it is only read
	info, err := file.Stat()
	if err != nil {
		return refuseDump(stream, plainPath(err))
	}
	if _, err := fmt.Fprintf(stream, "ok %d\n", info.Size()); err != nil {
		return err
	}
	_, err = io.CopyBuffer(stream, struct{ io.Reader }{file}, make([]byte, imageBuffer))
	return err
}

// ReceiveDump implements Executor.ReceiveDump: it takes a dump as long as it was told, and answers whether it is that one.
func (e *ShellExecutor) ReceiveDump(f Frame, stream io.ReadWriter) error {
	sum := sha256.New()
	err := writeWhole(e.dumpDir(f), f.Dump.File, func(out io.Writer) error {
		if err := roomFor(e.dumpDir(f), f.Dump.Size); err != nil {
			return err
		}
		_, err := io.CopyN(io.MultiWriter(out, sum), stream, f.Dump.Size)
		return err
	}, func(string) error {
		if hex.EncodeToString(sum.Sum(nil)) != f.Dump.SHA256 {
			return errors.New("what arrived is not the dump that was saved: its checksum differs")
		}
		return nil
	})
	if err != nil {
		return refuseDump(stream, err)
	}
	_, err = io.WriteString(stream, "ok 0\n")
	return err
}

func refuseDump(stream io.Writer, why error) error {
	_, _ = fmt.Fprintf(stream, "error %s\n", strings.ReplaceAll(why.Error(), "\n", " ")) //nolint:errcheck // the server says the stream broke off
	return why
}

// ---- the runner's connection ----

// startDump does one database_dump in its own goroutine. A dropped connection stops it, save for the swap.
func (c *Client) startDump(ctx context.Context, f Frame, answer func(Frame)) {
	refuse := func(why string, neverStarted bool) {
		answer(Frame{Status: ShellStatusRefused, Error: why, Dump: &Dump{NeverStarted: neverStarted}})
	}
	release, before := c.takeDump(f.StackSlug)
	c.streams.Go(func() {
		defer c.applyDeferredUpdate()
		defer c.contained(f, func(msg string) { refuse(msg, false) })
		if release == nil {
			select {
			case <-before:
				release, _ = c.takeDump(f.StackSlug)
			case <-time.After(dumpHandover):
			case <-ctx.Done():
			}
		}
		if release == nil {
			refuse("the runner is still at work on this stack's database", true)
			return
		}
		defer release()
		if oneOf(f.Dump.Action, DumpSend, DumpReceive) {
			c.streamDump(ctx, f)
			return
		}
		workCtx := ctx
		if f.Dump.Action == DumpRun {
			workCtx = context.WithoutCancel(ctx)
		}
		answer(c.cfg.Executor.Database(workCtx, f))
	})
}

// takeDump marks slug's database at work until release; a nil release is one at work already, over once before closes.
func (c *Client) takeDump(slug string) (release func(), before <-chan struct{}) {
	c.shellMu.Lock()
	defer c.shellMu.Unlock()
	if before := c.dumps[slug]; before != nil {
		return nil, before
	}
	done := make(chan struct{})
	c.dumps[slug] = done
	return func() {
		c.shellMu.Lock()
		delete(c.dumps, slug)
		c.shellMu.Unlock()
		close(done)
	}, nil
}

// answerDump is the answer startDump gives the server.
func (c *Client) answerDump(ctx context.Context, conn *websocket.Conn, id string) func(Frame) {
	return func(a Frame) {
		a.Type, a.ID = FrameDatabaseDumpResult, id
		c.sendFrame(ctx, conn, a)
	}
}

func (c *Client) streamDump(ctx context.Context, f Frame) {
	ws, err := c.dialStream(ctx, f.ID)
	if err != nil {
		c.log.Warn("dump stream dial failed", "stream", f.ID, "error", err)
		return
	}
	defer func() { _ = ws.CloseNow() }() //nolint:errcheck // closed below when it went well
	stream := websocket.NetConn(ctx, ws, websocket.MessageBinary)
	move := c.cfg.Executor.SendDump
	if f.Dump.Action == DumpReceive {
		move = c.cfg.Executor.ReceiveDump
	}
	if err := move(f, stream); err != nil {
		c.log.Warn("dump not moved", "action", f.Dump.Action, "stack", f.StackSlug, "error", err)
	}
	_ = stream.Close() //nolint:errcheck // the server knows a whole one by its length and its answer
}

// ---- server side ----

// ErrDumpOutcomeUnknown is a database_dump whose runner went away before it answered.
var ErrDumpOutcomeUnknown = errors.New("the machine's runner disconnected before it answered")

// DumpWork is one database_dump for a stack's container on a machine.
type DumpWork struct {
	Machine, Slug, Container, Script string
	Timeout                          time.Duration
	Dump                             Dump
}

// dumpConn is a runner on machine that knows database_dump, or why there is none.
func (h *Handler) dumpConn(machine string) (*runnerConn, error) {
	c := h.connOnMachine(machine)
	if c == nil {
		return nil, apperrs.Retryable(fmt.Errorf("no runner on %s is connected", machine))
	}
	if c.version == "" || !version.Newer(c.version, lastWithoutDatabases) {
		return nil, fmt.Errorf("%w: the runner on %s is too old for database backups; it updates itself, then this works", apperrs.ErrConflict, machine)
	}
	return c, nil
}

// WorkOnDatabase has a runner on the machine do work and returns what it answered. An error of the work itself is in the
// answer's Error; err is a runner that was not asked, or, as ErrDumpOutcomeUnknown, never answered.
func (h *Handler) WorkOnDatabase(ctx context.Context, work DumpWork) (Frame, error) {
	c, err := h.dumpConn(work.Machine)
	if err != nil {
		return Frame{}, err
	}
	answer, err := h.ask(ctx, c, h.dumpFrame(ctx, work), work.Timeout+dumpAnswer)
	if err != nil {
		return Frame{}, fmt.Errorf("%w: %w", ErrDumpOutcomeUnknown, err)
	}
	if answer.Dump == nil {
		answer.Dump = &Dump{}
	}
	return answer, nil
}

func (h *Handler) dumpFrame(ctx context.Context, work DumpWork) Frame {
	return Frame{
		Type: FrameDatabaseDump, StackSlug: work.Slug, StackRoot: h.stackRootFor(ctx, work.Machine), Container: work.Container,
		Script: work.Script, TimeoutSeconds: int(work.Timeout / time.Second), Dump: &work.Dump,
	}
}

// OpenDump reads a dump's file from its machine; the reader fails unless all size bytes of it arrive.
func (h *Handler) OpenDump(ctx context.Context, machine, slug, file string) (r io.ReadCloser, size int64, err error) {
	_, heard, stop, err := h.dumpStream(ctx, DumpWork{Machine: machine, Slug: slug, Dump: Dump{Action: DumpSend, File: file}})
	if err != nil {
		return nil, 0, err
	}
	buffered := bufio.NewReaderSize(heard, imageBuffer)
	size, err = dumpHeader(buffered)
	if err != nil {
		stop()
		return nil, 0, err
	}
	return dumpReader{Reader: buffered, stop: stop}, size, nil
}

type dumpReader struct {
	io.Reader
	stop func()
}

func (d dumpReader) Close() error {
	d.stop()
	return nil
}

// PutDump writes size bytes of r to the machine as a dump's file, which is there only once all of it is and has the checksum.
func (h *Handler) PutDump(ctx context.Context, machine, slug, file, sum string, size int64, r io.Reader) error {
	conn, heard, stop, err := h.dumpStream(ctx, DumpWork{Machine: machine, Slug: slug, Dump: Dump{Action: DumpReceive, File: file, SHA256: sum, Size: size}})
	if err != nil {
		return err
	}
	defer stop()
	n, copyErr := io.CopyBuffer(conn, io.LimitReader(r, size), make([]byte, imageBuffer))
	if copyErr == nil && n < size {
		return errors.New("the dump broke off on its way to the machine")
	}
	// A runner that refuses stops reading, so its reason is worth more than the write that failed on it.
	_, err = dumpHeader(bufio.NewReader(heard))
	return err
}

// dumpStream opens the stream a send or a receive moves its file over; stop ends it.
func (h *Handler) dumpStream(ctx context.Context, work DumpWork) (conn io.ReadWriteCloser, heard io.Reader, stop func(), err error) {
	c, err := h.dumpConn(work.Machine)
	if err != nil {
		return nil, nil, nil, err
	}
	stream, err := h.openStream(ctx, c, h.dumpFrame(ctx, work))
	if err != nil {
		return nil, nil, nil, err
	}
	quiet := time.AfterFunc(imageSilence, func() {
		defer logging.Recover(h.log, "dump stream")
		_ = stream.Close() //nolint:errcheck // the reader reports it
	})
	quiet.Stop()
	unhook := context.AfterFunc(ctx, func() {
		defer logging.Recover(h.log, "dump stream")
		_ = stream.Close() //nolint:errcheck // the reader reports it
	})
	return stream, &heardReader{r: stream, quiet: quiet}, func() {
		unhook()
		quiet.Stop()
		_ = stream.Close() //nolint:errcheck // the file is over or it failed
	}, nil
}

// dumpHeader reads the line a runner answers a send or a receive with.
func dumpHeader(r *bufio.Reader) (int64, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return 0, errors.New("the machine's runner broke off")
	}
	line = strings.TrimSpace(line)
	if why, refused := strings.CutPrefix(line, "error "); refused {
		return 0, errors.New(why)
	}
	size, err := strconv.ParseInt(strings.TrimPrefix(line, "ok "), 10, 64)
	if err != nil || size < 0 {
		return 0, errors.New("the machine's runner answered something else")
	}
	return size, nil
}
