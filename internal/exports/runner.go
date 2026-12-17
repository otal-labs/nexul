package exports

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
)

// retryAfter is how long the loop waits after it could not list the exports.
const retryAfter = time.Minute

// Run writes and expires exports until ctx ends, woken by a commit to exports and by the next file's expiry. Its reads
// take no write lock, so an export never holds the single writer; a restart rewrites a queued export from the start.
// shortcut: one export at a time across the instance, so a large one delays another workspace's; a worker per
// workspace once two often run at once.
func (s *Service) Run(ctx context.Context, wake func() <-chan struct{}) {
	for {
		committed := wake()
		wait := s.Pass(ctx)
		if !sleep(ctx, wait, committed) {
			return
		}
	}
}

// Pass writes every queued export, expires every file past its time, removes files no export owns, and returns how
// long until the next expiry; -1 is not until a commit.
func (s *Service) Pass(ctx context.Context) time.Duration {
	live, err := s.repo.Live(ctx)
	if err != nil {
		s.log.ErrorContext(ctx, "list live exports", "error", err)
		return retryAfter
	}
	s.sweep(live)
	wait := time.Duration(-1)
	for _, e := range live {
		if ctx.Err() != nil {
			return wait
		}
		if e.State == StateQueued {
			if s.write(ctx, e) {
				s.supersede(ctx, e, live)
			}
			continue
		}
		if e.State != StateCompleted {
			continue
		}
		left := e.ExpiresAt.Sub(s.now())
		if left > 0 {
			if wait < 0 || left < wait {
				wait = left
			}
			continue
		}
		s.expire(ctx, e)
	}
	return wait
}

// write writes e's zip and reports whether it completed.
func (s *Service) write(ctx context.Context, e *Export) bool {
	ctx = identity.WithActor(ctx, identity.Actor{ID: e.CreatedBy})
	log := s.log.With("export_id", e.ID, "project_id", e.ProjectID)
	part := s.path(e.ID) + ".part"
	counts, size, err := s.writeZip(ctx, e, part)
	if ctx.Err() != nil {
		removeQuietly(part)
		return false
	}
	from := e.State
	if err == nil {
		err = os.Rename(part, s.path(e.ID))
	}
	if err != nil {
		removeQuietly(part)
		log.WarnContext(ctx, "export failed", "error", err)
		e.State, e.Error, e.UpdatedAt = StateFailed, failureReason(err), s.now().UTC()
		if _, err := s.repo.Move(ctx, e, from, event(TopicFailed, e)); err != nil {
			log.ErrorContext(ctx, "record failed export", "error", err)
		}
		return false
	}
	now := s.now().UTC()
	expires := now.Add(KeepFor)
	e.State, e.Counts, e.Size, e.UpdatedAt, e.ExpiresAt = StateCompleted, counts, size, now, &expires
	moved, err := s.repo.Move(ctx, e, from, event(TopicCompleted, s.shaped(e, e.CreatedBy)))
	if err != nil || !moved {
		log.ErrorContext(ctx, "record written export", "error", err, "moved", moved)
		removeQuietly(s.path(e.ID))
		return false
	}
	return true
}

// supersede expires the creator's earlier zips of the same project, so exporting again never stacks files on the disk.
func (s *Service) supersede(ctx context.Context, e *Export, live []*Export) {
	for _, o := range live {
		if o.ID != e.ID && o.State == StateCompleted && o.CreatedBy == e.CreatedBy && o.ProjectID == e.ProjectID {
			s.expire(ctx, o)
		}
	}
}

func (s *Service) expire(ctx context.Context, e *Export) {
	removeQuietly(s.path(e.ID))
	from := e.State
	e.State, e.UpdatedAt = StateExpired, s.now().UTC()
	if _, err := s.repo.Move(ctx, e, from); err != nil {
		s.log.ErrorContext(ctx, "expire export", "export_id", e.ID, "error", err)
	}
}

// sweep removes every file in the export folder no completed export owns: a crash's partial zip, or a project's
// export whose row went with the project.
func (s *Service) sweep(live []*Export) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return
	}
	keep := make(map[string]bool, len(live))
	for _, e := range live {
		if e.State == StateCompleted {
			keep[e.ID+".zip"] = true
		}
	}
	for _, entry := range entries {
		if !keep[entry.Name()] {
			removeQuietly(filepath.Join(s.dir, entry.Name()))
		}
	}
}

// failureReason is what a failed export shows: a sentinel's own words, without the wrapping layers.
func failureReason(err error) string {
	if errors.Is(err, errLowSpace) {
		return lowSpace
	}
	if errors.Is(err, apperrs.ErrForbidden) || errors.Is(err, apperrs.ErrNotFound) {
		return "you can no longer export this project"
	}
	return "the export could not be written; start it again"
}

// removeQuietly deletes a file that may not exist; a failure leaves it for the next sweep.
func removeQuietly(path string) {
	_ = os.Remove(path) //nolint:errcheck // a failure leaves the file for the next sweep
}

func sleep(ctx context.Context, wait time.Duration, committed <-chan struct{}) bool {
	var timeout <-chan time.Time
	if wait >= 0 {
		timer := time.NewTimer(wait)
		defer timer.Stop()
		timeout = timer.C
	}
	select {
	case <-ctx.Done():
		return false
	case <-committed:
		return true
	case <-timeout:
		return true
	}
}
