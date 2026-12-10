package deploy

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// Episode kinds: a service outage, or a stack's error-rate episode (ADR 0247).
const (
	EpisodeKindOutage    = "outage"
	EpisodeKindErrorRate = "error_rate"
)

// Timeline line kinds, each read from the record named in its id.
const (
	LineOpened    = "opened"
	LineRecovered = "recovered"
	LineSuspect   = "suspect"
	LineDeploy    = "deploy"
	LineTicket    = "ticket"
	LineComment   = "comment"
	LineRun       = "run"
	LineError     = "error"
	LineLesson    = "lesson"
	LineSent      = "sent"
)

const (
	// episodePage is how many timeline lines one read returns.
	episodePage = 50
	// episodeFollowUp is how long after recovery the timeline still gathers runs, comments and deploys.
	episodeFollowUp = time.Hour
	// lastKey sorts after every record id, so a first page takes every line at its newest second.
	lastKey = "~"
)

// Episode is one stretch of a stack failing, read from the record that already holds it: exactly one of Outage and
// ErrorRate is set. Nothing about an episode is stored beyond that record (ADR 0247).
type Episode struct {
	Kind      string            `json:"kind"`
	Outage    *Outage           `json:"outage,omitempty"`
	ErrorRate *ErrorRateEpisode `json:"error_rate,omitempty"`
}

func (e *Episode) id() string {
	if e.Outage != nil {
		return e.Outage.ID
	}
	return e.ErrorRate.ID
}

func (e *Episode) stackID() string {
	if e.Outage != nil {
		return e.Outage.StackID
	}
	return e.ErrorRate.StackID
}

func (e *Episode) span() (time.Time, *time.Time) {
	if e.Outage != nil {
		return e.Outage.StartedAt, e.Outage.EndedAt
	}
	return e.ErrorRate.StartedAt, e.ErrorRate.EndedAt
}

// subject is the crash ticket key the episode files under: its service, or the stack's error-rate subject.
func (e *Episode) subject() string {
	if e.Outage != nil {
		return e.Outage.Service
	}
	return errorRateSubject
}

// EpisodeTicket is the crash ticket an episode filed or commented on.
type EpisodeTicket struct {
	ID        string    `json:"id"`
	Key       string    `json:"key"`
	Title     string    `json:"title"`
	Done      bool      `json:"done"`
	CreatedAt time.Time `json:"created_at"`
}

// EpisodeLine is one thing that happened during an episode. ID is the record it comes from (a deploy, ticket, message,
// trail, error group, memory proposal or notification send), so a client links to it.
type EpisodeLine struct {
	At      time.Time `json:"at"`
	Kind    string    `json:"kind"`
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	Detail  string    `json:"detail,omitempty"`
	Status  string    `json:"status,omitempty"`
	ActorID string    `json:"actor_id,omitempty"`
	// Key orders lines that share a second; Run is a run's owner, which decides who reads it.
	Key string    `json:"-"`
	Run *RunOwner `json:"-"`
}

// RunOwner is who a play run belongs to, which decides who may read it.
type RunOwner struct {
	WorkspaceID, ProjectID, PlayID, StarterID string
}

// EpisodeTimeline is an episode as one reader may see it: its record, its ticket, the last deploy before it, and one
// page of what happened, newest first. Before is the cursor for the older page, "" at the end.
type EpisodeTimeline struct {
	Episode   *Episode       `json:"episode"`
	StackID   string         `json:"stack_id"`
	StackName string         `json:"stack_name"`
	Ticket    *EpisodeTicket `json:"ticket,omitempty"`
	Suspect   *Deploy        `json:"suspect,omitempty"`
	Lines     []EpisodeLine  `json:"lines"`
	Before    string         `json:"before,omitempty"`
	// Partial is true when some of the episode is in places the reader can't open.
	Partial bool `json:"partial"`
}

// EpisodeQuery names the sources one timeline page reads: Stack for the stack's deploys, runs and errors, TicketID for
// its comments, SendsWorkspace for the notification sends; each empty or false source is left unread.
type EpisodeQuery struct {
	StackID        string
	Stack          bool
	TicketID       string
	SendsWorkspace string
	Since, Until   time.Time
	BeforeKey      string
	Limit          int
}

// EpisodeRepo reads episodes and the records that make up their timelines.
type EpisodeRepo interface {
	// Get finds an outage or error-rate episode by id, ErrNotFound when neither holds it.
	Get(ctx context.Context, id string) (*Episode, error)
	// CrashTicket is the stack subject's linked ticket, ErrNotFound when there is none.
	CrashTicket(ctx context.Context, stackID, subject string) (*EpisodeTicket, error)
	// Lines reads up to q.Limit lines from each source q names, at or after Since and before (Until, BeforeKey).
	Lines(ctx context.Context, q EpisodeQuery) ([]EpisodeLine, error)
	// Lesson is the memory proposal drawn from the ticket, ErrNotFound when none was.
	Lesson(ctx context.Context, ticketID string) (*EpisodeLine, error)
}

// RunAccess answers which play runs the caller may read (the plays domain, ADR 0017).
type RunAccess interface {
	Readable(ctx context.Context, runs map[string]RunOwner) map[string]bool
}

// SetEpisodes wires episode reads; unset, no episode is found.
func (s *Service) SetEpisodes(repo EpisodeRepo, runs RunAccess) { s.episodes, s.runAccess = repo, runs }

// episodeSight is which of an episode's sources the caller may open.
type episodeSight struct {
	stack, ticket, sends, lesson bool
	workspaceID                  string
}

// EpisodeTimeline is one page of an episode of stackID, newest first, older than before (a cursor from the last page,
// "" for the newest). Each source shows only to a caller who may open it at its source: the stack's own records need
// stacks:read, the ticket and its comments tickets:read, the sends destinations:read, the lesson memories:write, and a
// run whoever reads that run; a caller who may open none of them gets not found.
func (s *Service) EpisodeTimeline(ctx context.Context, stackID, episodeID, before string) (*EpisodeTimeline, error) {
	if s.episodes == nil {
		return nil, fmt.Errorf("%w: episode %s", apperrs.ErrNotFound, episodeID)
	}
	beforeAt, beforeKey, err := parseEpisodeCursor(before)
	if err != nil {
		return nil, err
	}
	ep, stack, err := s.episodeOf(ctx, stackID, episodeID)
	if err != nil {
		return nil, err
	}
	sight, err := s.episodeSight(ctx, stack)
	if err != nil {
		return nil, err
	}
	_, end := ep.span()
	until := s.now().UTC()
	if end != nil {
		until = end.Add(episodeFollowUp)
	}
	ticket, err := s.episodeTicket(ctx, sight, ep, until)
	if err != nil {
		return nil, err
	}
	if !sight.stack && ticket == nil {
		return nil, fmt.Errorf("%w: episode %s", apperrs.ErrNotFound, episodeID)
	}
	out := &EpisodeTimeline{Episode: ep, StackID: stack.ID, StackName: stack.Name, Ticket: ticket, Partial: !sight.stack || (stack.ProjectID != "" && !sight.ticket)}
	if err := s.fillTimeline(ctx, out, sight, until, beforeAt, beforeKey); err != nil {
		return nil, fmt.Errorf("read timeline of episode %s: %w", episodeID, err)
	}
	return out, nil
}

// fillTimeline reads the page of out's lines before the cursor, from the sources sight opens.
func (s *Service) fillTimeline(ctx context.Context, out *EpisodeTimeline, sight episodeSight, until, beforeAt time.Time, beforeKey string) error {
	start, _ := out.Episode.span()
	lines, err := s.episodeExtras(ctx, sight, out, start)
	if err != nil {
		return err
	}
	q := EpisodeQuery{StackID: out.StackID, Stack: sight.stack, Since: start, Until: until, BeforeKey: lastKey, Limit: episodePage + 1}
	if !beforeAt.IsZero() && beforeAt.Before(until) {
		q.Until, q.BeforeKey = beforeAt, beforeKey
	}
	if out.Ticket != nil {
		q.TicketID = out.Ticket.ID
	}
	if sight.sends {
		q.SendsWorkspace = sight.workspaceID
	}
	listed, err := s.episodes.Lines(ctx, q)
	if err != nil {
		return err
	}
	page, next := pageLines(append(lines, listed...), beforeAt, beforeKey)
	page, hidden := s.readableRuns(ctx, page)
	out.Lines, out.Before, out.Partial = page, next, out.Partial || hidden > 0
	return nil
}

// episodeOf loads an episode of stackID and its stack, unchecked; an episode of another stack is not found.
func (s *Service) episodeOf(ctx context.Context, stackID, episodeID string) (*Episode, *Stack, error) {
	ep, err := s.episodes.Get(ctx, strings.TrimSpace(episodeID))
	if err != nil {
		return nil, nil, err
	}
	if ep.stackID() != strings.TrimSpace(stackID) {
		return nil, nil, fmt.Errorf("%w: episode %s", apperrs.ErrNotFound, episodeID)
	}
	stack, err := s.stacks.GetByID(ctx, ep.stackID())
	if err != nil {
		return nil, nil, fmt.Errorf("get stack %s: %w", stackID, err)
	}
	return ep, stack, nil
}

func (s *Service) episodeSight(ctx context.Context, stack *Stack) (episodeSight, error) {
	var sight episodeSight
	var err error
	if sight.stack, err = allowed(s.requireStack(ctx, stack, permissions.StacksRead)); err != nil || stack.ProjectID == "" {
		return sight, err
	}
	if sight.ticket, err = allowed(s.requireIn(ctx, stack.ProjectID, permissions.TicketsRead)); err != nil {
		return sight, err
	}
	if sight.lesson, err = allowed(s.requireIn(ctx, stack.ProjectID, permissions.MemoriesWrite)); err != nil {
		return sight, err
	}
	if sight.sends, err = allowed(s.requireIn(ctx, stack.ProjectID, permissions.DestinationsRead)); err != nil || !sight.sends || !sight.stack {
		sight.sends = sight.sends && sight.stack
		return sight, err
	}
	sight.workspaceID, err = s.projects.WorkspaceOf(ctx, stack.ProjectID)
	return sight, err
}

// allowed reads a permission check as yes or no, and passes on any failure that is not a refusal.
func allowed(err error) (bool, error) {
	if err == nil {
		return true, nil
	}
	if permissions.Refused(err) || errors.Is(err, apperrs.ErrNotFound) {
		return false, nil
	}
	return false, err
}

// episodeTicket is the subject's crash ticket when the caller reads tickets there and it was filed by the episode's end:
// one filed later belongs to a later episode.
func (s *Service) episodeTicket(ctx context.Context, sight episodeSight, ep *Episode, until time.Time) (*EpisodeTicket, error) {
	if !sight.ticket {
		return nil, nil
	}
	t, err := s.episodes.CrashTicket(ctx, ep.stackID(), ep.subject())
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get crash ticket of episode %s: %w", ep.id(), err)
	}
	if t.CreatedAt.After(until) {
		return nil, nil
	}
	return t, nil
}

func (s *Service) suspectDeploy(ctx context.Context, stackID string, at time.Time) (*Deploy, error) {
	d, err := s.repo.HealthyAt(ctx, stackID, at)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, nil
	}
	return d, err
}

// episodeExtras is every line that is not a list: the episode's own opening and recovery, the deploy live before it
// (which also heads out as the suspect), the ticket's own line and the lesson drawn from it.
func (s *Service) episodeExtras(ctx context.Context, sight episodeSight, out *EpisodeTimeline, start time.Time) ([]EpisodeLine, error) {
	lines := episodePoints(out.Episode)
	if sight.stack {
		var err error
		if out.Suspect, err = s.suspectDeploy(ctx, out.StackID, start); err != nil {
			return nil, err
		}
		lines = append(lines, suspectLine(out.Suspect)...)
	}
	ticket := out.Ticket
	if ticket == nil {
		return lines, nil
	}
	lines = append(lines, EpisodeLine{At: ticket.CreatedAt, Kind: LineTicket, ID: ticket.ID, Title: ticket.Title, Detail: ticket.Key, Key: "ticket:" + ticket.ID})
	if !sight.lesson {
		return lines, nil
	}
	lesson, err := s.episodes.Lesson(ctx, ticket.ID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return lines, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get lesson of ticket %s: %w", ticket.ID, err)
	}
	lesson.Key = "lesson:" + lesson.ID
	return append(lines, *lesson), nil
}

// episodePoints are the episode's own opening and recovery, described from its record.
func episodePoints(ep *Episode) []EpisodeLine {
	start, end := ep.span()
	opened := EpisodeLine{At: start, Kind: LineOpened, ID: ep.id(), Key: "opened:" + ep.id()}
	if ep.Outage != nil {
		opened.Title = ep.Outage.Service + " went down"
		opened.Detail = crashReason(OutageEvent{ExitCode: ep.Outage.ExitCode, OOM: ep.Outage.OOM})
	}
	if ep.ErrorRate != nil {
		opened.Title = "5xx over " + percentText(ep.ErrorRate.LimitPercent)
		opened.Detail = fmt.Sprintf("worst window %s (%d of %d)", percentText(ep.ErrorRate.PeakPercent), ep.ErrorRate.Errors, ep.ErrorRate.Requests)
	}
	if end == nil {
		return []EpisodeLine{opened}
	}
	return []EpisodeLine{opened, {At: *end, Kind: LineRecovered, ID: ep.id(), Title: "Recovered", Key: "recovered:" + ep.id()}}
}

func suspectLine(d *Deploy) []EpisodeLine {
	if d == nil {
		return nil
	}
	return []EpisodeLine{{At: d.UpdatedAt, Kind: LineSuspect, ID: d.ID, Title: d.Ref, Detail: d.Commit, Status: string(d.Status), Key: "suspect:" + d.ID}}
}

// pageLines keeps the lines before the cursor, newest first, cut at one page, and the cursor of the page after it.
func pageLines(lines []EpisodeLine, beforeAt time.Time, beforeKey string) ([]EpisodeLine, string) {
	if !beforeAt.IsZero() {
		lines = slices.DeleteFunc(lines, func(l EpisodeLine) bool {
			return l.At.Unix() > beforeAt.Unix() || (l.At.Unix() == beforeAt.Unix() && l.Key >= beforeKey)
		})
	}
	slices.SortFunc(lines, func(a, b EpisodeLine) int {
		return cmp.Or(cmp.Compare(b.At.Unix(), a.At.Unix()), strings.Compare(b.Key, a.Key))
	})
	if len(lines) <= episodePage {
		return lines, ""
	}
	lines = lines[:episodePage]
	last := lines[len(lines)-1]
	return lines, strconv.FormatInt(last.At.Unix(), 10) + "." + last.Key
}

func parseEpisodeCursor(before string) (time.Time, string, error) {
	if before == "" {
		return time.Time{}, "", nil
	}
	at, key, ok := strings.Cut(before, ".")
	sec, err := strconv.ParseInt(at, 10, 64)
	if !ok || err != nil || key == "" {
		return time.Time{}, "", fmt.Errorf("%w: before is a cursor from an episode's earlier page", apperrs.ErrInvalid)
	}
	return time.Unix(sec, 0).UTC(), key, nil
}

// readableRuns drops the run lines the caller may not read and counts them; a page may come back short.
// shortcut: runs are filtered after paging, so a page can hold fewer lines; filter in SQL if a stack's runs outgrow a page.
func (s *Service) readableRuns(ctx context.Context, lines []EpisodeLine) ([]EpisodeLine, int) {
	owners := map[string]RunOwner{}
	for _, l := range lines {
		if l.Run != nil {
			owners[l.ID] = *l.Run
		}
	}
	if len(owners) == 0 {
		return lines, 0
	}
	can := map[string]bool{}
	if s.runAccess != nil {
		can = s.runAccess.Readable(ctx, owners)
	}
	hidden := 0
	for id := range owners {
		if !can[id] {
			hidden++
		}
	}
	return slices.DeleteFunc(lines, func(l EpisodeLine) bool { return l.Run != nil && !can[l.ID] }), hidden
}
