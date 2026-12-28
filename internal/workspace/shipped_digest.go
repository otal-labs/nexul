package workspace

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/wake"
)

const (
	// shippedRetry is how soon a pass that failed runs again.
	shippedRetry = 5 * time.Minute
	// shippedIdle is the wait with nobody subscribed; turning the digest on is a commit that wakes the loop sooner.
	shippedIdle = 7 * 24 * time.Hour
)

// ShippedReader is someone who turned the weekly digest on: the timezone their week ends in, and the end of the last
// week filed for them.
type ShippedReader struct {
	UserID      string
	Timezone    string
	SentThrough time.Time
}

// ShippedDigestRepo keeps who gets the weekly digest and counts what shipped for each of them.
type ShippedDigestRepo interface {
	ShippedCounts(ctx context.Context, ticketProjects, deployProjects []string, stacks permissions.StackReach, w ShippedWindow) (map[string]ShippedCount, error)
	ShippedDigestOn(ctx context.Context, userID string) (bool, error)
	// SetShippedDigest turns it on, keeping the week already filed, or off, forgetting it, and writes ev in the same transaction.
	SetShippedDigest(ctx context.Context, userID string, on bool, ev eventbus.OutboxEvent) error
	ShippedDigestReaders(ctx context.Context) ([]ShippedReader, error)
	MarkShippedDigest(ctx context.Context, userID string, through time.Time) error
}

// WithShippedDigest wires the weekly what-shipped notice; without it the switch is refused.
func (s *NotificationService) WithShippedDigest(repo ShippedDigestRepo, stacks ShippedStacks) *NotificationService {
	s.digests, s.stacks = repo, stacks
	return s
}

// ShippedDigestOn reports whether userID gets the weekly digest.
func (s *NotificationService) ShippedDigestOn(ctx context.Context, userID string) (bool, error) {
	if s.digests == nil {
		return false, nil
	}
	return s.digests.ShippedDigestOn(ctx, userID)
}

// SetShippedDigest turns userID's own weekly digest on or off; the first one filed is the week that ended last.
func (s *NotificationService) SetShippedDigest(ctx context.Context, userID string, on bool) error {
	if s.digests == nil {
		return fmt.Errorf("%w: this server keeps no digest", apperrs.ErrInvalid)
	}
	ev := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicShippedDigestChanged, Payload: ShippedDigestChangedEvent{UserID: userID, On: on}}
	return s.digests.SetShippedDigest(ctx, userID, on, ev)
}

// RunShippedDigestLoop files each subscriber's weekly digest once their week ends, sleeping until the next one does or a
// commit turns someone on, until ctx ends.
func (s *NotificationService) RunShippedDigestLoop(ctx context.Context, commits func() <-chan struct{}, logger *slog.Logger) {
	for {
		committed := commits()
		wait, err := s.FileShippedDigests(ctx)
		if err != nil {
			logger.Error("file shipped digests", "error", err)
			wait = shippedRetry
		}
		if !wake.Sleep(ctx, max(wait, 0), committed) {
			return
		}
	}
}

// FileShippedDigests files the week that ended last for everyone not yet given it and returns how long until the next
// week ends. A server that was down files only the latest week, never a backlog.
// shortcut: three access reads and two counts per subscriber each week, fine while few subscribe; batch the reach if
// thousands do.
func (s *NotificationService) FileShippedDigests(ctx context.Context) (time.Duration, error) {
	if s.digests == nil {
		return shippedIdle, nil
	}
	readers, err := s.digests.ShippedDigestReaders(ctx)
	if err != nil {
		return 0, fmt.Errorf("shipped digest readers: %w", err)
	}
	now := s.now().UTC()
	next := now.Add(shippedIdle)
	for _, r := range readers {
		end := weekEnd(now, r.Timezone)
		if w, due := shippedWeek(end, r.SentThrough); due {
			if err := s.fileShippedDigest(ctx, r, w); err != nil {
				return 0, err
			}
		}
		next = wake.Earlier(next, end.AddDate(0, 0, 7).UTC())
	}
	return next.Sub(now), nil
}

// zoneShift is more than a move between any two timezones shifts the end of a week.
const zoneShift = 48 * time.Hour

// shippedWeek is the week ending at end still to file after sentThrough. A timezone moved a few hours west ends the
// same week a little later, which is not a new week; the next one then starts where the last ended, as one partly filed
// does, so the hours in between are in it. Someone behind by more than that gets the latest week alone.
func shippedWeek(end, sentThrough time.Time) (ShippedWindow, bool) {
	if end.Sub(sentThrough) <= zoneShift {
		return ShippedWindow{}, false
	}
	since := end.AddDate(0, 0, -7)
	if sentThrough.After(since.Add(-zoneShift)) {
		since = sentThrough
	}
	return ShippedWindow{Since: since.UTC(), Until: end.UTC()}, true
}

// fileShippedDigest files one notice per project where something r may read shipped over w, counted as them at
// send time, then marks the week filed; a week with nothing files nothing.
func (s *NotificationService) fileShippedDigest(ctx context.Context, r ShippedReader, w ShippedWindow) error {
	counts, err := s.shippedCounts(ctx, r.UserID, w)
	if err != nil {
		return err
	}
	projectIDs := make([]string, 0, len(counts))
	for id, c := range counts {
		if c.Tickets+c.Deploys > 0 {
			projectIDs = append(projectIDs, id)
		}
	}
	slices.Sort(projectIDs)
	for _, id := range projectIDs {
		if err := s.fileShippedNotice(ctx, r, id, counts[id], w); err != nil {
			return err
		}
	}
	return s.digests.MarkShippedDigest(ctx, r.UserID, w.Until)
}

// shippedCounts reads what userID may read: tickets where they hold tickets:read, deploys of the stacks they hold
// deploys:read on, in projects they can open.
func (s *NotificationService) shippedCounts(ctx context.Context, userID string, w ShippedWindow) (map[string]ShippedCount, error) {
	if s.access == nil || s.stacks == nil {
		return nil, nil
	}
	_, ticketProjects, err := s.access.ProjectsAnywhere(ctx, userID, permissions.TicketsRead)
	if err != nil {
		return nil, fmt.Errorf("ticket reach of %s: %w", userID, err)
	}
	_, openProjects, err := s.access.ProjectsAnywhere(ctx, userID, permissions.Member)
	if err != nil {
		return nil, fmt.Errorf("project reach of %s: %w", userID, err)
	}
	stacks, _, err := s.stacks.CallerStacks(identity.WithActor(ctx, identity.Actor{ID: userID}), "", permissions.DeploysRead)
	if err != nil {
		return nil, fmt.Errorf("deploy reach of %s: %w", userID, err)
	}
	return s.digests.ShippedCounts(ctx, ticketProjects, openProjects, stacks, w)
}

// fileShippedNotice's id names the week, so a pass run again after a restart files nothing more; it is dated the end
// of the days it covers and carries their start, which is how the inbox reads the same days back.
func (s *NotificationService) fileShippedNotice(ctx context.Context, r ShippedReader, projectID string, c ShippedCount, w ShippedWindow) error {
	p, err := s.projects.Get(ctx, projectID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("project of shipped digest %s: %w", projectID, err)
	}
	n := notice{subjectType: SubjectShipped, subjectID: projectID, subjectTitle: shippedTitle(p.Name, c, w, zoneOf(r.Timezone)), workspaceID: p.WorkspaceID, projectID: projectID}
	row := n.row("shipped:"+strconv.FormatInt(w.Until.Unix(), 10)+":"+projectID, r.UserID, KindShippedDigest, w.Until)
	row.CoversSince = &w.Since
	return s.create(ctx, n, []*Notification{row})
}

// shippedTitle counts only, never a ticket's title: a notice title can be mailed and pushed beyond the instance.
func shippedTitle(project string, c ShippedCount, w ShippedWindow, loc *time.Location) string {
	var parts []string
	if c.Tickets > 0 {
		parts = append(parts, plural(c.Tickets, "ticket"))
	}
	if c.Deploys > 0 {
		parts = append(parts, plural(c.Deploys, "deploy"))
	}
	days := "last week"
	// No dates in it: the title is kept, and the reader may open it in another timezone than it was filed in.
	if w.Since.Before(w.Until.In(loc).AddDate(0, 0, -ShippedDefaultDays)) {
		days = "since your last digest"
	}
	return "Shipped in " + project + " " + days + ": " + strings.Join(parts, ", ")
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}

// zoneOf is timezone, UTC when it is empty or unknown.
func zoneOf(timezone string) *time.Location {
	loc, err := time.LoadLocation(timezone)
	if timezone == "" || err != nil {
		return time.UTC
	}
	return loc
}

// weekEnd is the most recent Monday 00:00 at or before now in timezone.
func weekEnd(now time.Time, timezone string) time.Time {
	loc := zoneOf(timezone)
	t := now.In(loc)
	back := (int(t.Weekday()) + 6) % 7
	return time.Date(t.Year(), t.Month(), t.Day()-back, 0, 0, 0, 0, loc)
}
