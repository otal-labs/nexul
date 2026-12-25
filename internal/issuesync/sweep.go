package issuesync

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// SweepEvery is how often every enabled sync lists the issues changed since its last sweep.
const SweepEvery = 15 * time.Minute

// RunSweepLoop backfills each sync once it is turned on, woken by the commit that stores it, and sweeps every
// enabled sync at start and every SweepEvery.
func (s *Service) RunSweepLoop(ctx context.Context, wake func() <-chan struct{}, logger *slog.Logger) {
	// GitHub never redelivers a missed webhook, so polling it is the only way to catch one; that is the timer's one job.
	ticker := time.NewTicker(SweepEvery)
	defer ticker.Stop()
	all := true
	for {
		committed := wake()
		if err := s.Sweep(ctx, all); err != nil {
			logger.Warn("github issue sweep", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-committed:
			all = false
		case <-ticker.C:
			all = true
		}
	}
}

// Sweep backfills every enabled sync not yet backfilled and, with all, lists every other one's issues changed since
// its last sweep; one repository's failure leaves the others to run.
func (s *Service) Sweep(ctx context.Context, all bool) error {
	syncs, err := s.d.Repo.ListEnabledSyncs(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, sy := range syncs {
		if sy.LastSweptAt != nil && !all {
			continue
		}
		on, err := s.attached(ctx, sy)
		if on {
			err = s.sweep(ctx, sy)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s/%s: %w", sy.Owner, sy.Repo, err))
		}
	}
	return errors.Join(errs...)
}

type backfillKey struct{}

// Backfilling reports a ticket filed by a repository's first sweep, one of many at once, which starts no auto play.
func Backfilling(ctx context.Context) bool {
	b, _ := ctx.Value(backfillKey{}).(bool)
	return b
}

// sweep lists one sync's issues page by page: the open ones it matches on the first run, then every issue changed
// since the last, one that fails keeping none of the others. It records the sweep only once every page is read, so a pause or
// a failure retries from the same point.
func (s *Service) sweep(ctx context.Context, sy Sync) error {
	started := s.d.Now().UTC()
	q := IssueQuery{State: "all"}
	backfill := sy.LastSweptAt == nil
	if !backfill {
		q.Since = *sy.LastSweptAt
	}
	if backfill {
		q.State = "open"
		ctx = context.WithValue(ctx, backfillKey{}, true)
	}
	if backfill && sy.Mode == ModeLabel {
		q.Labels = []string{sy.Label}
	}
	var refused, failed error
	for q.Page = 1; q.Page != 0; {
		resting, err := s.rest(ctx, sy.Owner, sy.Repo)
		if err != nil || resting {
			return errors.Join(refused, failed, err)
		}
		issues, next, err := s.d.Issues.ListIssues(ctx, sy.Owner, sy.Repo, q)
		if err != nil {
			s.restOnLimit(sy.Owner, err)
			return errors.Join(refused, failed, err)
		}
		for _, i := range issues {
			err := s.sweepIssue(ctx, sy, i, q.Since)
			if err == nil {
				continue
			}
			err = fmt.Errorf("issue %d: %w", i.Number, err)
			if ctx.Err() != nil || !s.pace.restingUntil(sy.Owner, s.d.Now()).IsZero() {
				return errors.Join(refused, failed, err)
			}
			// What is refused for what it says is refused the next time too, so only a failure keeps the sweep where it is.
			if errors.Is(err, apperrs.ErrInvalid) {
				refused = errors.Join(refused, err)
				continue
			}
			failed = errors.Join(failed, err)
		}
		q.Page = next
	}
	if failed != nil {
		return errors.Join(refused, failed)
	}
	return errors.Join(refused, s.d.Repo.SetSwept(ctx, sy.Owner, sy.Repo, started))
}

// sweepIssue applies one listed issue and, on a sweep after the backfill, posts the comments its webhooks missed; what is
// refused keeps back none of the comments after it, since the next sweep lists only newer ones.
func (s *Service) sweepIssue(ctx context.Context, sy Sync, i Issue, since time.Time) error {
	defer s.lockIssue(sy.Owner, sy.Repo, i)()
	refused := s.apply(ctx, sy, i, "")
	if refused != nil && !errors.Is(refused, apperrs.ErrInvalid) {
		return refused
	}
	if since.IsZero() {
		return refused
	}
	link, err := s.d.Repo.GetLink(ctx, sy.Owner, sy.Repo, i.Number)
	if errors.Is(err, apperrs.ErrNotFound) {
		return refused
	}
	if err != nil {
		return err
	}
	if link.Paused {
		return refused
	}
	here, err := s.inProject(ctx, sy, link.TicketID)
	if err != nil {
		return err
	}
	if !here {
		return refused
	}
	comments, err := s.d.Issues.ListComments(ctx, sy.Owner, sy.Repo, i.Number, since)
	if err != nil {
		s.restOnLimit(sy.Owner, err)
		return err
	}
	var failed error
	for _, c := range comments {
		mine, err := s.fromBot(ctx, c.Author)
		if err != nil {
			return err
		}
		if mine {
			continue
		}
		// shortcut: the sweep adds missed comments only; an edit missed with its webhook waits for the next edit.
		err = s.comment(ctx, link, "created", c)
		if errors.Is(err, apperrs.ErrInvalid) {
			refused = errors.Join(refused, err)
			continue
		}
		failed = errors.Join(failed, err)
	}
	// Told beside a refusal, a failure would read as one and not be tried again.
	if failed != nil {
		return failed
	}
	return refused
}

// rest reports whether the sweep waits for owner's rate limit to reset, starting the wait once fewer than rateFloor
// requests are left.
func (s *Service) rest(ctx context.Context, owner, repo string) (bool, error) {
	if !s.pace.restingUntil(owner, s.d.Now()).IsZero() {
		return true, nil
	}
	rate, err := s.d.Issues.RateLimit(ctx, owner, repo)
	if err != nil {
		s.restOnLimit(owner, err)
		return false, err
	}
	if rate.Remaining >= rateFloor {
		return false, nil
	}
	s.pace.rest(owner, rate.Reset)
	return true, nil
}

// restOnLimit starts owner's wait when GitHub refused a call for its rate limit.
func (s *Service) restOnLimit(owner string, err error) {
	var limited *apperrs.RetryAfterError
	if errors.As(err, &limited) {
		s.pace.rest(owner, s.d.Now().Add(limited.Wait))
	}
}
