package deploy

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/secretref"
)

// databaseWiring is what backing databases up needs, and what of it is going on.
type databaseWiring struct {
	repo   DatabaseRepo
	runner DatabaseRunner
	bucket DumpBucket
	wake   chan struct{}
	// base is the server's life, which a dump or a restore a request starts goes on under.
	base context.Context //nolint:containedctx // the work a request starts goes on after its answer
	work sync.WaitGroup

	mu sync.Mutex
	// busy is the one dump or restore going on for a stack.
	busy map[string]string
	// tries is how often a stack's database was looked at in vain, and when it is worth another look.
	tries map[string]tidyTry
}

type tidyTry struct {
	times int
	next  time.Time
}

// What a stack's database is busy with.
const (
	busyBackup  = "backup"
	busyRestore = "restore"
	busyTidy    = "clean-up"
)

// SetDatabases wires database backups, whose work ends with ctx; unset, no stack has any.
func (s *Service) SetDatabases(ctx context.Context, repo DatabaseRepo, runner DatabaseRunner, bucket DumpBucket) {
	s.databases = &databaseWiring{repo: repo, runner: runner, bucket: bucket, wake: make(chan struct{}, 1), base: ctx, busy: map[string]string{}, tries: map[string]tidyTry{}}
}

// WakeDatabases wakes the nightly loop: a setting changed, or a runner connected that a due backup waits for.
func (s *Service) WakeDatabases() {
	if s.databases == nil {
		return
	}
	select {
	case s.databases.wake <- struct{}{}:
	default:
	}
}

// take marks the stack's database busy with what, refusing while something else is going on.
func (w *databaseWiring) take(stackID, what string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if now := w.busy[stackID]; now != "" {
		return fmt.Errorf("%w: a %s of this database is already going on; wait for it to end", apperrs.ErrConflict, now)
	}
	w.busy[stackID] = what
	return nil
}

func (w *databaseWiring) release(stackID string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.busy, stackID)
}

// nextTry is how long until the stack's database is worth another look, 0 for now.
func (w *databaseWiring) nextTry(stackID string, now time.Time) time.Duration {
	w.mu.Lock()
	defer w.mu.Unlock()
	return max(w.tries[stackID].next.Sub(now), 0)
}

// tried counts a look that is starting, and returns how long the next one waits should it fail: a minute, then twice as long
// each time up to an hour, since a container somebody stopped may stay stopped.
func (w *databaseWiring) tried(stackID string, now time.Time) time.Duration {
	w.mu.Lock()
	defer w.mu.Unlock()
	t := w.tries[stackID]
	pause := min(time.Minute<<min(t.times, 6), time.Hour)
	w.tries[stackID] = tidyTry{times: t.times + 1, next: now.Add(pause)}
	return pause
}

// tryAfresh forgets the looks that failed, and reports whether any did: one worked, or the container runs again.
func (w *databaseWiring) tryAfresh(stackID string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	_, failed := w.tries[stackID]
	delete(w.tries, stackID)
	return failed
}

func (w *databaseWiring) busyWith(stackID string) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.busy[stackID]
}

// requireNoRestore refuses a deploy while the stack's database is being restored: it would replace the container under it.
func (s *Service) requireNoRestore(stack *Stack) error {
	if s.databases != nil && s.databases.busyWith(stack.ID) == busyRestore {
		return fmt.Errorf("%w: the database of %s is being restored; deploy once that has ended", apperrs.ErrConflict, stack.Name)
	}
	return nil
}

var errNoDatabase = fmt.Errorf("%w: only a stack made from the PostgreSQL or MariaDB template has database backups and a connection string", apperrs.ErrInvalid)

// databaseOf is the engine and settings of a stack's database; the settings are the defaults when it has none stored.
func (s *Service) databaseOf(ctx context.Context, stack *Stack) (databaseEngine, DatabaseSettings, error) {
	if s.databases == nil {
		return databaseEngine{}, DatabaseSettings{}, errNoDatabase
	}
	kept, err := s.databases.repo.Settings(ctx, stack.ID)
	if err != nil {
		return databaseEngine{}, DatabaseSettings{}, err
	}
	engine, ok := databaseEngines[stack.Template]
	if kept != nil {
		engine, ok = databaseEngines[kept.Engine]
	}
	if !ok {
		return databaseEngine{}, DatabaseSettings{}, errNoDatabase
	}
	if kept != nil {
		return engine, *kept, nil
	}
	return engine, DatabaseSettings{StackID: stack.ID, Engine: engine.id, Service: engine.id, Keep: DefaultDumpsKept}, nil
}

// runsOn is the machine the stack's containers are on: one that was moved and has not deployed yet is still on the old one.
func (s *Service) runsOn(ctx context.Context, stack *Stack) (string, error) {
	moved, err := s.movedFrom(ctx, stack)
	return cmp.Or(moved, stack.Machine), err
}

// Database is a database stack's backups. What the database itself said takes the right to read the stack's logs.
func (s *Service) Database(ctx context.Context, stackID string) (*StackDatabase, error) {
	stack, err := s.loadStack(ctx, stackID, permissions.StacksRead)
	if err != nil {
		return nil, fmt.Errorf("get stack %s: %w", stackID, err)
	}
	engine, settings, err := s.databaseOf(ctx, stack)
	if err != nil {
		return nil, err
	}
	out := &StackDatabase{
		Engine: engine.id, Title: engine.title, Service: settings.Service, DatabaseSettings: settings, Busy: s.databases.busyWith(stack.ID),
		Folder: path.Join("stacks", stack.Slug, "dumps"),
	}
	// The name is a variable's value, so it is empty for whoever is sent the stack's variables empty.
	shown, err := s.readableBy(ctx, stack)
	if err != nil {
		return nil, err
	}
	if name := cmp.Or(shown.Env[engine.name], shown.Env[engine.user]); !isReference(name) {
		out.Name = name
	}
	if out.Machine, err = s.runsOn(ctx, stack); err != nil {
		return nil, err
	}
	if out.Bucket, err = s.databases.bucket.HasBucket(ctx); err != nil {
		return nil, err
	}
	if out.Dumps, err = s.databases.repo.ListDumps(ctx, stack.ID, dumpsListed); err != nil {
		return nil, err
	}
	if out.Last, err = s.databases.repo.LastRestore(ctx, stack.ID); err != nil {
		return nil, err
	}
	logs := s.requireStack(ctx, stack, permissions.StacksLogs)
	if logs != nil && !permissions.Refused(logs) {
		return nil, logs
	}
	for _, d := range out.Dumps {
		d.InBucket = d.Object != ""
		if logs != nil {
			d.Says = nil
		}
	}
	if out.Last != nil && logs != nil {
		out.Last.Says = nil
	}
	return out, nil
}

func isReference(value string) bool {
	kind, _ := secretref.Parse(value)
	return kind != secretref.Literal
}

// databaseStack is the stack a caller may back up and restore: a dump runs a command in its container, as a job does, so it
// takes the same rights (ADR 0361).
func (s *Service) databaseStack(ctx context.Context, stackID string) (*Stack, databaseEngine, DatabaseSettings, error) {
	stack, err := s.loadStack(ctx, stackID, permissions.StacksWrite)
	if err == nil {
		err = s.requireStack(ctx, stack, permissions.DeploysWrite)
	}
	if err == nil {
		err = s.requireDeployTo(ctx, stack)
	}
	if err == nil {
		err = s.requireWhereItRuns(ctx, stack)
	}
	if err != nil {
		return nil, databaseEngine{}, DatabaseSettings{}, fmt.Errorf("the database of %s: %w", stackID, err)
	}
	engine, settings, err := s.databaseOf(ctx, stack)
	return stack, engine, settings, err
}

// requireWhereItRuns takes Deploy to on the machine a moved stack is still on: naming another machine for it, which asks only
// about that one, must not open the database on the first.
func (s *Service) requireWhereItRuns(ctx context.Context, stack *Stack) error {
	moved, err := s.movedFrom(ctx, stack)
	if err != nil || moved == "" {
		return err
	}
	if s.gate == nil {
		return permissions.Ungated(ctx)
	}
	// Asked of a stack outside every project too: requireStack only looked at the machine such a one names.
	return s.gate.RequireMachineOfStack(ctx, moved, permissions.MachinesDeploy)
}

// errFewerOnOwnDevice keeps what loses backups a person's own decision: a night without one, or a smaller number, which
// removes the older ones.
var errFewerOnOwnDevice = fmt.Errorf("%w: switch backups off, or keep fewer, in the web app, signed in as yourself; a token, an agent's sign-in or viewing as someone can't", apperrs.ErrForbidden)

// ChangeDatabase saves a database's backup setting.
func (s *Service) ChangeDatabase(ctx context.Context, stackID string, in DatabaseChange) (*StackDatabase, error) {
	stack, _, fresh, err := s.databaseStack(ctx, stackID)
	if err != nil {
		return nil, err
	}
	if in.Keep != nil && (*in.Keep < 1 || *in.Keep > MaxDumpsKept) {
		return nil, fmt.Errorf("%w: keep is how many backups stay, from 1 to %d", apperrs.ErrInvalid, MaxDumpsKept)
	}
	evt, err := s.databaseChanged(ctx, stack)
	if err != nil {
		return nil, err
	}
	actor, known := identity.ActorFromCtx(ctx)
	err = s.databases.repo.ChangeSettings(ctx, fresh, func(d *DatabaseSettings) (*Dump, []eventbus.OutboxEvent, error) {
		if in.fewerThan(d) && known && !actor.OnOwnDevice() {
			return nil, nil, errFewerOnOwnDevice
		}
		d.change(in, s.now().UTC())
		return nil, []eventbus.OutboxEvent{evt}, nil
	})
	if err != nil {
		return nil, err
	}
	s.WakeDatabases()
	return s.Database(ctx, stack.ID)
}

// fewerThan is that the change ends in fewer backups than d's.
func (in DatabaseChange) fewerThan(d *DatabaseSettings) bool {
	return (in.Enabled != nil && !*in.Enabled && d.Enabled) || (in.Keep != nil && *in.Keep < d.Keep)
}

func (d *DatabaseSettings) change(in DatabaseChange, now time.Time) {
	set(&d.Keep, in.Keep)
	if in.Enabled != nil && *in.Enabled != d.Enabled {
		d.Enabled, d.NextRunAt, d.MissedRunAt = *in.Enabled, nil, nil
	}
	if d.Enabled && d.NextRunAt == nil {
		next := nextNight(d.StackID, now)
		d.NextRunAt = &next
	}
	d.UpdatedAt = now
}

// BackUpDatabase starts a dump now and returns its running row.
func (s *Service) BackUpDatabase(ctx context.Context, stackID string) (*Dump, error) {
	stack, engine, fresh, err := s.databaseStack(ctx, stackID)
	if err != nil {
		return nil, err
	}
	machine, err := s.runsOn(ctx, stack)
	if err != nil {
		return nil, err
	}
	if !s.databases.runner.Online(machine) {
		return nil, fmt.Errorf("%w: no runner on %s is connected", apperrs.ErrConflict, machine)
	}
	if err := s.databases.take(stack.ID, busyBackup); err != nil {
		return nil, err
	}
	job := &databaseJob{s: s, stack: stack, engine: engine, machine: machine}
	dump, err := job.record(ctx, fresh, DumpManual, identity.ActorID(ctx), nil)
	if err != nil {
		s.databases.release(stack.ID)
		return nil, err
	}
	answer := *dump
	s.onDatabase(stack.ID, "database backup", func(ctx context.Context) { job.backUp(ctx, dump) })
	return &answer, nil
}

// onDatabase runs work past the request, as the server's own, and frees the stack's database, which the caller took, after it.
func (s *Service) onDatabase(stackID, name string, work func(context.Context)) {
	w := s.databases
	w.work.Go(func() {
		defer logging.Recover(logging.FromCtx(w.base), name)
		defer w.release(stackID)
		work(w.base)
	})
}

func (s *Service) databaseChanged(ctx context.Context, stack *Stack) (eventbus.OutboxEvent, error) {
	place, err := s.checkPlace(ctx, stack)
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicDatabaseChanged, Payload: DatabaseChangedEvent(place)}, err
}

// dumpFileName is a file name of the stack's own that says when it was made.
func dumpFileName(slug, id string, at time.Time) string {
	if len(slug) > 40 {
		slug = strings.TrimRight(slug[:40], "-")
	}
	return fmt.Sprintf("%s-%s-%s.sql.gz", slug, at.UTC().Format("20060102t150405"), id[len(id)-8:])
}

// removeDump takes a dump off its machine and out of the bucket, then drops its row; the row stays while either cannot be.
func (s *Service) removeDump(ctx context.Context, d *Dump) error {
	w := s.databases
	known, err := s.machineKnown(ctx, d.Machine)
	if err != nil {
		return err
	}
	// A machine that is gone took its files along.
	if known {
		if err := s.dropFile(ctx, d.Machine, d.Slug, d.File); err != nil {
			return err
		}
	}
	if d.Object != "" {
		has, err := w.bucket.HasBucket(ctx)
		if err != nil {
			return err
		}
		// With no bucket saved there is nothing left to delete it with.
		if has {
			if err := w.bucket.DeleteDump(ctx, d.Object); err != nil {
				return fmt.Errorf("delete %s from the bucket: %w", d.Object, err)
			}
		}
	}
	return w.repo.DeleteDump(ctx, d.ID)
}

func (s *Service) dropFile(ctx context.Context, machine, slug, file string) error {
	answer, err := s.databases.runner.Work(ctx, DatabaseWork{Machine: machine, Slug: slug, Do: workDrop, File: file, Timeout: dropLimit})
	if err == nil && answer.Error != "" {
		err = errors.New(answer.Error)
	}
	if err != nil {
		return fmt.Errorf("remove %s from %s: %w", file, machine, err)
	}
	return nil
}

func (s *Service) machineKnown(ctx context.Context, name string) (bool, error) {
	if s.machines == nil {
		return true, nil
	}
	all, err := s.machines.Machines(ctx)
	if err != nil {
		return false, fmt.Errorf("list machines: %w", err)
	}
	return slices.ContainsFunc(all, func(m MachineRef) bool { return m.Name == name }), nil
}
