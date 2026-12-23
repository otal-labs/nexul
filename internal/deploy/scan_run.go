package deploy

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/imagescan"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/wake"
)

const (
	// scanEvery is how long after a scan the next one is due when no deploy comes first.
	scanEvery = 24 * time.Hour
	// scanAfterDeploy leaves a deploy the time to tidy up, and scanAgain is how long a scan that gave way waits.
	scanAfterDeploy = time.Minute
	scanAgain       = 10 * time.Minute
	// scanIdle is how long the loop sleeps with nothing due that can run; a connecting runner wakes it sooner.
	scanIdle  = time.Hour
	scanRetry = time.Minute
	// scanKeep is how long a finding that is gone is remembered, with its acceptance and that people were told of it.
	scanKeep = 90 * 24 * time.Hour
	// scanDidNotRun and scanReadNothing are all a failed scan's event says: the runner's own words can quote the image, and only the
	// stack's page and its fenced answer carry those.
	scanDidNotRun   = "The scan did not run; the stack says why."
	scanReadNothing = "None of the stack's images could be read; the stack says why for each."
	// scanNamed is how many new findings an event names; it counts them all.
	scanNamed = 5
)

// errNothingRead is a scan that ran and could read no image.
var errNothingRead = errors.New("no image could be read")

// WakeScans wakes the loop: scanning was switched, a scan was asked for or ended, or a runner connected.
func (s *Service) WakeScans() {
	if s.scans == nil {
		return
	}
	select {
	case s.scans.wake <- struct{}{}:
	default:
	}
}

// RunScans scans each stack once a day and after its deploys while scanning is on, one stack at a time on each machine, and
// returns once the scans it started have.
func (s *Service) RunScans(ctx context.Context, logger *slog.Logger) {
	if s.scans == nil {
		return
	}
	var going sync.WaitGroup
	defer going.Wait()
	for {
		wait, err := s.startDueScans(ctx, &going)
		if err != nil && ctx.Err() == nil {
			logger.Warn("start image scans", "error", err)
			wait = scanRetry
		}
		if !wake.Sleep(ctx, wait, s.scans.wake) {
			return
		}
	}
}

// startDueScans starts what is due on every machine that is not scanning, and answers how long until more is.
func (s *Service) startDueScans(ctx context.Context, going *sync.WaitGroup) (time.Duration, error) {
	on, err := s.scans.repo.ScansEnabled(ctx)
	if err != nil || !on {
		return scanIdle, err
	}
	now := s.now().UTC()
	due, err := s.scans.repo.DueScans(ctx, now)
	if err != nil {
		return 0, err
	}
	for _, d := range due {
		if !s.scans.runner.CanScanOn(d.Machine) || !s.scans.begin(d.Machine, d.StackID) {
			continue
		}
		going.Go(func() {
			defer logging.Recover(logging.FromCtx(ctx), "image scan")
			if s.scanDue(ctx, d) {
				s.WakeScans() // the machine is free for the next stack
				return
			}
			if wake.Sleep(ctx, scanRetry, nil) {
				s.WakeScans()
			}
		})
	}
	next, ok, err := s.scans.repo.NextScanDue(ctx, now)
	if err != nil || !ok {
		return scanIdle, err
	}
	return min(max(next.Sub(s.now()), 0), scanIdle), nil
}

// scanDue scans one due stack and frees its machine. False is a scan that could not be kept, after which the next one waits a
// moment: a database that refuses would otherwise be asked again without a pause.
func (s *Service) scanDue(ctx context.Context, d DueScan) (kept bool) {
	defer s.scans.end(d.Machine)
	err := s.scanStack(ctx, d.StackID)
	if err != nil {
		if _, gone := s.stacks.GetByID(ctx, d.StackID); errors.Is(gone, apperrs.ErrNotFound) {
			return true // deleted while it was scanned, so there is nothing to keep
		}
	}
	if err != nil && ctx.Err() == nil {
		logging.FromCtx(ctx).Warn("image scan not kept", "stack_id", d.StackID, "error", err)
	}
	return err == nil
}

func (w *scanWiring) begin(machine, stackID string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, busy := w.running[machine]; busy {
		return false
	}
	w.running[machine] = stackID
	return true
}

// settle ends a machine's scan for whoever looks, before the event that makes them look; the machine stays taken until end.
func (w *scanWiring) settle(machine string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.running[machine] = ""
}

func (w *scanWiring) end(machine string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.running, machine)
}

func (w *scanWiring) scanning(stackID string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, id := range w.running {
		if id == stackID {
			return true
		}
	}
	return false
}

// busyWithAnother reports whether stack's machine is scanning another one.
func (w *scanWiring) busyWithAnother(stack *Stack) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	id := w.running[stack.Machine]
	return id != "" && id != stack.ID
}

// scanStack scans one stack and keeps what came out. The next scan is put off first, so one that keeps failing to be stored is
// not asked of the machine again at once.
func (s *Service) scanStack(ctx context.Context, stackID string) error {
	stack, err := s.stacks.GetByID(ctx, stackID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get stack %s: %w", stackID, err)
	}
	again := s.now().UTC().Add(scanAgain)
	if err := s.scans.repo.SetScanDue(ctx, stackID, again); err != nil {
		return err
	}
	names, err := s.containersToScan(ctx, stack)
	if err != nil || len(names) == 0 {
		return err
	}
	started, err := s.findingsChanged(ctx, stack)
	if err != nil {
		return err
	}
	if err := s.scans.repo.SetScanDue(ctx, stackID, again, started); err != nil {
		return err
	}
	report, interrupted, scanErr := s.scans.runner.ScanImages(ctx, stack.Machine, names)
	s.scans.settle(stack.Machine)
	if ctx.Err() != nil {
		return nil
	}
	if interrupted {
		started.ID = ids.New()
		return s.scans.repo.SetScanDue(ctx, stackID, s.now().UTC().Add(scanAgain), started)
	}
	on, err := s.scans.repo.ScansEnabled(ctx)
	if err != nil || !on {
		return err
	}
	return s.keepScan(ctx, stack, report, scanErr)
}

// containersToScan is the stack's containers on its machine, none while a deploy is about to change them: that deploy, or its
// first one on a machine it moved to, makes the scan due again.
func (s *Service) containersToScan(ctx context.Context, stack *Stack) ([]string, error) {
	moved, err := s.movedFrom(ctx, stack)
	if err != nil {
		return nil, err
	}
	busy, err := s.repo.HasActive(ctx, stack.ID)
	if err != nil {
		return nil, fmt.Errorf("check deploys of stack %s: %w", stack.ID, err)
	}
	if moved != "" || busy {
		return nil, nil
	}
	containers, err := s.services.ListByStack(ctx, stack.ID)
	if err != nil {
		return nil, fmt.Errorf("list services of stack %s: %w", stack.ID, err)
	}
	last, err := s.scans.repo.Scan(ctx, stack.ID)
	if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		return nil, err
	}
	running := make([]string, 0, len(containers))
	for _, c := range containers {
		if c.ContainerName != "" {
			running = append(running, c.ContainerName)
		}
	}
	names := scanOrder(running, last.Images)
	return names[:min(len(names), imagescan.MaxContainers)], nil
}

// scanOrder puts the containers the last scan had no time for first, in the order it left them, so a stack too big for one scan
// gets round.
func scanOrder(running []string, last []imagescan.Image) []string {
	var names []string
	for _, im := range last {
		for _, name := range im.Containers {
			if im.NotReached && slices.Contains(running, name) && !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	for _, name := range running {
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

// nameUnread gives each container the runner could not look at the image it was last known to run, from the scan before or from
// its deploy, so that image's findings stay. known is false when one has neither.
func (s *Service) nameUnread(ctx context.Context, stackID string, images, last []imagescan.Image) (known bool, err error) {
	if !slices.ContainsFunc(images, unnamed) {
		return true, nil
	}
	containers, err := s.services.ListByStack(ctx, stackID)
	if err != nil {
		return false, fmt.Errorf("list services of stack %s: %w", stackID, err)
	}
	refs := map[string]string{}
	for _, c := range containers {
		refs[c.ContainerName] = c.Image
	}
	for _, im := range last {
		for _, name := range im.Containers {
			refs[name] = im.Ref
		}
	}
	known = true
	for i := range images {
		if im := &images[i]; unnamed(*im) && len(im.Containers) > 0 {
			im.Ref = refs[im.Containers[0]]
			im.Image = imagescan.Name(im.Ref)
		}
		known = known && !unnamed(images[i])
	}
	return known, nil
}

func unnamed(im imagescan.Image) bool { return im.Image == "" }

// keepScan stores a scan that ended and publishes its end. A scan that failed, and an image that could not be read, leave the
// findings from before as they are: no answer is not a clean one.
func (s *Service) keepScan(ctx context.Context, stack *Stack, r imagescan.Report, failed error) error {
	now := s.now().UTC()
	rec, err := s.scans.repo.Scan(ctx, stack.ID)
	if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		return err
	}
	known, err := s.nameUnread(ctx, stack.ID, r.Images, rec.Images)
	if err != nil {
		return err
	}
	rec.EndedAt, rec.DueAt, rec.Error = &now, now.Add(scanEvery), ""
	reason := ""
	if failed != nil {
		rec.Error, reason = imagescan.Text(failed.Error()), scanDidNotRun
	}
	if failed == nil {
		// Kept also when none was read: it says why, and where the next scan goes on.
		rec.Images = r.Images
	}
	if failed == nil && allUnread(r.Images) {
		failed = errNothingRead
		rec.Error, reason = scanReadNothing, scanReadNothing
	}
	if failed == nil {
		rec.ScannedAt, rec.ListBuiltAt, rec.ListNote, rec.LeftOut = &now, &r.ListBuiltAt, r.ListNote, r.LeftOut
	}
	place, err := s.checkPlace(ctx, stack)
	if err != nil {
		return err
	}
	evt := ScanCompletedEvent{WorkspaceID: place.WorkspaceID, ProjectID: stack.ProjectID, StackID: stack.ID, StackName: stack.Name, Status: ScanSucceeded, Error: reason}
	return s.scans.repo.SaveScan(ctx, stack.ID, rec, now.Add(-scanKeep), func(kept []*Finding) ([]*Finding, []eventbus.OutboxEvent) {
		if failed != nil {
			evt.Status = ScanFailed
			return nil, []eventbus.OutboxEvent{{ID: ids.New(), Topic: TopicScanCompleted, Payload: evt}}
		}
		changed := mergeFindings(kept, r.Findings, goneFrom(r.Images, known), now)
		evt.count(kept, changed, now)
		return changed, []eventbus.OutboxEvent{{ID: ids.New(), Topic: TopicScanCompleted, Payload: evt}}
	})
}

// goneFrom says whether an image's findings are gone when the scan did not find them: not while the image was not read, nor any
// image's this scan did not see while a container's image is not known.
func goneFrom(images []imagescan.Image, known bool) func(image string) bool {
	read, unread := map[string]bool{}, map[string]bool{}
	for _, im := range images {
		if im.Error != "" {
			unread[im.Image] = true
			continue
		}
		read[im.Image] = true
	}
	return func(image string) bool { return !unread[image] && (known || read[image]) }
}

func allUnread(images []imagescan.Image) bool {
	for _, im := range images {
		if im.Error == "" {
			return false
		}
	}
	return true
}

// mergeFindings is what a scan changes in what is kept of a stack: what it found, and what it no longer did in an image it
// could read. A fixable critical finding nobody accepted or heard of is marked as told, which the scan's event then does.
func mergeFindings(kept []*Finding, found []imagescan.Finding, gone func(image string) bool, now time.Time) []*Finding {
	byKey := make(map[imagescan.Key]*Finding, len(kept))
	for _, k := range kept {
		byKey[k.Key()] = k
	}
	changed := make([]*Finding, 0, len(found))
	for _, f := range found {
		row := &Finding{RowID: ids.New(), FirstSeenAt: now}
		if was := byKey[f.Key()]; was != nil {
			again := *was
			row = &again
			delete(byKey, f.Key())
		}
		row.Finding, row.LastSeenAt, row.Gone = f, now, false
		if row.ToldAt == nil && row.Accepted == nil && f.Severity == imagescan.Critical && f.Fixed != "" {
			row.ToldAt = &now
		}
		changed = append(changed, row)
	}
	for _, k := range byKey {
		if k.Gone || !gone(k.Image) {
			continue
		}
		left := *k
		left.Gone = true
		changed = append(changed, &left)
	}
	return changed
}

// count fills in what the stack has now, of what is kept and what the scan changed of it.
func (e *ScanCompletedEvent) count(kept, changed []*Finding, now time.Time) {
	rows := make(map[imagescan.Key]*Finding, len(kept)+len(changed))
	for _, f := range append(append([]*Finding{}, kept...), changed...) {
		rows[f.Key()] = f
	}
	for _, f := range rows {
		if f.Gone || f.Accepted != nil {
			continue
		}
		e.Open++
		if f.Fixed != "" {
			e.Fixable++
		}
		if f.Severity == imagescan.Critical {
			e.Critical++
		}
	}
	for _, f := range changed {
		if f.ToldAt == nil || !f.ToldAt.Equal(now) {
			continue
		}
		e.NewCritical++
		if len(e.NewCriticalIDs) < scanNamed {
			e.NewCriticalIDs = append(e.NewCriticalIDs, f.ID)
		}
	}
}

// scanAfter makes the stack's scan due once its deploy is through, best-effort: the daily one finds it otherwise.
func (s *Service) scanAfter(ctx context.Context, deployID string) {
	if s.scans == nil {
		return
	}
	on, err := s.scans.repo.ScansEnabled(ctx)
	if err == nil && !on {
		return
	}
	d, derr := s.repo.GetByID(ctx, deployID)
	if err = errors.Join(err, derr); err == nil {
		err = s.scans.repo.SetScanDue(ctx, d.StackID, s.now().UTC().Add(scanAfterDeploy))
	}
	if err != nil {
		logging.FromCtx(ctx).Warn("scan after deploy not planned", "deploy_id", deployID, "error", err)
		return
	}
	s.WakeScans()
}
