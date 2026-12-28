package backups

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// Restore replaces the instance database with a backup, after confirm repeats the backup's name. It needs
// instance:restore, which only an Owner holds unless a role is given it. It returns while the copy is still being
// fetched: the copy is checked and staged before anything live changes, then the server restarts and swaps it in
// before opening it. The database from before the restore is kept in the backups directory.
func (s *Service) Restore(ctx context.Context, id, confirm string) (RestoreState, error) {
	if err := s.require(ctx, permissions.InstanceRestore); err != nil {
		return RestoreState{}, err
	}
	s.listing.Lock() // so no other bucket is saved between reading the settings and the restore being known
	defer s.listing.Unlock()
	b, err := s.cfg.Repo.Get(ctx, id)
	if err != nil {
		return RestoreState{}, err
	}
	if b.Status != StatusCompleted {
		return RestoreState{}, fmt.Errorf("%w: only a completed backup can be restored, and %s is %s", apperrs.ErrInvalid, b.Name, b.Status)
	}
	if strings.TrimSpace(confirm) != b.Name {
		return RestoreState{}, fmt.Errorf("%w: a restore replaces everything in this instance with the copy, so confirm must repeat the backup's name, %s", apperrs.ErrInvalid, b.Name)
	}
	st, err := s.cfg.Repo.Settings(ctx)
	if err != nil {
		return RestoreState{}, err
	}
	if !st.Configured() {
		return RestoreState{}, fmt.Errorf("%w: save the bucket and its keys before restoring from it", apperrs.ErrInvalid)
	}
	if !s.job.TryLock() {
		return RestoreState{}, errBusy
	}
	state := RestoreState{Name: b.Name, State: RestorePreparing, RequestedBy: identity.ActorID(ctx), At: s.cfg.Now().UTC()}
	if err := s.setRestore(ctx, state); err != nil {
		s.job.Unlock()
		return RestoreState{}, err
	}
	s.jobs.Go(func() {
		defer logging.Recover(s.cfg.Log, "backup restore")
		defer s.job.Unlock()
		ctx, cancel := context.WithTimeout(s.base, runTimeout)
		defer cancel()
		s.stage(ctx, st, b, state)
	})
	return state, nil
}

// stage fetches the copy, checks it and puts it where the next start swaps it in, then has the server restarted. A
// failure leaves the live database as it was and says why.
func (s *Service) stage(ctx context.Context, st Settings, b Backup, state RestoreState) {
	path := s.cfg.Files.DownloadPath()
	err := s.fetch(ctx, st, b, path, RestoreRequest{Name: b.Name, RequestedBy: state.RequestedBy, RequestedAt: state.At})
	if err == nil {
		s.restart()
		return
	}
	s.cfg.Files.Discard(path)
	s.cfg.Log.Warn("restore refused", "name", b.Name, "error", err)
	state.State, state.Error, state.At = RestoreFailed, reason(s.whyEnded(ctx, err)), s.cfg.Now().UTC()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	defer cancel()
	if err := s.setRestore(ctx, state); err != nil {
		s.cfg.Log.Error("record the refused restore", "name", b.Name, "error", err)
	}
}

func (s *Service) fetch(ctx context.Context, st Settings, b Backup, path string, req RestoreRequest) error {
	bucket, err := s.dial(ctx, st)
	if err != nil {
		return fmt.Errorf("open the bucket: %w", err)
	}
	stored, err := bucket.Get(ctx, b.Name, path)
	if err != nil {
		return fmt.Errorf("download the copy: %w", err)
	}
	cp, err := s.cfg.Files.Check(ctx, path)
	if err != nil {
		return err
	}
	for _, want := range []string{b.SHA256, stored} {
		if want != "" && want != cp.SHA256 {
			return errors.New("the downloaded copy's checksum differs from the one recorded when it was made")
		}
	}
	req.SHA256 = cp.SHA256
	return s.cfg.Files.Stage(ctx, path, req)
}

// RecordRestore tells the instance how the swap at start went: the server calls it once the restored, or kept,
// database is open, so the page and the Owners' inboxes say what happened.
func (s *Service) RecordRestore(ctx context.Context, o RestoreOutcome) error {
	state := RestoreState{Name: o.Name, State: RestoreApplied, RequestedBy: o.RequestedBy, At: s.cfg.Now().UTC(), KeptAs: o.KeptAs}
	if o.Error != "" {
		state.State, state.Error = RestoreFailed, o.Error
		return s.setRestore(ctx, state)
	}
	if err := s.closeRestored(ctx, o, state.At); err != nil {
		return err
	}
	return s.setRestore(ctx, state)
}

// closeRestored completes the row of the backup the database was restored from: the copy holds its own row as it
// stood mid-run, and the swap just checked that copy.
func (s *Service) closeRestored(ctx context.Context, o RestoreOutcome, at time.Time) error {
	rows, err := s.cfg.Repo.All(ctx)
	if err != nil {
		return err
	}
	for _, b := range rows {
		if b.Name != o.Name || b.Status == StatusCompleted {
			continue
		}
		// The backup may have started on another machine whose clock runs ahead of this one's.
		end := at
		if end.Before(b.StartedAt) {
			end = b.StartedAt
		}
		b.Status, b.Error, b.SHA256, b.FinishedAt, b.VerifiedAt = StatusCompleted, "", o.SHA256, &end, &at
		return s.cfg.Repo.Update(ctx, b)
	}
	return nil
}

func (s *Service) setRestore(ctx context.Context, state RestoreState) error {
	s.mu.Lock()
	s.restore = &state
	s.mu.Unlock()
	return s.cfg.Repo.Emit(ctx, eventbus.OutboxEvent{ID: ids.New(), Topic: TopicRestoreChanged, Payload: RestoreChangedEvent{
		Name: state.Name, State: state.State, Error: state.Error, KeptAs: state.KeptAs, RequestedBy: state.RequestedBy, ChangedAt: state.At,
	}})
}
