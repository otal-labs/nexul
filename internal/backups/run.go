package backups

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

const (
	// startDelay keeps a backup that is due out of the server's first minute.
	startDelay = time.Minute
	// wakeEvery bounds how late the loop notices backups were switched on, or a clock that jumped.
	wakeEvery = time.Hour
	// runTimeout bounds one backup, upload included, so a stalled bucket cannot hold the job forever.
	runTimeout = 6 * time.Hour
	// recordTimeout bounds writing down how a backup or a restore ended, which its own time no longer covers.
	recordTimeout = 30 * time.Second
	// interrupted is the reason on a backup the server stopped under.
	interrupted = "the server stopped while this backup was running"
)

// errMoved ends a backup whose bucket is no longer the one in the settings.
var errMoved = errors.New("another bucket, folder or key was saved while this backup was running")

// uploading is a running backup: the settings it goes by, and what ends it.
type uploading struct {
	to   Settings
	stop context.CancelCauseFunc
}

// Start binds the backups a request starts to ctx, and runs the nightly backup until ctx is cancelled; restart is
// what a staged restore calls to have the server started again. Call it once, before the gateway serves.
func (s *Service) Start(ctx context.Context, restart func()) {
	s.base, s.restart = ctx, restart
	// Here and not in the loop, so a backup a first request starts is never taken for one a stopped server left.
	s.cfg.Files.Sweep()
	if err := s.closeInterrupted(ctx); err != nil {
		s.cfg.Log.Warn("close the backups a stopped server left running", "error", err)
	}
	s.nightly.Go(func() {
		defer logging.Recover(s.cfg.Log, "nightly backups")
		s.loop(ctx)
	})
}

// closeInterrupted fails every row still running, each with its event, so a backup a stop cut short reaches the
// Owners' inboxes like any other failure.
func (s *Service) closeInterrupted(ctx context.Context) error {
	rows, err := s.cfg.Repo.All(ctx)
	if err != nil {
		return err
	}
	now := s.cfg.Now().UTC()
	for _, b := range rows {
		if b.Status != StatusRunning {
			continue
		}
		b.Status, b.Error, b.FinishedAt = StatusFailed, interrupted, &now
		if err := s.cfg.Repo.Update(ctx, b, backupEvent(TopicFailed, b)); err != nil {
			return err
		}
	}
	return nil
}

// Wait returns once no backup or restore is running.
func (s *Service) Wait() {
	s.jobs.Wait()
}

// Close waits for the nightly loop, which ends with the context Start was given, and then for a running backup or
// restore; call it before the database is closed.
func (s *Service) Close() {
	s.nightly.Wait()
	s.jobs.Wait()
}

// loop is the clock's side of a backup, so it wakes on a timer and not on the commit broadcast.
func (s *Service) loop(ctx context.Context) {
	s.readBucket(ctx)
	timer := time.NewTimer(startDelay)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		if err := s.startIfDue(ctx); err != nil {
			s.cfg.Log.Warn("start the nightly backup", "error", err)
		}
		timer.Reset(min(time.Until(NextRun(s.cfg.Now())), wakeEvery))
	}
}

// readBucket takes in what the bucket holds at start: after a restore the rows are the copy's, older than the bucket.
func (s *Service) readBucket(ctx context.Context) {
	st, err := s.cfg.Repo.Settings(ctx)
	if err != nil || !st.Configured() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, reachTimeout)
	defer cancel()
	bucket, err := s.dial(ctx, st)
	if err != nil {
		s.cfg.Log.Warn("open the backup bucket", "error", err)
		return
	}
	at := s.cfg.Now()
	found, err := bucket.List(ctx)
	if err == nil {
		err = s.reconcileIfStill(ctx, listed{in: st, found: found, at: at})
	}
	if err != nil {
		s.cfg.Log.Warn("read the backup bucket", "error", err)
	}
}

// reconcileIfStill takes in what l's bucket was found to hold, unless the settings have moved to another one
// meanwhile, whose own listing is what the rows then say.
func (s *Service) reconcileIfStill(ctx context.Context, l listed) error {
	s.listing.Lock()
	defer s.listing.Unlock()
	now, err := s.cfg.Repo.Settings(ctx)
	if err != nil || !now.sameBucket(l.in) {
		return err
	}
	return s.reconcile(ctx, l)
}

// startIfDue starts a backup when backups are on and none has started since the last nightly hour: one a stopped server
// missed still runs, and one that failed or was interrupted waits for the next night.
func (s *Service) startIfDue(ctx context.Context) error {
	st, err := s.cfg.Repo.Settings(ctx)
	if err != nil || !st.Enabled || !st.Configured() {
		return err
	}
	// One stamped later than now was made while the clock was wrong, and must not hold back every night until then.
	now := s.cfg.Now()
	started, err := s.cfg.Repo.StartedBetween(ctx, LastRun(now), now)
	if err != nil || started {
		return err
	}
	_, err = s.begin(ctx, st, OriginSchedule, "")
	return err
}

// RunNow starts a backup and returns its running row; it needs instance:write. The row turns completed or failed
// when the copy is uploaded or gives up, which instance.backup_completed and instance.backup_failed announce.
func (s *Service) RunNow(ctx context.Context) (Backup, error) {
	if err := s.require(ctx, permissions.InstanceWrite); err != nil {
		return Backup{}, err
	}
	st, err := s.cfg.Repo.Settings(ctx)
	if err != nil {
		return Backup{}, err
	}
	if !st.Configured() {
		return Backup{}, fmt.Errorf("%w: save the bucket and its keys before taking a backup", apperrs.ErrInvalid)
	}
	return s.begin(ctx, st, OriginManual, identity.ActorID(ctx))
}

// begin writes the running row and hands the work to a goroutine Wait joins.
func (s *Service) begin(ctx context.Context, st Settings, origin Origin, by string) (Backup, error) {
	if !s.job.TryLock() {
		return Backup{}, errBusy
	}
	now := s.cfg.Now().UTC()
	b := Backup{
		ID: ids.New(), Name: NameFor(st.InstanceID, s.cfg.Version, now), Status: StatusRunning, Origin: origin, StartedBy: by,
		AppVersion: s.cfg.Version, StartedAt: now,
	}
	if err := s.cfg.Repo.Insert(ctx, b, backupEvent(TopicStarted, b)); err != nil {
		s.job.Unlock()
		return Backup{}, err
	}
	s.jobs.Go(func() {
		defer logging.Recover(s.cfg.Log, "backup run")
		defer s.job.Unlock()
		stopped, stop := context.WithCancelCause(s.base)
		defer stop(nil)
		ctx, cancel := context.WithTimeout(stopped, runTimeout)
		defer cancel()
		s.finish(ctx, stop, b)
	})
	return b, nil
}

// finish takes the copy, uploads it, and closes the row; a failure of any step is the row's error.
func (s *Service) finish(ctx context.Context, stop context.CancelCauseFunc, b Backup) {
	cp, err := s.upload(ctx, stop, b)
	s.listing.Lock()
	defer s.listing.Unlock()
	s.uploading = nil
	now := s.cfg.Now().UTC()
	b.FinishedAt = &now
	err = s.whyEnded(ctx, err)
	topic := TopicCompleted
	if err == nil {
		b.Status, b.SizeBytes, b.SHA256, b.SchemaVersion, b.VerifiedAt = StatusCompleted, cp.Size, cp.SHA256, cp.SchemaVersion, &now
	}
	if err != nil {
		topic, b.Status, b.Error = TopicFailed, StatusFailed, reason(err)
		s.cfg.Log.Warn("backup failed", "name", b.Name, "error", err)
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	defer cancel()
	if err := s.cfg.Repo.Update(ctx, b, backupEvent(topic, b)); err != nil {
		s.cfg.Log.Error("record how the backup ended", "name", b.Name, "status", b.Status, "error", err)
	}
}

// whyEnded is err, or what ended ctx under it, which says more than the call that was cut off. A bucket that is no longer
// the one in the settings ends a backup that got as far as uploading too: its copy is not in the list's bucket.
func (s *Service) whyEnded(ctx context.Context, err error) error {
	cause := context.Cause(ctx)
	if errors.Is(cause, errMoved) {
		return errMoved
	}
	if err == nil {
		return nil
	}
	if s.base.Err() != nil {
		return errors.New("the server stopped before it ended")
	}
	if errors.Is(cause, context.DeadlineExceeded) {
		return fmt.Errorf("it had not ended after %d hours", runTimeout/time.Hour)
	}
	return err
}

// upload snapshots the live database, which checks the copy, puts it in the bucket and prunes that; a copy that fails its
// check is never uploaded.
func (s *Service) upload(ctx context.Context, stop context.CancelCauseFunc, b Backup) (Copy, error) {
	st, err := s.uploadTo(ctx, stop)
	if err != nil {
		return Copy{}, err
	}
	bucket, err := s.dial(ctx, st)
	if err != nil {
		return Copy{}, fmt.Errorf("open the bucket: %w", err)
	}
	cp, err := s.cfg.Files.Snapshot(ctx)
	if err != nil {
		return Copy{}, fmt.Errorf("copy the database: %w", err)
	}
	defer s.cfg.Files.Discard(cp.Path)
	if err := bucket.Put(ctx, b.Name, cp.Path, cp.SHA256); err != nil {
		return Copy{}, fmt.Errorf("upload the copy: %w", err)
	}
	// Retention first: the copy is in the bucket, so it counts, and whoever hears the event then reads the pruned list.
	if err := s.prune(ctx, bucket, b); err != nil {
		s.cfg.Log.Warn("prune old backups", "error", err)
	}
	return cp, nil
}

// uploadTo reads the settings the running backup goes by, and has a save of others end it.
func (s *Service) uploadTo(ctx context.Context, stop context.CancelCauseFunc) (Settings, error) {
	s.listing.Lock()
	defer s.listing.Unlock()
	st, err := s.cfg.Repo.Settings(ctx)
	if err != nil {
		return st, err
	}
	s.uploading = &uploading{to: st, stop: stop}
	return st, nil
}

// saysWhatIsHeld reports whether finding the row's copy in the bucket adds nothing to it. A running one is its backup's to
// close, and a completed one with no size is the one a restore closed, which never saw the object.
func (b Backup) saysWhatIsHeld() bool {
	return b.Status == StatusRunning || (b.Status == StatusCompleted && b.SizeBytes > 0)
}

// reconcile makes the rows say what the bucket holds: a copy no row knows joins as found, a row whose copy is there
// is completed whatever it said, and a completed row whose copy is gone is dropped.
// One that was completed after l was asked for is not in it and stays.
func (s *Service) reconcile(ctx context.Context, l listed) error {
	rows, err := s.cfg.Repo.All(ctx)
	if err != nil {
		return err
	}
	byName := make(map[string]Backup, len(rows))
	for _, b := range rows {
		byName[b.Name] = b
	}
	held := make(map[string]bool, len(l.found))
	for _, o := range l.found {
		held[o.Name] = true
		b, known := byName[o.Name]
		if known && b.saysWhatIsHeld() {
			continue
		}
		if known {
			b.Status, b.Error, b.SizeBytes = StatusCompleted, "", o.Size
			if b.FinishedAt == nil {
				now := s.cfg.Now().UTC()
				b.FinishedAt = &now
			}
			if err := s.cfg.Repo.Update(ctx, b); err != nil {
				return err
			}
			continue
		}
		version, at, _ := ParseName(o.Name)
		b = Backup{ID: ids.New(), Name: o.Name, Status: StatusCompleted, Origin: OriginFound, SizeBytes: o.Size, AppVersion: version, StartedAt: at, FinishedAt: &at}
		if err := s.cfg.Repo.Insert(ctx, b); err != nil {
			return err
		}
	}
	for _, b := range rows {
		if b.Status != StatusCompleted || held[b.Name] || l.before(b) {
			continue
		}
		if err := s.cfg.Repo.Delete(ctx, b.ID); err != nil {
			return err
		}
	}
	return nil
}

// prune is retention: once uploaded's copy is in the bucket, only the newest Kept of the backups this instance made stay
// there, and its rows older than the oldest kept one go with them. A found copy is another instance's, or one made
// before a restore, and is never deleted here.
func (s *Service) prune(ctx context.Context, bucket Bucket, uploaded Backup) error {
	ctx, cancel := context.WithTimeout(ctx, stalledAfter)
	defer cancel()
	at := s.cfg.Now()
	found, err := bucket.List(ctx)
	if err != nil {
		return err
	}
	past, err := s.pastKeep(ctx, listed{found: found, at: at}, uploaded)
	if err != nil {
		return err
	}
	for _, b := range past {
		if b.Status == StatusCompleted {
			if err := bucket.Delete(ctx, b.Name); err != nil {
				return fmt.Errorf("delete %s: %w", b.Name, err)
			}
		}
		if err := s.cfg.Repo.Delete(ctx, b.ID); err != nil {
			return err
		}
	}
	return nil
}

// pastKeep takes in what the bucket was found to hold, and returns the rows retention drops now that uploaded is there
// too. That one always stays: after the clock was set back it is not the newest by its time. Saving another bucket ends ctx under listing, so this never writes the old one's rows over the new one's.
func (s *Service) pastKeep(ctx context.Context, l listed, uploaded Backup) ([]Backup, error) {
	s.listing.Lock()
	defer s.listing.Unlock()
	now, err := s.cfg.Repo.Settings(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.reconcile(ctx, l); err != nil {
		return nil, err
	}
	rows, err := s.cfg.Repo.All(ctx)
	if err != nil {
		return nil, err
	}
	rows = slices.DeleteFunc(rows, func(b Backup) bool { return b.Origin == OriginFound || b.ID == uploaded.ID })
	others := slices.DeleteFunc(slices.Clone(rows), func(b Backup) bool { return b.Status != StatusCompleted })
	if len(others) < now.Kept() {
		return nil, nil
	}
	newestDropped := others[now.Kept()-1].StartedAt
	return slices.DeleteFunc(rows, func(b Backup) bool { return b.StartedAt.After(newestDropped) }), nil
}

func backupEvent(topic string, b Backup) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: topic, Payload: eventOf(b)}
}
