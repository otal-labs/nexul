package deploy

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/wake"
)

// databaseJob is one dump or restore of a stack's database, on the machine its container is on.
type databaseJob struct {
	s       *Service
	stack   *Stack
	engine  databaseEngine
	machine string
	// before is the dump a restore made of what it was about to replace.
	before *Dump
}

// RunDatabaseBackups ends what a restart cut off, then makes each switched-on database's dump at its time of night, sleeping
// until the soonest or until a setting changes or a runner connects. It returns once the work going on has ended.
func (s *Service) RunDatabaseBackups(ctx context.Context, logger *slog.Logger) {
	if s.databases == nil {
		return
	}
	defer s.databases.work.Wait()
	if err := s.EndLostDatabaseWork(ctx); err != nil {
		logger.Warn("end the database work a restart cut off", "error", err)
	}
	var swept time.Time
	for {
		hourly := s.now().Sub(swept) >= jobIdle
		if hourly {
			if err := s.replanNights(ctx); err != nil {
				logger.Warn("plan the database backups again by the clock as it is", "error", err)
			}
		}
		wait, err := s.RunDueDatabases(ctx)
		if err == nil && hourly {
			err = s.SweepDatabaseDumps(ctx)
			swept = s.now()
		}
		if err != nil && ctx.Err() == nil {
			logger.Warn("run database backups", "error", err)
			wait = jobRetry
		}
		if !wake.Sleep(ctx, wait, s.databases.wake) {
			return
		}
	}
}

// replanNights is replanJobs for the nightly dumps.
func (s *Service) replanNights(ctx context.Context) error {
	now := s.now().UTC()
	all, err := s.databases.repo.Due(ctx, now.AddDate(1000, 0, 0))
	if err != nil {
		return err
	}
	var errs []error
	for _, d := range all {
		latest := nextNight(d.StackID, now.Add(jobLate))
		if !d.NextRunAt.After(latest) {
			continue
		}
		errs = append(errs, s.databases.repo.ChangeSettings(ctx, *d, func(d *DatabaseSettings) (*Dump, []eventbus.OutboxEvent, error) {
			if d.NextRunAt != nil && d.NextRunAt.After(latest) {
				d.tonightDone(now)
			}
			return nil, nil, nil
		}))
	}
	return errors.Join(errs...)
}

// EndLostDatabaseWork fails the dumps and restores a stopped server left running. A runner drops what it was at when its
// connection goes, save for the swap.
func (s *Service) EndLostDatabaseWork(ctx context.Context) error {
	dumps, err := s.databases.repo.RunningDumps(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, d := range dumps {
		d.Status, d.Error, d.unheard = DumpFailed, "the server restarted while it ran", true
		errs = append(errs, s.endDump(ctx, d))
	}
	restores, err := s.databases.repo.RunningRestores(ctx)
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	for _, r := range restores {
		errs = append(errs, s.endRestore(ctx, r, s.lostRestore(ctx, r, "the server restarted")))
	}
	return errors.Join(errs...)
}

// RunDueDatabases starts every dump due by now whose machine's runner is connected, and returns how long until the next one
// is due or a waiting one has waited too long; a runner that connects wakes the loop for those.
func (s *Service) RunDueDatabases(ctx context.Context) (time.Duration, error) {
	now := s.now().UTC()
	due, err := s.databases.repo.Due(ctx, now)
	if err != nil {
		return 0, err
	}
	wait := jobIdle
	var errs []error
	for _, d := range due {
		late, err := s.startDue(ctx, d, now)
		if err != nil {
			errs = append(errs, fmt.Errorf("the database of stack %s: %w", d.StackID, err))
		}
		if late > 0 {
			wait = min(wait, late)
		}
	}
	later, err := s.tidyDatabases(ctx)
	if later > 0 {
		wait = min(wait, later)
	}
	if err := errors.Join(append(errs, err)...); err != nil {
		return 0, err
	}
	next, ok, err := s.databases.repo.NextDue(ctx, now)
	if err != nil || !ok {
		return wait, err
	}
	return min(max(next.Sub(s.now()), 0), wait), nil
}

// startDue starts tonight's dump. One whose machine is away stays due and runs as its runner connects, however late: a
// machine that is off every night is still backed up. After dumpLate its people are told, once, and late is how long until then.
func (s *Service) startDue(ctx context.Context, due *DatabaseSettings, now time.Time) (late time.Duration, err error) {
	stack, err := s.stacks.GetByID(ctx, due.StackID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	engine, _, err := s.databaseOf(ctx, stack)
	if err != nil {
		return 0, err
	}
	machine, err := s.runsOn(ctx, stack)
	if err != nil {
		return 0, err
	}
	job := &databaseJob{s: s, stack: stack, engine: engine, machine: machine}
	if !s.databases.runner.Online(machine) {
		if left := due.NextRunAt.Add(dumpLate).Sub(now); left > 0 {
			return left, nil
		}
		return 0, job.missed(ctx, due)
	}
	// A deploy replaces the container a dump runs in, so one going on is waited for, though not all night.
	active, err := s.repo.HasActive(ctx, stack.ID)
	if err != nil {
		return 0, err
	}
	if active && now.Sub(*due.NextRunAt) < dumpLate {
		return time.Minute, nil
	}
	if s.databases.busyWith(stack.ID) == busyTidy {
		return time.Minute, nil
	}
	if err := s.databases.take(stack.ID, busyBackup); err != nil {
		// A dump or a restore still going on is newer than tonight's would have been, so this night is done.
		return 0, s.databases.repo.ChangeSettings(ctx, *due, func(d *DatabaseSettings) (*Dump, []eventbus.OutboxEvent, error) {
			d.tonightDone(now)
			return nil, nil, nil
		})
	}
	dump, err := job.record(ctx, *due, DumpScheduled, "", (*DatabaseSettings).tonightDone)
	if err != nil {
		s.databases.release(stack.ID)
		return 0, err
	}
	s.onDatabase(stack.ID, "database backup", func(ctx context.Context) { job.backUp(ctx, dump) })
	return 0, nil
}

func (d *DatabaseSettings) tonightDone(now time.Time) {
	if !d.Enabled {
		return
	}
	next := nextNight(d.StackID, now)
	d.NextRunAt, d.MissedRunAt = &next, nil
}

// missed records tonight's dump as failed, once however long the machine stays away, and leaves it due.
func (j *databaseJob) missed(ctx context.Context, due *DatabaseSettings) error {
	if due.MissedRunAt != nil && due.MissedRunAt.Equal(*due.NextRunAt) {
		return nil
	}
	now := j.s.now().UTC()
	dump := j.newDump(DumpScheduled, "", *due.NextRunAt)
	dump.Status, dump.EndedAt = DumpFailed, &now
	dump.Error = fmt.Sprintf("missed: no runner on %s was connected in the hour after it was due; it runs as soon as one is", j.machine)
	place, err := j.s.checkPlace(ctx, j.stack)
	if err != nil {
		return err
	}
	return j.s.databases.repo.ChangeSettings(ctx, *due, func(d *DatabaseSettings) (*Dump, []eventbus.OutboxEvent, error) {
		d.MissedRunAt = d.NextRunAt
		return dump, d.tell(place, j.stack, dump), nil
	})
}

// newDump is a dump about to run, or one that never did.
func (j *databaseJob) newDump(origin DumpOrigin, by string, at time.Time) *Dump {
	id := ids.New()
	return &Dump{
		ID: id, StackID: j.stack.ID, Engine: j.engine.id, Machine: j.machine, Slug: j.stack.Slug, File: dumpFileName(j.stack.Slug, id, at),
		Origin: origin, Status: DumpRunning, StartedBy: by, StartedAt: at,
	}
}

// record stores a dump as running, with what change does to the stack's settings.
func (j *databaseJob) record(ctx context.Context, fresh DatabaseSettings, origin DumpOrigin, by string, change func(*DatabaseSettings, time.Time)) (*Dump, error) {
	now := j.s.now().UTC()
	dump := j.newDump(origin, by, now)
	evt, err := j.s.databaseChanged(ctx, j.stack)
	if err != nil {
		return nil, err
	}
	fresh.UpdatedAt = now
	err = j.s.databases.repo.ChangeSettings(ctx, fresh, func(d *DatabaseSettings) (*Dump, []eventbus.OutboxEvent, error) {
		if change != nil {
			change(d, now)
		}
		return dump, []eventbus.OutboxEvent{evt}, nil
	})
	return dump, err
}

// backUp makes the recorded dump, copies it to the instance's bucket when there is one, and removes what is past keeping.
func (j *databaseJob) backUp(ctx context.Context, dump *Dump) {
	j.make(ctx, dump)
	if dump.Status == DumpSucceeded {
		j.copyOut(ctx, dump)
	}
	if err := j.prune(ctx); err != nil {
		logging.FromCtx(ctx).Warn("old database dumps could not all be removed", "stack_id", j.stack.ID, "error", err)
	}
}

// make has the runner dump the database and stores how that ended. A dump with no table in it is none: a database that was
// wiped would otherwise push every good one out, a night at a time. nothing is that there was no data at all to dump.
func (j *databaseJob) make(ctx context.Context, dump *Dump) (nothing bool) {
	answer, err := j.work(ctx, DatabaseWork{Do: workSave, File: dump.File, Marker: j.engine.marker, Timeout: dumpLimit}, "dump")
	dump.Status, dump.Says, dump.DataBytes = DumpSucceeded, answer.Says, answer.Data
	dump.unheard = errors.Is(err, ErrDatabaseWorkUnknown)
	switch {
	case err != nil:
		dump.Error = saidPlainly(err)
	case answer.ExitCode == noSuchDatabase:
		nothing, dump.Error = true, "the database is not there"
	case answer.Error != "":
		dump.Error = answer.Error
	case answer.Tables == 0:
		nothing, dump.Error = true, "the database has no tables, so there was nothing to back up"
		if err := j.s.dropFile(ctx, j.machine, j.stack.Slug, dump.File); err != nil {
			logging.FromCtx(ctx).Warn("an empty database's dump could not be removed", "stack_id", j.stack.ID, "error", err)
		}
	}
	if dump.Error != "" {
		dump.Status = DumpFailed
		dump.metDeploy = dump.Origin == DumpScheduled && !nothing && j.deployedSince(ctx, dump.StartedAt)
	}
	has, err := j.s.databases.bucket.HasBucket(ctx)
	dump.copying = has || err != nil
	if dump.Status == DumpSucceeded && j.s.databases.tryAfresh(j.stack.ID) {
		defer j.s.WakeDatabases()
	}
	dump.SizeBytes, dump.SHA256, dump.Tables = answer.Size, answer.SHA256, answer.Tables
	if err := j.s.endDump(ctx, dump); err != nil {
		logging.FromCtx(ctx).Warn("how a database backup ended could not be stored", "dump_id", dump.ID, "error", err)
	}
	return nothing
}

// deployedSince reports whether a deploy of the stack went on at or after at, which ends whatever runs in its container.
func (j *databaseJob) deployedSince(ctx context.Context, at time.Time) bool {
	recent, err := j.s.repo.ListRecentByStackID(ctx, j.stack.ID, 1)
	return err == nil && len(recent) == 1 && !recent[0].UpdatedAt.Before(at.Truncate(time.Second))
}

// work runs one of the engine's scripts in the stack's container, on whichever machine that is, after the shell lines in set.
func (j *databaseJob) work(ctx context.Context, w DatabaseWork, script string, set ...string) (DatabaseAnswer, error) {
	w.Machine, w.Slug = j.machine, j.stack.Slug
	_, settings, err := j.s.databaseOf(ctx, j.stack)
	if err != nil {
		return DatabaseAnswer{}, err
	}
	if w.Container, err = j.s.containerOf(ctx, j.stack, settings.Service); err != nil {
		return DatabaseAnswer{}, err
	}
	if w.Script, err = j.engine.script(script); err != nil {
		return DatabaseAnswer{}, err
	}
	w.Script = strings.Join(append(set, w.Script), "\n")
	return j.s.databases.runner.Work(ctx, w)
}

// saidPlainly is an error as a person reads it, without the class it is of.
func saidPlainly(err error) string {
	msg := err.Error()
	for _, class := range []error{apperrs.ErrConflict, apperrs.ErrNotFound, apperrs.ErrInvalid, apperrs.ErrRetryable} {
		msg = strings.ReplaceAll(msg, class.Error()+": ", "")
	}
	return msg
}

// copyOut copies a good dump to the instance's backup bucket. One that does not arrive is still good, on its machine alone,
// which its people are told: a copy on the database's own disk goes with that disk.
func (j *databaseJob) copyOut(ctx context.Context, dump *Dump) {
	if !dump.copying {
		return
	}
	object, err := j.upload(ctx, dump)
	dump.Object, dump.copying = object, false
	if err != nil {
		dump.BucketError = saidPlainly(err)
	}
	if err := j.s.endDump(ctx, dump); err != nil {
		logging.FromCtx(ctx).Warn("where a database backup was copied could not be stored", "dump_id", dump.ID, "error", err)
	}
}

func (j *databaseJob) upload(ctx context.Context, dump *Dump) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, bucketLimit)
	defer cancel()
	r, size, err := j.s.databases.runner.Open(ctx, dump.Machine, dump.Slug, dump.File)
	if err != nil {
		return "", err
	}
	defer func() { _ = r.Close() }() //nolint:errcheck // the copy is over or it failed
	if size != dump.SizeBytes {
		return "", errors.New("its file on the machine is not as long as it was")
	}
	object, err := j.s.databases.bucket.PutDump(ctx, dump.File, dump.SHA256, size, r)
	if err != nil {
		return "", bucketSaid(ctx, j.stack.ID, err)
	}
	return object, nil
}

// bucketSaid keeps the storage's own words, which name the instance's storage, in the server's log.
func bucketSaid(ctx context.Context, stackID string, err error) error {
	logging.FromCtx(ctx).Warn("the backup bucket failed a database's dump", "stack_id", stackID, "error", err)
	return errors.New("the instance's backup bucket did not work; an Owner finds why under Settings, Instance, Backups or in the server's log")
}

// endDump stores how a dump stands, and tells the stack's people of a failure the first time in a row.
func (s *Service) endDump(ctx context.Context, dump *Dump) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), databaseSave)
	defer cancel()
	if dump.EndedAt == nil {
		now := s.now().UTC()
		dump.EndedAt = &now
	}
	stack, err := s.stacks.GetByID(ctx, dump.StackID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return s.databases.repo.SaveDump(ctx, dump, func(*DatabaseSettings) []eventbus.OutboxEvent { return nil })
	}
	if err != nil {
		return err
	}
	place, err := s.checkPlace(ctx, stack)
	if err != nil {
		return err
	}
	return s.databases.repo.SaveDump(ctx, dump, func(d *DatabaseSettings) []eventbus.OutboxEvent { return d.tell(place, stack, dump) })
}

// tell is the events of a dump that ended. A dump made before a restore is told of by the restore.
func (d *DatabaseSettings) tell(place ChecksChangedEvent, stack *Stack, dump *Dump) []eventbus.OutboxEvent {
	evts := []eventbus.OutboxEvent{{ID: ids.New(), Topic: TopicDatabaseChanged, Payload: DatabaseChangedEvent(place)}}
	d.Untidy = d.Untidy || dump.unheard
	if dump.Origin == DumpBeforeRestore {
		return evts
	}
	if d.tryAgain(dump) {
		return evts
	}
	bad := dump.Status == DumpFailed || dump.BucketError != ""
	// A dump that is good so far may still fail to reach the bucket, so only that settles whether a streak is over.
	if dump.copying && !bad {
		return evts
	}
	told := d.Failing
	d.Failing = bad
	if !bad || told {
		return evts
	}
	return append(evts, eventbus.OutboxEvent{ID: ids.New(), Topic: TopicDatabaseBackupFailed, Payload: DatabaseBackupFailedEvent{
		WorkspaceID: place.WorkspaceID, ProjectID: place.ProjectID, StackID: stack.ID, StackName: stack.Name, DumpID: dump.ID,
		OnlyOnMachine: dump.Status != DumpFailed, Error: cmp.Or(dump.Error, dump.BucketError), StartedAt: dump.StartedAt,
	}})
}

// tryAgain puts a night's dump that met a deploy on once more, which tells nobody of the first; only the second try's end does.
func (d *DatabaseSettings) tryAgain(dump *Dump) bool {
	if dump.Origin != DumpScheduled {
		return false
	}
	again := dump.metDeploy && d.Enabled && !d.Retried
	d.Retried = again
	if again {
		at := dump.EndedAt.Add(afterDeploy)
		d.NextRunAt = &at
	}
	return again
}

// prune removes the stack's dumps that are past keeping. The caller holds the stack's database, so no restore reads one.
func (j *databaseJob) prune(ctx context.Context) error {
	// A deleted stack's settings went with it, and all its dumps stay the time its delete promised.
	if _, err := j.s.stacks.GetByID(ctx, j.stack.ID); err != nil {
		if errors.Is(err, apperrs.ErrNotFound) {
			return nil
		}
		return err
	}
	_, settings, err := j.s.databaseOf(ctx, j.stack)
	if err != nil {
		return err
	}
	dumps, err := j.s.databases.repo.ListDumps(ctx, j.stack.ID, dumpsListed)
	if err != nil {
		return err
	}
	var errs []error
	for _, d := range pastKeep(dumps, settings) {
		errs = append(errs, j.s.removeDump(ctx, d))
	}
	return errors.Join(errs...)
}

// SweepDatabaseDumps removes the dumps of stacks deleted more than DumpsOutliveStack ago.
func (s *Service) SweepDatabaseDumps(ctx context.Context) error {
	now := s.now().UTC()
	expired, err := s.databases.repo.ExpiredDumps(ctx, now, now.Add(DumpsOutliveStack))
	if err != nil {
		return err
	}
	for _, d := range expired {
		err := s.removeDump(ctx, d)
		if err == nil {
			continue
		}
		if now.Sub(*d.ExpiresAt) > dumpRowOutlives {
			err = s.databases.repo.DeleteDump(ctx, d.ID)
		}
		if err != nil {
			logging.FromCtx(ctx).Warn("a deleted stack's dump could not be removed yet", "dump_id", d.ID, "error", err)
		}
	}
	return nil
}
