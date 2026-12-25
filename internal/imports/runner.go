package imports

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/wake"
)

// retryAfter is how long a source that failed for a passing reason, such as a rate limit, waits to be read again.
const retryAfter = time.Minute

// errStopped ends a run whose import was cancelled meanwhile.
var errStopped = errors.New("import stopped")

// Run works through every open import until ctx ends, woken by a commit to imports and by the next ready import's
// expiry. A restart resumes each import where it stopped.
// shortcut: one import at a time across the instance, so a long one delays another workspace's; a worker per
// workspace once two run at once.
func (s *Service) Run(ctx context.Context, commits func() <-chan struct{}) {
	for {
		committed := commits()
		wait := s.Pass(ctx)
		if !wake.Sleep(ctx, wait, committed) {
			return
		}
	}
}

// Pass runs every open import once, as Run does on each wake, and returns how long until one needs looking at again;
// -1 is not until a commit.
func (s *Service) Pass(ctx context.Context) time.Duration {
	open, err := s.repo.Open(ctx)
	if err != nil {
		s.log.ErrorContext(ctx, "list open imports", "error", err)
		return retryAfter
	}
	wait := time.Duration(-1)
	soonest := func(d time.Duration) {
		if wait < 0 || d < wait {
			wait = d
		}
	}
	for _, imp := range open {
		if ctx.Err() != nil {
			return wait
		}
		if d, ok := s.step(ctx, imp); ok {
			soonest(d)
		}
	}
	return wait
}

// step moves one import on, returning when it next needs a look if it is still waiting.
func (s *Service) step(ctx context.Context, imp *Import) (time.Duration, bool) {
	// A person's own import writes as their session would, so it fills a doc folder that requires review (ADR 0279).
	ctx = identity.WithActor(ctx, identity.Actor{ID: imp.CreatedBy, Session: imp.FromSession})
	log := s.log.With("import_id", imp.ID, "source", imp.Source)
	src, ok := s.sources[imp.Source]
	if !ok {
		s.fail(ctx, imp, fmt.Sprintf("source %s is no longer available", imp.Source))
		return 0, false
	}
	if imp.CredentialLost {
		s.fail(ctx, imp, "its credential can't be read since the server's auth secret changed; start the import again with the credential")
		return 0, false
	}
	if until, ok := s.paused[imp.ID]; ok {
		if left := until.Sub(s.now()); left > 0 {
			return left, true
		}
		delete(s.paused, imp.ID)
	}
	switch imp.State {
	case StateReady:
		left := ReadyFor - s.now().Sub(imp.UpdatedAt)
		if left > 0 {
			return left, true
		}
		if _, err := s.move(ctx, imp, StateReady, StateCancelled, "it waited 24 hours without being confirmed"); err != nil {
			log.WarnContext(ctx, "expire import", "error", err)
		}
		return 0, false
	case StateScanning:
		err := s.scan(ctx, src, imp)
		return s.settle(ctx, log, imp, err)
	case StateImporting:
		err := s.write(ctx, src, imp)
		return s.settle(ctx, log, imp, err)
	}
	return 0, false
}

// settle files a run's outcome: a passing failure retries later, after the source's own wait when it names one, and
// any other fails the import.
func (s *Service) settle(ctx context.Context, log interface {
	WarnContext(ctx context.Context, msg string, args ...any)
}, imp *Import, err error) (time.Duration, bool) {
	if errors.Is(err, errStopped) {
		s.archiveUnfilled(ctx, imp)
	}
	if err == nil || errors.Is(err, errStopped) || ctx.Err() != nil {
		return 0, false
	}
	if errors.Is(err, apperrs.ErrRetryable) {
		wait := retryAfter
		if limited, ok := errors.AsType[*apperrs.RetryAfterError](err); ok {
			wait = max(limited.Wait, retryAfter)
		}
		log.WarnContext(ctx, "import paused", "wait", wait, "error", err)
		s.paused[imp.ID] = s.now().Add(wait)
		return wait, true
	}
	log.WarnContext(ctx, "import failed", "error", err)
	s.fail(ctx, imp, failureReason(err))
	return 0, false
}

// failureReason is what a failed import shows: a sentinel's own words say what to fix, without the layers that
// wrapped them; anything else stays in the log.
func failureReason(err error) string {
	for _, known := range []error{apperrs.ErrInvalid, apperrs.ErrNotFound, apperrs.ErrForbidden, apperrs.ErrConflict, apperrs.ErrUnauthorized} {
		if !errors.Is(err, known) {
			continue
		}
		msg, prefix := err.Error(), known.Error()+": "
		if i := strings.LastIndex(msg, prefix); i >= 0 {
			return msg[i+len(prefix):]
		}
		break
	}
	return "the source could not be read; the server log has the details"
}

func (s *Service) fail(ctx context.Context, imp *Import, reason string) {
	current, err := s.repo.Get(ctx, imp.ID)
	if err != nil {
		return
	}
	// Ended meanwhile, as with the account that started it, whose last write was then refused.
	if current.State.Final() {
		s.archiveUnfilled(ctx, current)
		return
	}
	if _, err := s.move(ctx, current, current.State, StateFailed, reason); err != nil {
		s.log.ErrorContext(ctx, "fail import", "import_id", imp.ID, "error", err)
		return
	}
	s.archiveUnfilled(ctx, current)
}

// errAccountClosed is why an import ends whose person can no longer sign in to see or stop it.
const errAccountClosed = "the account that started it was disabled or removed"

// HandleAccountClosed consumes account.disabled and account.removed: an import writes as whoever started it, with the
// credential they gave, so theirs end. What one already wrote stays, and whoever starts it again skips that.
func (s *Service) HandleAccountClosed(ctx context.Context, ev eventbus.Event) error {
	var p struct {
		AccountID string `json:"account_id"`
	}
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", ev.Topic, err))
	}
	open, err := s.repo.Open(ctx)
	if err != nil {
		return fmt.Errorf("list open imports: %w", err)
	}
	var errs []error
	for _, imp := range open {
		if imp.CreatedBy == p.AccountID {
			errs = append(errs, s.endUnasked(ctx, imp))
		}
	}
	return errors.Join(errs...)
}

// endUnasked fails imp; one going on finds that at its next write and stops there. One that moved on since it was listed is
// left to the next try.
func (s *Service) endUnasked(ctx context.Context, imp *Import) error {
	_, err := s.move(ctx, imp, imp.State, StateFailed, errAccountClosed)
	if errors.Is(err, apperrs.ErrConflict) {
		return apperrs.Retryable(err)
	}
	if err != nil {
		return err
	}
	if w := s.writing.Load(); w == nil || *w != imp.ID {
		s.archiveUnfilled(ctx, imp)
	}
	return nil
}

// archiveUnfilled archives the docs a stopped import wrote but never filled, and forgets them, so a re-run brings
// them in again instead of skipping an empty doc.
func (s *Service) archiveUnfilled(ctx context.Context, imp *Import) {
	if s.shelf == nil {
		return
	}
	items, err := s.repo.Unfilled(ctx, imp.ID, KindDoc)
	if err != nil {
		s.log.ErrorContext(ctx, "list unfilled docs", "import_id", imp.ID, "error", err)
		return
	}
	for _, it := range items {
		if err := s.shelf.ArchiveDoc(ctx, it.NexulID); err != nil && !errors.Is(err, apperrs.ErrNotFound) {
			s.log.WarnContext(ctx, "archive unfilled doc", "import_id", imp.ID, "doc_id", it.NexulID, "error", err)
			continue
		}
		it.State, it.Error = ItemFailed, "the import stopped before it was filled, so it was archived"
		if err := s.repo.Forget(ctx, imp.WorkspaceID, imp.Source, it); err != nil {
			s.log.WarnContext(ctx, "forget unfilled doc", "import_id", imp.ID, "doc_id", it.NexulID, "error", err)
		}
	}
}

func (s *Service) job(imp *Import) Job {
	return Job{
		ImportID: imp.ID, WorkspaceID: imp.WorkspaceID, ProjectID: imp.ProjectID, From: imp.From,
		Credential: imp.Credential, Cursor: imp.Report.Cursor, File: s.uploadPath(imp.WorkspaceID, imp.From),
	}
}

// scan counts what the source holds and plans its people and statuses, then leaves the import ready.
func (s *Service) scan(ctx context.Context, src Source, imp *Import) error {
	job := s.job(imp)
	if job.Cursor != "" {
		job.Scanned = scannedSoFar(imp)
	}
	found, err := src.Scan(ctx, job)
	if err != nil && found.Cursor != "" {
		return s.saveScan(ctx, imp, found, err)
	}
	if err != nil {
		return err
	}
	if found.Tickets > MaxTickets {
		return fmt.Errorf("%w: it holds %d tickets, more than the %d one import takes", apperrs.ErrInvalid, found.Tickets, MaxTickets)
	}
	if found.Docs > MaxDocs {
		return fmt.Errorf("%w: it holds %d docs, more than the %d one import takes", apperrs.ErrInvalid, found.Docs, MaxDocs)
	}
	if found.Messages > MaxMessages {
		return fmt.Errorf("%w: it holds %d messages, more than the %d one import takes", apperrs.ErrInvalid, found.Messages, MaxMessages)
	}
	members, err := s.people.Members(ctx, imp.ProjectID)
	if err != nil {
		return fmt.Errorf("list members: %w", err)
	}
	cols, err := s.board.Columns(ctx, imp.ProjectID)
	if err != nil {
		return fmt.Errorf("list columns: %w", err)
	}
	next := withScan(imp, found)
	next.Report.People = matchPeople(members, found.People)
	next.Report.Statuses = planStatuses(cols, found.Statuses)
	next.State, next.UpdatedAt = StateReady, s.now().UTC()
	if _, err := s.repo.Update(ctx, &next, StateScanning, progressEvent(&next)); err != nil {
		return fmt.Errorf("save scan: %w", err)
	}
	return nil
}

// saveScan keeps what a paused scan found and where it stopped, so the next scan resumes there, and returns why it
// paused.
func (s *Service) saveScan(ctx context.Context, imp *Import, found Scan, cause error) error {
	next := withScan(imp, found)
	next.Report.People = matchPeople(nil, found.People)
	next.Report.Statuses = nil
	for _, ref := range found.Statuses {
		next.Report.Statuses = append(next.Report.Statuses, StatusMatch{StatusRef: ref})
	}
	ok, err := s.repo.Update(ctx, &next, StateScanning)
	if err != nil {
		return fmt.Errorf("save paused scan: %w", err)
	}
	if !ok {
		return errStopped
	}
	return cause
}

// withScan is imp with the counts of found and its cursor, which a finished scan clears so the import starts at the
// beginning.
func withScan(imp *Import, found Scan) Import {
	next := *imp
	next.From = cmp.Or(found.From, imp.From)
	next.Total = found.Tickets + found.Docs + found.Messages
	next.Report.Tickets, next.Report.Comments, next.Report.Docs = found.Tickets, found.Comments, found.Docs
	next.Report.Channels, next.Report.Messages, next.Report.Authors = found.Channels, found.Messages, found.Authors
	next.Report.RelationsSkipped = found.RelationsSkipped
	next.Report.Archived = found.Archived
	next.Report.Cursor = found.Cursor
	return next
}

// scannedSoFar is what a paused scan of imp saved before its cursor.
func scannedSoFar(imp *Import) Scan {
	r := imp.Report
	found := Scan{
		From: imp.From, Tickets: r.Tickets, Comments: r.Comments, Docs: r.Docs, RelationsSkipped: r.RelationsSkipped,
		Archived: r.Archived, Channels: r.Channels, Messages: r.Messages, Authors: r.Authors,
	}
	for _, p := range r.People {
		found.People = append(found.People, p.Person)
	}
	for _, st := range r.Statuses {
		found.Statuses = append(found.Statuses, st.StatusRef)
	}
	return found
}

// write hands the source a sink and completes the import once the source is exhausted.
func (s *Service) write(ctx context.Context, src Source, imp *Import) error {
	members, err := s.people.Members(ctx, imp.ProjectID)
	if err != nil {
		return fmt.Errorf("list members: %w", err)
	}
	cols, err := s.board.Columns(ctx, imp.ProjectID)
	if err != nil {
		return fmt.Errorf("list columns: %w", err)
	}
	k := &sink{s: s, imp: imp, info: src.Info(), members: members, cols: cols}
	s.writing.Store(&imp.ID)
	defer s.writing.Store(nil)
	if err := src.Import(ctx, s.job(imp), k); err != nil {
		return err
	}
	if _, err := s.move(ctx, k.imp, StateImporting, StateCompleted, ""); err != nil {
		if errors.Is(err, apperrs.ErrConflict) {
			return errStopped
		}
		return err
	}
	return nil
}
