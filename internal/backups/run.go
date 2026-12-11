package backups

import (
	"context"
	"fmt"
	"slices"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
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
	// interrupted is the reason on a backup the server stopped under.
	interrupted = "the server stopped while this backup was running"
)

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
	found, err := bucket.List(ctx)
	if err == nil {
		err = s.reconcile(ctx, found)
	}
	if err != nil {
		s.cfg.Log.Warn("read the backup bucket", "error", err)
	}
}

// startIfDue starts a backup when backups are on and none has started since the last nightly hour: one a stopped server
// missed still runs, and one that failed or was interrupted waits for the next night.
func (s *Service) startIfDue(ctx context.Context) error {
	st, err := s.cfg.Repo.Settings(ctx)
	if err != nil || !st.Enabled || !st.Configured() {
		return err
	}
	started, err := s.cfg.Repo.StartedSince(ctx, LastRun(s.cfg.Now()))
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
	return s.begin(ctx, st, OriginManual, actorID(ctx))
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
		ctx, cancel := context.WithTimeout(s.base, runTimeout)
		defer cancel()
		s.finish(ctx, b)
	})
	return b, nil
}

// finish takes the copy, uploads it, and closes the row; a failure of any step is the row's error.
func (s *Service) finish(ctx context.Context, b Backup) {
	bucket, cp, err := s.upload(ctx, b)
	now := s.cfg.Now().UTC()
	b.FinishedAt = &now
	if err != nil {
		b.Status, b.Error = StatusFailed, reason(err)
		s.cfg.Log.Warn("backup failed", "name", b.Name, "error", err)
		if err := s.cfg.Repo.Update(ctx, b, backupEvent(TopicFailed, b)); err != nil {
			s.cfg.Log.Error("record the failed backup", "name", b.Name, "error", err)
		}
		return
	}
	// Retention first: the copy is in the bucket, so it counts, and whoever hears the event then reads the pruned list.
	if err := s.prune(ctx, bucket); err != nil {
		s.cfg.Log.Warn("prune old backups", "error", err)
	}
	b.Status, b.SizeBytes, b.SHA256, b.SchemaVersion, b.VerifiedAt = StatusCompleted, cp.Size, cp.SHA256, cp.SchemaVersion, &now
	if err := s.cfg.Repo.Update(ctx, b, backupEvent(TopicCompleted, b)); err != nil {
		s.cfg.Log.Error("record the completed backup", "name", b.Name, "error", err)
	}
}

// upload snapshots the live database, which checks the copy, and puts it in the bucket; a copy that fails its check
// is never uploaded.
func (s *Service) upload(ctx context.Context, b Backup) (Bucket, Copy, error) {
	st, err := s.cfg.Repo.Settings(ctx)
	if err != nil {
		return nil, Copy{}, err
	}
	bucket, err := s.dial(ctx, st)
	if err != nil {
		return nil, Copy{}, fmt.Errorf("open the bucket: %w", err)
	}
	cp, err := s.cfg.Files.Snapshot(ctx)
	if err != nil {
		return nil, Copy{}, fmt.Errorf("copy the database: %w", err)
	}
	defer s.cfg.Files.Discard(cp.Path)
	if err := bucket.Put(ctx, b.Name, cp.Path, cp.SHA256); err != nil {
		return nil, Copy{}, fmt.Errorf("upload the copy: %w", err)
	}
	return bucket, cp, nil
}

// reconcile makes the rows say what the bucket holds: a copy no row knows joins as found, a row whose copy is there
// is completed whatever it said, and a completed row whose copy is gone is dropped.
func (s *Service) reconcile(ctx context.Context, found []Object) error {
	rows, err := s.cfg.Repo.All(ctx)
	if err != nil {
		return err
	}
	byName := make(map[string]Backup, len(rows))
	for _, b := range rows {
		byName[b.Name] = b
	}
	held := make(map[string]bool, len(found))
	for _, o := range found {
		held[o.Name] = true
		b, known := byName[o.Name]
		// A completed row with no size is the one a restore closed, which never saw the object.
		if known && b.Status == StatusCompleted && b.SizeBytes > 0 {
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
		if b.Status != StatusCompleted || held[b.Name] {
			continue
		}
		if err := s.cfg.Repo.Delete(ctx, b.ID); err != nil {
			return err
		}
	}
	return nil
}

// prune is retention: once a copy is uploaded, only the newest Kept of the backups this instance made stay in the
// bucket, and its rows older than the oldest kept one go with them. A found copy is another instance's, or one made
// before a restore, and is never deleted here. Its reconcile is what counts the copy just uploaded.
func (s *Service) prune(ctx context.Context, bucket Bucket) error {
	st, err := s.cfg.Repo.Settings(ctx)
	if err != nil {
		return err
	}
	found, err := bucket.List(ctx)
	if err != nil {
		return err
	}
	if err := s.reconcile(ctx, found); err != nil {
		return err
	}
	rows, err := s.cfg.Repo.All(ctx)
	if err != nil {
		return err
	}
	rows = slices.DeleteFunc(rows, func(b Backup) bool { return b.Origin == OriginFound })
	completed := slices.DeleteFunc(slices.Clone(rows), func(b Backup) bool { return b.Status != StatusCompleted })
	if len(completed) <= st.Kept() {
		return nil
	}
	oldestKept := completed[st.Kept()-1].StartedAt
	for _, b := range rows {
		if !b.StartedAt.Before(oldestKept) {
			continue
		}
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

func backupEvent(topic string, b Backup) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: topic, Payload: eventOf(b)}
}
