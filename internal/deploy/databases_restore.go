package deploy

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/logging"
)

var errRestoreOnOwnDevice = fmt.Errorf("%w: restore a database in the web app, signed in as yourself; a token, an agent's sign-in or viewing as someone can't", apperrs.ErrForbidden)

// RestoreDatabase replaces what a stack's database holds with a dump, once confirm repeats the stack's name. It returns as it
// starts. The dump is loaded into a database beside the real one, what is there now is dumped, and only then are the two
// swapped, so whatever fails before that leaves the app on the data it had.
func (s *Service) RestoreDatabase(own identity.OwnDevice, stackID, dumpID, confirm string) (*DatabaseRestore, error) {
	ctx := own.Context()
	stack, engine, _, err := s.databaseStack(ctx, stackID)
	if err != nil {
		return nil, err
	}
	dump, err := s.databases.repo.GetDump(ctx, dumpID)
	if err != nil {
		return nil, err
	}
	if dump.StackID != stack.ID {
		return nil, fmt.Errorf("%w: backup %s", apperrs.ErrNotFound, dumpID)
	}
	if dump.Status != DumpSucceeded {
		return nil, fmt.Errorf("%w: only a backup that ended well can be restored", apperrs.ErrInvalid)
	}
	if strings.TrimSpace(confirm) != stack.Name {
		return nil, fmt.Errorf("%w: a restore replaces everything in the database, so confirm must repeat the stack's name, %s", apperrs.ErrInvalid, stack.Name)
	}
	if err := s.databases.take(stack.ID, busyRestore); err != nil {
		return nil, err
	}
	restore, job, err := s.startRestore(ctx, stack, engine, dump)
	if err != nil {
		s.databases.release(stack.ID)
		return nil, err
	}
	answer := *restore
	s.onDatabase(stack.ID, "database restore", func(ctx context.Context) { job.restore(ctx, dump, restore) })
	return &answer, nil
}

func (s *Service) startRestore(ctx context.Context, stack *Stack, engine databaseEngine, dump *Dump) (*DatabaseRestore, *databaseJob, error) {
	if err := s.requireNoDeploy(ctx, stack); err != nil {
		return nil, nil, err
	}
	machine, err := s.runsOn(ctx, stack)
	if err != nil {
		return nil, nil, err
	}
	if !s.databases.runner.Online(machine) {
		return nil, nil, fmt.Errorf("%w: no runner on %s is connected", apperrs.ErrConflict, machine)
	}
	evt, err := s.databaseChanged(ctx, stack)
	if err != nil {
		return nil, nil, err
	}
	r := &DatabaseRestore{
		ID: ids.New(), StackID: stack.ID, DumpID: dump.ID, DumpAt: dump.StartedAt, Step: restoreFetching, Status: DumpRunning,
		StartedBy: identity.ActorID(ctx), StartedAt: s.now().UTC(),
	}
	if err := s.databases.repo.StartRestore(ctx, r, restoresKept, evt); err != nil {
		return nil, nil, err
	}
	return r, &databaseJob{s: s, stack: stack, engine: engine, machine: machine}, nil
}

func (s *Service) requireNoDeploy(ctx context.Context, stack *Stack) error {
	active, err := s.repo.HasActive(ctx, stack.ID)
	if err == nil && active {
		err = fmt.Errorf("%w: %s is being deployed; restore once that has ended", apperrs.ErrConflict, stack.Name)
	}
	return err
}

// restore runs a started restore to its end.
func (j *databaseJob) restore(ctx context.Context, dump *Dump, r *DatabaseRestore) {
	err := j.restoreSteps(ctx, dump, r)
	why := ""
	if err != nil {
		why = saidPlainly(err)
	}
	if errors.Is(err, ErrDatabaseWorkUnknown) {
		why = j.s.lostRestore(ctx, r, "the machine's runner disconnected")
	}
	if err := j.s.endRestore(ctx, r, why); err != nil {
		logging.FromCtx(ctx).Warn("how a restore ended could not be stored", "restore_id", r.ID, "error", err)
	}
	// The container may still be starting, or the runner away or still at it; the nightly loop, woken here, tries until it has looked.
	if err := j.tidy(ctx); err != nil {
		defer j.s.WakeDatabases()
		logging.FromCtx(ctx).Warn("what a restore left could not be looked for yet", "stack_id", j.stack.ID, "error", err)
	}
	if j.before != nil {
		j.copyOut(ctx, j.before)
	}
	if err := j.prune(ctx); err != nil {
		logging.FromCtx(ctx).Warn("old database dumps could not all be removed", "stack_id", j.stack.ID, "error", err)
	}
}

// lostRestore says what is left of a restore nobody heard the end of, or whose swap broke off.
func (s *Service) lostRestore(ctx context.Context, r *DatabaseRestore, why string) string {
	if r.Step != restoreSwapping {
		return why + " while it ran; nothing in the database was changed"
	}
	why += " during the last step, so the database may hold the restored data, the data from before, or some of each: look at it"
	if r.BeforeDumpID == "" {
		return why + ". There was no data before the restore to back up"
	}
	// A server that stops cuts ctx short, and the person needs the backup's time all the same.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), databaseSave)
	defer cancel()
	when := ""
	if before, err := s.databases.repo.GetDump(ctx, r.BeforeDumpID); err == nil {
		when = ", on " + before.StartedAt.UTC().Format("2 January 2006 at 15:04 UTC") + ","
	}
	return why + ", and restore the backup made just before" + when + " if it is not what you expect"
}

func (j *databaseJob) restoreSteps(ctx context.Context, dump *Dump, r *DatabaseRestore) error {
	if err := j.load(ctx, dump, r); err != nil {
		return err
	}
	if err := j.step(ctx, r, restoreSaving); err != nil {
		return err
	}
	if err := j.saveBefore(ctx, r); err != nil {
		return err
	}
	// The deploy may have been asked for while the dump was loading; it would replace the container half way.
	if err := j.s.requireNoDeploy(ctx, j.stack); err != nil {
		return fmt.Errorf("%w; nothing in the database was changed", err)
	}
	if err := j.step(ctx, r, restoreSwapping); err != nil {
		return err
	}
	answer, err := j.work(ctx, DatabaseWork{Do: workRun, Timeout: swapLimit}, "swap", "aside="+asideName(cmp.Or(r.BeforeDumpID, r.ID)))
	r.Says = answer.Says
	if errors.Is(err, ErrDatabaseWorkUnknown) {
		return err
	}
	if err != nil {
		return fmt.Errorf("%w; nothing in the database was changed", err)
	}
	if answer.Error == "" {
		return nil
	}
	// Only the script's own word, or its never having run, says the data is untouched: a stopped container or a time that ran
	// out ends it at any point.
	if answer.NeverStarted || answer.ExitCode == swapUndone {
		return errors.New("the backup could not be put in place, so the data from before the restore is still there")
	}
	return errors.New(j.s.lostRestore(ctx, r, "it broke off"))
}

// tidy removes what a load that was cut off left of its copy, the file brought over for it and those of failed dumps, and lists
// the databases a broken swap set aside, for a person to remove.
func (j *databaseJob) tidy(ctx context.Context) error {
	answer, err := j.work(ctx, DatabaseWork{Do: workRun, Timeout: tidyLimit}, "tidy")
	if err == nil && answer.Error != "" {
		err = errors.New(answer.Error)
	}
	if err != nil {
		return err
	}
	var left []DatabaseLeftover
	for _, line := range answer.Prints {
		name, size, _ := strings.Cut(strings.TrimSpace(line), " ")
		bytes, err := strconv.ParseInt(size, 10, 64)
		if err != nil || !setAside.MatchString(name) {
			continue
		}
		left = append(left, DatabaseLeftover{Name: name, Bytes: bytes})
	}
	if err := j.dropLeftFiles(ctx); err != nil {
		return err
	}
	evt, err := j.s.databaseChanged(ctx, j.stack)
	if err != nil {
		return err
	}
	_, settings, err := j.s.databaseOf(ctx, j.stack)
	if err != nil {
		return err
	}
	j.s.databases.tryAfresh(j.stack.ID)
	return j.s.databases.repo.ChangeSettings(ctx, settings, func(d *DatabaseSettings) (*Dump, []eventbus.OutboxEvent, error) {
		d.Untidy, d.Leftovers = false, left
		return nil, []eventbus.OutboxEvent{evt}, nil
	})
}

// tidyDatabases starts tidying each database that may have something left on its machine, once the runner there is back; later
// is how long until one that was busy, or still is untidy, is tried again.
func (s *Service) tidyDatabases(ctx context.Context) (later time.Duration, err error) {
	untidy, err := s.databases.repo.Untidy(ctx)
	if err != nil {
		return 0, err
	}
	var errs []error
	for _, d := range untidy {
		job, err := s.jobFor(ctx, d.StackID)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !s.databases.runner.Online(job.machine) {
			continue
		}
		pause := s.databases.nextTry(d.StackID, s.now())
		if pause == 0 && s.databases.take(d.StackID, busyTidy) == nil {
			pause = s.databases.tried(d.StackID, s.now())
			s.onDatabase(d.StackID, "database clean-up", func(ctx context.Context) {
				if err := job.tidy(ctx); err != nil {
					logging.FromCtx(ctx).Warn("what was left of a database's work could not be looked for yet", "stack_id", job.stack.ID, "error", err)
				}
			})
		}
		if pause == 0 {
			pause = time.Minute
		}
		if later == 0 || pause < later {
			later = pause
		}
	}
	return later, errors.Join(errs...)
}

func (s *Service) jobFor(ctx context.Context, stackID string) (*databaseJob, error) {
	stack, err := s.stacks.GetByID(ctx, stackID)
	if err != nil {
		return nil, fmt.Errorf("get stack %s: %w", stackID, err)
	}
	engine, _, err := s.databaseOf(ctx, stack)
	if err != nil {
		return nil, err
	}
	machine, err := s.runsOn(ctx, stack)
	return &databaseJob{s: s, stack: stack, engine: engine, machine: machine}, err
}

var errForgetOnOwnDevice = fmt.Errorf("%w: remove what a restore left in the web app, signed in as yourself; a token, an agent's sign-in or viewing as someone can't", apperrs.ErrForbidden)

// RemoveDatabaseLeftover removes a database a restore that broke off had set aside: it may be the only whole copy of what was
// there, so nothing but a person does.
func (s *Service) RemoveDatabaseLeftover(own identity.OwnDevice, stackID, name string) (*StackDatabase, error) {
	ctx := own.Context()
	stack, engine, settings, err := s.databaseStack(ctx, stackID)
	if err != nil {
		return nil, err
	}
	if !setAside.MatchString(name) || !slices.ContainsFunc(settings.Leftovers, func(l DatabaseLeftover) bool { return l.Name == name }) {
		return nil, fmt.Errorf("%w: a leftover named %s", apperrs.ErrNotFound, name)
	}
	machine, err := s.runsOn(ctx, stack)
	if err != nil {
		return nil, err
	}
	if err := s.databases.take(stack.ID, busyTidy); err != nil {
		return nil, err
	}
	err = (&databaseJob{s: s, stack: stack, engine: engine, machine: machine}).forget(ctx, name)
	s.databases.release(stack.ID)
	if err != nil {
		return nil, err
	}
	return s.Database(ctx, stack.ID)
}

func (j *databaseJob) forget(ctx context.Context, name string) error {
	answer, err := j.work(ctx, DatabaseWork{Do: workRun, Timeout: tidyLimit}, "forget", "aside="+name)
	if err != nil {
		return err
	}
	if answer.Error != "" {
		return fmt.Errorf("%w: %s could not be removed: %s", apperrs.ErrConflict, name, answer.Error)
	}
	return j.tidy(ctx)
}

func (j *databaseJob) step(ctx context.Context, r *DatabaseRestore, step string) error {
	r.Step = step
	evt, err := j.s.databaseChanged(ctx, j.stack)
	if err != nil {
		return err
	}
	return j.s.databases.repo.SaveRestore(ctx, r, evt)
}

// load puts the dump into a database of its own on the machine the stack runs on: from its file there, else from the machine
// it was made on, else from the bucket.
func (j *databaseJob) load(ctx context.Context, dump *Dump, r *DatabaseRestore) error {
	file := dump.File
	if dump.Machine == j.machine {
		err := j.loadFile(ctx, dump, file, r)
		var damaged *badDumpFile
		if err == nil || dump.Object == "" || !errors.As(err, &damaged) {
			return err
		}
	}
	if err := j.step(ctx, r, restoreFetching); err != nil {
		return err
	}
	file = broughtOver(dump)
	// One left by a restore that broke off would be in the way: a runner writes over no dump.
	err := j.s.dropFile(ctx, j.machine, j.stack.Slug, file)
	if err == nil {
		err = j.fetch(ctx, dump, file)
	}
	if err != nil {
		return fmt.Errorf("the backup could not be brought to %s: %w; nothing in the database was changed", j.machine, err)
	}
	defer func() {
		if err := j.s.dropFile(ctx, j.machine, j.stack.Slug, file); err != nil {
			logging.FromCtx(ctx).Warn("a fetched dump could not be removed", "stack_id", j.stack.ID, "error", err)
		}
	}()
	return j.loadFile(ctx, dump, file, r)
}

// broughtOver is the file a dump from elsewhere has on the machine it is restored on, while that goes on.
func broughtOver(dump *Dump) string {
	return "restore-" + dump.File[max(0, len(dump.File)-80):]
}

// dropLeftFiles removes the files of failed dumps, and the one the last restore brought over, which stays when its runner went
// away before the end.
func (j *databaseJob) dropLeftFiles(ctx context.Context) error {
	dumps, err := j.s.databases.repo.ListDumps(ctx, j.stack.ID, dumpsListed)
	if err != nil {
		return err
	}
	for _, d := range dumps {
		if d.Status != DumpFailed || !j.s.databases.runner.Online(d.Machine) {
			continue
		}
		if err := j.s.dropFile(ctx, d.Machine, d.Slug, d.File); err != nil {
			return err
		}
	}
	last, err := j.s.databases.repo.LastRestore(ctx, j.stack.ID)
	if err != nil || last == nil {
		return err
	}
	dump, err := j.s.databases.repo.GetDump(ctx, last.DumpID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return j.s.dropFile(ctx, j.machine, j.stack.Slug, broughtOver(dump))
}

// dumpSource is a dump on its way, and how long it is.
type dumpSource struct {
	io.ReadCloser
	size int64
}

// badDumpFile is a dump whose file is gone or no longer what was saved, which another copy may make up for.
type badDumpFile struct{ why string }

func (b *badDumpFile) Error() string {
	return "the backup's file cannot be used: " + b.why + "; nothing in the database was changed"
}

func (j *databaseJob) loadFile(ctx context.Context, dump *Dump, file string, r *DatabaseRestore) error {
	if err := j.step(ctx, r, restoreLoading); err != nil {
		return err
	}
	need := (dump.DataBytes + dump.DataBytes/5 + loadMargin) >> 10
	answer, err := j.work(ctx, DatabaseWork{Do: workLoad, File: file, Marker: j.engine.marker, SHA256: dump.SHA256, Timeout: loadLimit}, "load", fmt.Sprintf("need=%d", need))
	r.Says = answer.Says
	if err != nil {
		return err
	}
	if answer.ExitCode == noRoom {
		return fmt.Errorf("the disk the database is on needs %d MB free to hold both, and has less; nothing in the database was changed", need>>10)
	}
	if answer.ExitCode != 0 {
		return errors.New("the database did not take the backup; nothing in it was changed")
	}
	if answer.Error != "" {
		return &badDumpFile{why: answer.Error}
	}
	return nil
}

func (j *databaseJob) fetch(ctx context.Context, dump *Dump, file string) error {
	ctx, cancel := context.WithTimeout(ctx, bucketLimit)
	defer cancel()
	w := j.s.databases
	open := func() (dumpSource, error) {
		if dump.Machine != j.machine && w.runner.Online(dump.Machine) {
			r, size, err := w.runner.Open(ctx, dump.Machine, dump.Slug, dump.File)
			if err == nil || dump.Object == "" {
				return dumpSource{r, size}, err
			}
		}
		if dump.Object == "" {
			return dumpSource{}, fmt.Errorf("it is only on %s, whose runner is not connected", dump.Machine)
		}
		r, size, err := w.bucket.OpenDump(ctx, dump.Object)
		if err != nil {
			return dumpSource{}, bucketSaid(ctx, j.stack.ID, err)
		}
		return dumpSource{r, size}, nil
	}
	from, err := open()
	if err != nil {
		return err
	}
	defer func() { _ = from.Close() }() //nolint:errcheck // it is over or it failed
	return w.runner.Put(ctx, j.machine, j.stack.Slug, file, dump.SHA256, from.size, from)
}

// saveBefore dumps what the restore is about to replace. A database that is gone or has no tables leaves nothing to save.
func (j *databaseJob) saveBefore(ctx context.Context, r *DatabaseRestore) error {
	_, settings, err := j.s.databaseOf(ctx, j.stack)
	if err != nil {
		return err
	}
	dump, err := j.record(ctx, settings, DumpBeforeRestore, r.StartedBy, nil)
	if err != nil {
		return err
	}
	nothing := j.make(ctx, dump)
	if nothing {
		return j.s.databases.repo.DeleteDump(ctx, dump.ID)
	}
	if dump.Status != DumpSucceeded {
		return fmt.Errorf("what is in the database now could not be backed up first (%s), so nothing in it was changed", dump.Error)
	}
	r.BeforeDumpID, j.before = dump.ID, dump
	return nil
}

// endRestore stores how a restore ended, failed when why says something, and tells the stack's people.
func (s *Service) endRestore(ctx context.Context, r *DatabaseRestore, why string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), databaseSave)
	defer cancel()
	now := s.now().UTC()
	r.Status, r.Error, r.EndedAt = DumpSucceeded, why, &now
	if why != "" {
		r.Status = DumpFailed
	}
	stack, err := s.stacks.GetByID(ctx, r.StackID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	place, err := s.checkPlace(ctx, stack)
	if err != nil {
		return err
	}
	return s.databases.repo.SaveRestore(ctx, r,
		eventbus.OutboxEvent{ID: ids.New(), Topic: TopicDatabaseChanged, Payload: DatabaseChangedEvent(place)},
		eventbus.OutboxEvent{ID: ids.New(), Topic: TopicDatabaseRestored, Payload: DatabaseRestoredEvent{
			WorkspaceID: place.WorkspaceID, ProjectID: place.ProjectID, StackID: stack.ID, StackName: stack.Name, RestoreID: r.ID,
			Succeeded: why == "", Error: why, BackupAt: r.DumpAt.UTC().Truncate(time.Second), StartedBy: r.StartedBy,
		}})
}
