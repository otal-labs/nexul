package deploy

import (
	"context"
	"embed"
	"fmt"
	"hash/fnv"
	"io"
	"regexp"
	"slices"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// The bounds a database's backups live in (ADR 0505).
const (
	DefaultDumpsKept = 7
	MaxDumpsKept     = 30
	// restoreDumpsKept is how many of the dumps made before a restore are kept, beside the ones the setting counts.
	restoreDumpsKept = 3
	failedDumpsKept  = 20
	restoresKept     = 20
	// DumpsOutliveStack is how long a deleted stack's dumps stay.
	DumpsOutliveStack = 30 * 24 * time.Hour
	// dumpRowOutlives is how long past that the row of a dump whose machine never came back is still tried.
	dumpRowOutlives = 90 * 24 * time.Hour
	// dumpsListed bounds a stack's list: retention keeps it well under, save for dumps an unreachable machine still has.
	dumpsListed = 200
	// nightHour is the UTC hour within which the nightly dumps start, each stack at a minute of its own.
	nightHour = 3
	dumpLate  = time.Hour
	// afterDeploy is how long a night's dump that met a deploy waits before its one more try.
	afterDeploy = 10 * time.Minute
	// loadMargin is what a restore leaves free beside the copy, for the database's own log as it loads.
	loadMargin = 1 << 30

	dumpLimit    = 6 * time.Hour
	loadLimit    = 12 * time.Hour
	swapLimit    = 10 * time.Minute
	tidyLimit    = 5 * time.Minute
	dropLimit    = time.Minute
	bucketLimit  = 6 * time.Hour
	databaseSave = 10 * time.Second
)

// DumpStatus is where a dump or a restore stands.
type DumpStatus string

const (
	DumpRunning   DumpStatus = "running"
	DumpSucceeded DumpStatus = "succeeded"
	DumpFailed    DumpStatus = "failed"
)

// DumpOrigin is what a dump was made for.
type DumpOrigin string

const (
	DumpScheduled DumpOrigin = "schedule"
	DumpManual    DumpOrigin = "manual"
	// DumpBeforeRestore is the state a restore was about to replace.
	DumpBeforeRestore DumpOrigin = "restore"
)

// The steps of a restore. Nothing the app reads or writes changes before restoreSwapping.
const (
	restoreFetching = "fetching"
	restoreLoading  = "loading"
	restoreSaving   = "saving"
	restoreSwapping = "swapping"
)

// DatabaseSettings is a database stack's backup setting; a stack that never had one has the defaults, off.
type DatabaseSettings struct {
	StackID string `json:"-"`
	Engine  string `json:"-"`
	Service string `json:"-"`
	Enabled bool   `json:"enabled"`
	Keep    int    `json:"keep"`
	// NextRunAt is when the next nightly dump is due; one whose machine was away stays due.
	NextRunAt   *time.Time `json:"next_run_at,omitempty"`
	MissedRunAt *time.Time `json:"-"`
	// Failing is that the last backup did not end well, which its people were told once.
	Failing bool `json:"failing"`
	// Retried is that this night's dump met a deploy and is due once more; Untidy that something may be left on the machine.
	Retried bool `json:"-"`
	Untidy  bool `json:"-"`
	// Leftovers are databases a restore set aside and never removed, since it broke off. They hold the data from before it.
	Leftovers []DatabaseLeftover `json:"leftovers,omitempty"`
	UpdatedAt time.Time          `json:"-"`
}

// DatabaseLeftover is a database a restore that broke off left beside the real one; only a person removes it.
type DatabaseLeftover struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
}

// Dump is one dump of a stack's database.
type Dump struct {
	ID      string `json:"id"`
	StackID string `json:"-"`
	Engine  string `json:"-"`
	// Machine is the one its file is on, in Slug's folder.
	Machine string `json:"machine"`
	Slug    string `json:"-"`
	File    string `json:"file"`
	Object  string `json:"-"`
	// InBucket is that the instance's backup bucket has it too; BucketError is why it has not.
	InBucket    bool       `json:"in_bucket"`
	BucketError string     `json:"bucket_error,omitempty"`
	Origin      DumpOrigin `json:"origin"`
	Status      DumpStatus `json:"status"`
	Error       string     `json:"error,omitempty"`
	// Says is the database's own errors, for whoever may read the stack's logs.
	Says      []string   `json:"says,omitempty"`
	SizeBytes int64      `json:"size_bytes"`
	DataBytes int64      `json:"-"`
	SHA256    string     `json:"sha256,omitempty"`
	Tables    int        `json:"tables"`
	StartedBy string     `json:"started_by,omitempty"`
	StartedAt time.Time  `json:"started_at"`
	EndedAt   *time.Time `json:"ended_at,omitempty"`
	ExpiresAt *time.Time `json:"-"`
	// copying is that the bucket has still to say whether it took it.
	copying bool
	// unheard is that its runner never said how it ended, and metDeploy that a deploy of the stack ran beside it.
	unheard, metDeploy bool
}

// DatabaseRestore is one restore of a stack's database.
type DatabaseRestore struct {
	ID      string    `json:"id"`
	StackID string    `json:"-"`
	DumpID  string    `json:"dump_id"`
	DumpAt  time.Time `json:"dump_at"`
	// BeforeDumpID is the dump made of the data it replaced.
	BeforeDumpID string     `json:"before_dump_id,omitempty"`
	Step         string     `json:"step"`
	Status       DumpStatus `json:"status"`
	Error        string     `json:"error,omitempty"`
	Says         []string   `json:"says,omitempty"`
	StartedBy    string     `json:"started_by,omitempty"`
	StartedAt    time.Time  `json:"started_at"`
	EndedAt      *time.Time `json:"ended_at,omitempty"`
}

// StackDatabase is what a database stack's Backups tab shows.
type StackDatabase struct {
	Engine string `json:"engine"`
	Title  string `json:"title"`
	// Name is the database that is backed up, empty when a secrets manager holds it or the caller may not change the stack.
	Name    string `json:"name"`
	Service string `json:"service"`
	// Machine is where its container runs, and Folder where on it the dumps are.
	Machine string `json:"machine"`
	Folder  string `json:"folder"`
	DatabaseSettings
	// Bucket is that the instance has a backup bucket, which each dump is copied to.
	Bucket bool `json:"bucket"`
	// Busy says what is going on now: "backup", "restore" or nothing.
	Busy  string           `json:"busy,omitempty"`
	Dumps []*Dump          `json:"dumps"`
	Last  *DatabaseRestore `json:"last_restore,omitempty"`
	// UsedBy is set for an agent alone; a page asks for it as it offers a restore.
	UsedBy []DatabaseUser `json:"used_by,omitempty"`
}

// DatabaseChange changes a database's backup setting; a nil field keeps its value.
type DatabaseChange struct {
	Enabled *bool `json:"enabled,omitempty"`
	Keep    *int  `json:"keep,omitempty"`
}

// DatabaseRepo is the persistence contract for database backups; each write carries its events in the same transaction.
type DatabaseRepo interface {
	// Settings is nil for a stack that has none yet.
	Settings(ctx context.Context, stackID string) (*DatabaseSettings, error)
	// ChangeSettings stores what change left of the stack's settings, or of fresh when it has none, with the dump and events
	// it returns; an error of change stores nothing.
	ChangeSettings(ctx context.Context, fresh DatabaseSettings, change func(*DatabaseSettings) (*Dump, []eventbus.OutboxEvent, error)) error
	Due(ctx context.Context, now time.Time) ([]*DatabaseSettings, error)
	NextDue(ctx context.Context, now time.Time) (time.Time, bool, error)
	// Untidy are the stacks whose database may have left something on its machine.
	Untidy(ctx context.Context) ([]*DatabaseSettings, error)
	// SaveDump stores how d stands and what change left of its stack's settings; a deleted stack's are gone and not asked.
	SaveDump(ctx context.Context, d *Dump, change func(*DatabaseSettings) []eventbus.OutboxEvent) error
	GetDump(ctx context.Context, id string) (*Dump, error)
	// ListDumps is newest first by when they were stored, whatever the clock said.
	ListDumps(ctx context.Context, stackID string, limit int) ([]*Dump, error)
	RunningDumps(ctx context.Context) ([]*Dump, error)
	DeleteDump(ctx context.Context, id string) error
	// ExpiredDumps gives the dumps of stacks deleted since until orphansUntil, and returns those whose time is over.
	ExpiredDumps(ctx context.Context, now, orphansUntil time.Time) ([]*Dump, error)
	// StartRestore also marks the stack's database untidy, until a look finds nothing left.
	StartRestore(ctx context.Context, r *DatabaseRestore, keep int, evts ...eventbus.OutboxEvent) error
	SaveRestore(ctx context.Context, r *DatabaseRestore, evts ...eventbus.OutboxEvent) error
	// LastRestore is nil when the stack never had one.
	LastRestore(ctx context.Context, stackID string) (*DatabaseRestore, error)
	RunningRestores(ctx context.Context) ([]*DatabaseRestore, error)
}

// DatabaseWork is one step a machine's runner does on a stack's database: a script in its container, or a file.
type DatabaseWork struct {
	Machine, Slug, Container, Script string
	Timeout                          time.Duration
	// Do is save, load, run or drop.
	Do, File, Marker, SHA256 string
}

// The steps a DatabaseWork names, as the runner knows them.
const (
	workSave = "save"
	workLoad = "load"
	workRun  = "run"
	workDrop = "drop"
)

// DatabaseAnswer is how a step ended: Error says why it did not.
type DatabaseAnswer struct {
	Error    string
	ExitCode int
	Size     int64
	SHA256   string
	Tables   int
	// Data is how large the database was, and Prints what a run's script printed.
	Data   int64
	Prints []string
	Says   []string
	// NeverStarted is the runner's word that nothing was run.
	NeverStarted bool
}

// ErrDatabaseWorkUnknown is a step whose runner went away before it answered, so it may have been done.
var ErrDatabaseWorkUnknown = fmt.Errorf("%w: the machine's runner disconnected before it answered", apperrs.ErrConflict)

// DatabaseRunner is the runner seam that works on a database where it runs.
type DatabaseRunner interface {
	Online(machine string) bool
	Work(ctx context.Context, w DatabaseWork) (DatabaseAnswer, error)
	// Open reads a dump's file from machine, and Put writes one there, whole or not at all.
	Open(ctx context.Context, machine, slug, file string) (io.ReadCloser, int64, error)
	Put(ctx context.Context, machine, slug, file, sum string, size int64, r io.Reader) error
}

// DumpBucket is the instance's backup bucket, as far as a database's dumps go (ADR 0229).
type DumpBucket interface {
	// HasBucket reports whether the instance has one saved.
	HasBucket(ctx context.Context) (bool, error)
	// PutDump stores r as a new object and returns its name; an object whose bytes do not add up to sum is never made.
	PutDump(ctx context.Context, file, sum string, size int64, r io.Reader) (object string, err error)
	OpenDump(ctx context.Context, object string) (io.ReadCloser, int64, error)
	DeleteDump(ctx context.Context, object string) error
}

//go:embed databases/*.sh
var databaseScripts embed.FS

// databaseEngine is what one kind of database needs: the variables its template keeps, and its scripts.
type databaseEngine struct {
	id, title, scheme string
	port              int
	user, pass, name  string
	// marker starts the line its dump tool ends every whole dump with.
	marker string
}

// databaseEngines are the templates whose database is backed up, by the template's id.
var databaseEngines = map[string]databaseEngine{
	"postgres": {id: "postgres", title: "PostgreSQL", scheme: "postgresql", port: 5432, user: "POSTGRES_USER", pass: "POSTGRES_PASSWORD", name: "POSTGRES_DB", marker: "-- PostgreSQL database dump complete"},
	"mariadb":  {id: "mariadb", title: "MariaDB", scheme: "mysql", port: 3306, user: "MARIADB_USER", pass: "MARIADB_PASSWORD", name: "MARIADB_DATABASE", marker: "-- Dump completed"},
}

// What the scripts exit with to say something of their own; what runs them can end with 1 or 137 by itself.
const (
	// swapUndone is a swap that left, or put back, the data from before, whole.
	swapUndone = 10
	// noSuchDatabase is a dump of a database that is gone, and noRoom a load its disk cannot hold.
	noSuchDatabase = 66
	noRoom         = 67
)

// setAside is what asideName makes: each restore's own, so no later one finds it taken.
var setAside = regexp.MustCompile(`^nexul_replaced_[0-9a-z]{8}$`)

// script is one of the engine's scripts after the lines they share.
func (e databaseEngine) script(name string) (string, error) {
	shared, err := databaseScripts.ReadFile("databases/" + e.id + ".sh")
	if err != nil {
		return "", fmt.Errorf("read the %s script: %w", e.id, err)
	}
	own, err := databaseScripts.ReadFile("databases/" + e.id + "-" + name + ".sh")
	if err != nil {
		return "", fmt.Errorf("read the %s %s script: %w", e.id, name, err)
	}
	return string(shared) + string(own), nil
}

// nextNight is the first nightly time after now for the stack, spread so that one machine's databases do not all start at once.
func nextNight(stackID string, now time.Time) time.Time {
	h := fnv.New32a()
	_, _ = h.Write([]byte(stackID))
	now = now.UTC()
	at := time.Date(now.Year(), now.Month(), now.Day(), nightHour, int(h.Sum32()%60), 0, 0, time.UTC)
	if at.After(now) {
		return at
	}
	return at.AddDate(0, 0, 1)
}

// asideName is the name a swap gives the database it replaces, after the dump just made of it.
func asideName(id string) string { return "nexul_replaced_" + id[len(id)-8:] }

// mayNeed is that a restore which broke off left the database this dump was made of, or that nobody has looked yet.
func (d DatabaseSettings) mayNeed(dump *Dump) bool {
	return d.Untidy || slices.ContainsFunc(d.Leftovers, func(l DatabaseLeftover) bool { return l.Name == asideName(dump.ID) })
}

// pastKeep are the dumps retention removes from dumps, newest first: past keep of the nightly ones and of those made by hand,
// each counted alone so that neither pushes the other out, past restoreDumpsKept of those made before a restore, and failed
// ones past failedDumpsKept. The newest good one of each kind always stays, and so does the newest
// one the bucket has: while copying there fails, the ones after it are all on one disk. The dump made before a restore that
// broke off stays as long as the database it set aside does, however many restores are tried after it.
func pastKeep(dumps []*Dump, d DatabaseSettings) []*Dump {
	keep := d.Keep
	inBucket := slices.IndexFunc(dumps, func(d *Dump) bool { return d.Object != "" })
	limits := map[string]int{string(DumpScheduled): max(keep, 1), string(DumpManual): max(keep, 1), string(DumpBeforeRestore): restoreDumpsKept, "failed": failedDumpsKept}
	return slices.DeleteFunc(slices.Clone(dumps), func(dump *Dump) bool {
		kind := string(dump.Origin)
		if dump.Status == DumpFailed {
			kind = "failed"
		}
		if dump.Status == DumpRunning || (dump.Origin == DumpBeforeRestore && dump.Status == DumpSucceeded && d.mayNeed(dump)) {
			return true
		}
		limits[kind]--
		return limits[kind] >= 0 || (inBucket >= 0 && dump == dumps[inBucket])
	})
}
