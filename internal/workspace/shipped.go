package workspace

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

const (
	// ShippedDefaultDays is the window a digest reads when none is named.
	ShippedDefaultDays = 7
	// shippedMaxSpan bounds a window, so one read never walks a project's whole history.
	shippedMaxSpan = 92 * 24 * time.Hour
	// shippedLimit is how many rows of each section a digest carries; the totals count the rest.
	shippedLimit = 50
)

// Shipped is what shipped in one project over [Since, Until), as far as the reader may read: the tickets that were
// finished by a merged pull request or moved into a done column, and the deploys of its stacks that ended.
type Shipped struct {
	ProjectID    string          `json:"project_id"`
	Since        time.Time       `json:"since"`
	Until        time.Time       `json:"until"`
	Tickets      []ShippedTicket `json:"tickets"`
	TicketsTotal int             `json:"tickets_total"`
	Deploys      []ShippedDeploy `json:"deploys"`
	DeploysTotal int             `json:"deploys_total"`
}

// ShippedTicket is a ticket that shipped, with the pull requests linked to it.
type ShippedTicket struct {
	ID           string      `json:"id"`
	Key          string      `json:"key"`
	Number       int         `json:"number"`
	Title        string      `json:"title"`
	ShippedAt    time.Time   `json:"shipped_at"`
	PullRequests []ShippedPR `json:"pull_requests"`
}

// ShippedPR is a pull request linked to a shipped ticket; State is open, merged or closed.
type ShippedPR struct {
	Owner  string `json:"owner"`
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Title  string `json:"title"`
	State  string `json:"state"`
}

// ShippedDeploy is a deploy of one of the project's stacks that ended healthy or failed, with the commit it built.
type ShippedDeploy struct {
	ID        string    `json:"id"`
	StackID   string    `json:"stack_id"`
	StackName string    `json:"stack_name"`
	Status    string    `json:"status"`
	Ref       string    `json:"ref"`
	CommitSHA string    `json:"commit_sha"`
	At        time.Time `json:"at"`
	ProjectID string    `json:"-"`
}

// ShippedWindow is a digest's [Since, Until).
type ShippedWindow struct {
	Since time.Time
	Until time.Time
}

// ShippedCount is how much shipped in one project.
type ShippedCount struct {
	Tickets int
	Deploys int
}

// ShippedRepo reads what shipped, filtered in SQL to the projects and stacks a reader may read (ADR 0140).
type ShippedRepo interface {
	ShippedTickets(ctx context.Context, projectIDs []string, w ShippedWindow, limit int) ([]ShippedTicket, error)
	ShippedDeploys(ctx context.Context, projectIDs []string, stacks permissions.StackReach, w ShippedWindow, limit int) ([]ShippedDeploy, error)
	// ShippedCounts counts both sections per project: tickets in ticketProjects, deploys of stacks in deployProjects.
	ShippedCounts(ctx context.Context, ticketProjects, deployProjects []string, stacks permissions.StackReach, w ShippedWindow) (map[string]ShippedCount, error)
}

// ShippedStacks is which stacks' deploys the caller on ctx may read, adapted from access (ADR 0017); all is true for a
// caller every check passes.
type ShippedStacks interface {
	CallerStacks(ctx context.Context, workspaceID string, action permissions.Action) (reach permissions.StackReach, all bool, err error)
}

// SetShipped wires the reads a digest is made of; without them Shipped is refused.
func (s *Service) SetShipped(repo ShippedRepo, stacks ShippedStacks) {
	s.shipped, s.shippedStacks = repo, stacks
}

// ShippedWindowOf reads since and until as RFC 3339 times or YYYY-MM-DD dates; empty until is now and empty since
// ShippedDefaultDays before until.
func ShippedWindowOf(since, until string, now time.Time) (ShippedWindow, error) {
	w := ShippedWindow{Until: now.UTC()}
	if until != "" {
		at, err := parseShippedTime(until)
		if err != nil {
			return w, fmt.Errorf("%w: until %q is not a date such as 2026-12-07 or a time such as 2026-12-07T09:00:00Z", apperrs.ErrInvalid, until)
		}
		w.Until = at
	}
	w.Since = w.Until.AddDate(0, 0, -ShippedDefaultDays)
	if since != "" {
		at, err := parseShippedTime(since)
		if err != nil {
			return w, fmt.Errorf("%w: since %q is not a date such as 2026-12-01 or a time such as 2026-12-01T09:00:00Z", apperrs.ErrInvalid, since)
		}
		w.Since = at
	}
	if !w.Since.Before(w.Until) {
		return w, fmt.Errorf("%w: since must be before until", apperrs.ErrInvalid)
	}
	if w.Until.Sub(w.Since) > shippedMaxSpan {
		return w, fmt.Errorf("%w: a digest covers at most 92 days; narrow since or until", apperrs.ErrInvalid)
	}
	return w, nil
}

func parseShippedTime(v string) (time.Time, error) {
	if at, err := time.Parse(time.RFC3339, v); err == nil {
		return at.UTC(), nil
	}
	return time.Parse(time.DateOnly, v)
}

// Shipped is what shipped in projectID over w for the caller: tickets only where they hold tickets:read, deploys only of
// the stacks they hold deploys:read on. A project they cannot open is not found.
func (s *Service) Shipped(ctx context.Context, projectID string, w ShippedWindow) (*Shipped, error) {
	if s.shipped == nil {
		return nil, fmt.Errorf("%w: this server keeps no digest", apperrs.ErrInvalid)
	}
	p, err := s.Get(ctx, projectID)
	if err != nil {
		return nil, err
	}
	out := &Shipped{ProjectID: p.ID, Since: w.Since, Until: w.Until, Tickets: []ShippedTicket{}, Deploys: []ShippedDeploy{}}
	var ticketProjects []string
	err = s.requireOn(ctx, p.ID, permissions.TicketsRead)
	if err == nil {
		ticketProjects = []string{p.ID}
	}
	if err != nil && !errors.Is(err, apperrs.ErrForbidden) {
		return nil, err
	}
	stacks, err := s.stacksFor(ctx, p)
	if err != nil {
		return nil, err
	}
	counts, err := s.shipped.ShippedCounts(ctx, ticketProjects, []string{p.ID}, stacks, w)
	if err != nil {
		return nil, err
	}
	out.TicketsTotal, out.DeploysTotal = counts[p.ID].Tickets, counts[p.ID].Deploys
	if out.TicketsTotal > 0 {
		if out.Tickets, err = s.shipped.ShippedTickets(ctx, ticketProjects, w, shippedLimit); err != nil {
			return nil, err
		}
	}
	for i := range out.Tickets {
		if p.Prefix != "" {
			out.Tickets[i].Key = p.Prefix + "-" + strconv.Itoa(out.Tickets[i].Number)
		}
	}
	if out.DeploysTotal > 0 {
		if out.Deploys, err = s.shipped.ShippedDeploys(ctx, []string{p.ID}, stacks, w, shippedLimit); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// stacksFor is the caller's deploy reach in p's workspace; a caller every check passes reads every stack of p.
func (s *Service) stacksFor(ctx context.Context, p *Project) (permissions.StackReach, error) {
	if s.shippedStacks == nil {
		return permissions.StackReach{}, nil
	}
	reach, all, err := s.shippedStacks.CallerStacks(ctx, p.WorkspaceID, permissions.DeploysRead)
	if err != nil {
		return permissions.StackReach{}, fmt.Errorf("deploy reach: %w", err)
	}
	if all {
		return permissions.StackReach{ProjectIDs: []string{p.ID}}, nil
	}
	return reach, nil
}
