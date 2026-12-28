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
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// Episode kinds: a service outage, a stack's error-rate episode (ADR 0259), or a container that runs unhealthy (ADR 0601).
const (
	EpisodeKindOutage    = "outage"
	EpisodeKindErrorRate = "error_rate"
	EpisodeKindDegraded  = "degraded"
)

// Timeline line kinds, each read from the record named in its id.
const (
	LineOpened    = "opened"
	LineRecovered = "recovered"
	LineEnded     = "ended"
	LineSuspect   = "suspect"
	LineDeploy    = "deploy"
	LineTicket    = "ticket"
	LineComment   = "comment"
	LineRun       = "run"
	LineError     = "error"
	LineLesson    = "lesson"
	LineSent      = "sent"
	LineAck       = "acknowledged"
	LinePaged     = "paged"
)

// AckSilence is how long an acknowledgement holds an open episode's repeat notices back (ADR 0259).
const AckSilence = 30 * time.Minute

const (
	// episodePage is how many timeline lines one read returns.
	episodePage = 50
	// episodeFollowUp is how long after recovery the timeline still gathers runs, comments and deploys.
	episodeFollowUp = time.Hour
	// lastKey sorts after every record id, so a first page takes every line at its newest second.
	lastKey = "~"
)

// Episode is one stretch of a stack failing, read from the record that already holds it: exactly one of Outage,
// ErrorRate and Degraded is set. Nothing about an episode is stored beyond that record (ADR 0259).
type Episode struct {
	Kind      string            `json:"kind"`
	Outage    *Outage           `json:"outage,omitempty"`
	ErrorRate *ErrorRateEpisode `json:"error_rate,omitempty"`
	Degraded  *Degraded         `json:"degraded,omitempty"`
	// Acknowledged is the person who acknowledged it and until when its repeats are held back; nil when nobody did.
	Acknowledged *Acknowledgement `json:"acknowledged,omitempty"`
	// RetrospectiveDocID is the doc its retrospective was written into, read only through readableRetrospective.
	RetrospectiveDocID string `json:"-"`
}

// Acknowledgement is a person saying they are on an episode. It ends with the episode or after AckSilence; Live says
// whether it still holds.
type Acknowledgement struct {
	By    string    `json:"by"`
	At    time.Time `json:"at"`
	Until time.Time `json:"until"`
	Live  bool      `json:"live"`
}

func (e *Episode) id() string {
	if e.Outage != nil {
		return e.Outage.ID
	}
	if e.Degraded != nil {
		return e.Degraded.ID
	}
	return e.ErrorRate.ID
}

func (e *Episode) stackID() string {
	if e.Outage != nil {
		return e.Outage.StackID
	}
	if e.Degraded != nil {
		return e.Degraded.StackID
	}
	return e.ErrorRate.StackID
}

func (e *Episode) span() (time.Time, *time.Time) {
	if e.Outage != nil {
		return e.Outage.StartedAt, e.Outage.EndedAt
	}
	if e.Degraded != nil {
		return e.Degraded.StartedAt, e.Degraded.EndedAt
	}
	return e.ErrorRate.StartedAt, e.ErrorRate.EndedAt
}

// subject is the crash ticket key the episode files under: its service, or the stack's error-rate subject. A degraded one files none.
func (e *Episode) subject() string {
	if e.Degraded != nil {
		return ""
	}
	if e.Outage != nil {
		return e.Outage.Service
	}
	return errorRateSubject
}

// EpisodeTicket is the crash ticket an episode filed or commented on.
type EpisodeTicket struct {
	ID string `json:"id"`
	// ProjectID is where the ticket is now, which may not be the stack's project once it was moved.
	ProjectID string    `json:"-"`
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
	// DeploysHidden is that the reader may not read the stack's deploys, said whether or not there are any.
	DeploysHidden bool `json:"deploys_hidden,omitempty"`
	// RetrospectiveDocID is the episode's retrospective, set only for a reader who may open that doc.
	RetrospectiveDocID string `json:"retrospective_doc_id,omitempty"`
	// PagedYou is that the episode's last on-call page went to the caller, who may acknowledge it without stacks:write.
	PagedYou bool `json:"paged_you,omitempty"`
}

// EpisodeQuery names the sources one timeline page reads: Stack for the stack's runs and errors, Deploys for its deploys,
// TicketID for its comments, SendsWorkspace for the notification sends; each empty or false source is left unread.
type EpisodeQuery struct {
	StackID        string
	Stack, Deploys bool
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
	// Lesson is the memory proposal drawn from the ticket and the project it is in, ErrNotFound when none was.
	Lesson(ctx context.Context, ticketID string) (*EpisodeLine, string, error)
	// Acknowledge records by at on the open episode unless an acknowledgement made after liveAfter holds it, writing
	// evt in the same transaction; false when nothing changed.
	Acknowledge(ctx context.Context, ep *Episode, by string, at, liveAfter time.Time, evt eventbus.OutboxEvent) (bool, error)
	// Unacknowledge clears the open episode's acknowledgement, writing evt with it; false when it had none.
	Unacknowledge(ctx context.Context, ep *Episode, evt eventbus.OutboxEvent) (bool, error)
	// LinkRetrospective links docID to ep unless its link changed since ep was read, writing evt with it; false when it
	// had.
	LinkRetrospective(ctx context.Context, ep *Episode, docID string, evt eventbus.OutboxEvent) (bool, error)
	// HasRetrospective says whether docID is some episode's retrospective.
	HasRetrospective(ctx context.Context, docID string) (bool, error)
}

// RunAccess answers which play runs the caller may read (the plays domain, ADR 0017).
type RunAccess interface {
	Readable(ctx context.Context, runs map[string]RunOwner) (map[string]bool, error)
}

// SetEpisodes wires episode reads; unset, no episode is found.
func (s *Service) SetEpisodes(repo EpisodeRepo, runs RunAccess) { s.episodes, s.runAccess = repo, runs }

// episodeSight is which of an episode's sources the caller may open.
type episodeSight struct {
	stack, deploys, sends bool
	workspaceID           string
}

// EpisodeTimeline is one page of an episode of stackID, newest first, older than before (a cursor from the last page,
// "" for the newest). Each source shows only to a caller who may open it at its source: the stack's own records need
// stacks:read, its deploys deploys:read too, the ticket and its comments tickets:read, the sends destinations:read, the lesson memories:write, and a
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
	ticket, hiddenTicket, err := s.episodeTicket(ctx, stack, ep, until)
	if err != nil {
		return nil, err
	}
	if !sight.stack && ticket == nil {
		return nil, fmt.Errorf("%w: episode %s", apperrs.ErrNotFound, episodeID)
	}
	out := &EpisodeTimeline{Episode: ep, StackID: stack.ID, StackName: stack.Name, Ticket: ticket, Partial: !sight.deploys || hiddenTicket, DeploysHidden: !sight.deploys, PagedYou: sight.stack && wasPaged(ep, identity.ActorID(ctx))}
	if ep.Degraded != nil {
		if err := s.hideHealthOutput(ctx, stack, ep.Degraded); err != nil {
			return nil, err
		}
	}
	if err := s.fillTimeline(ctx, out, sight, until, beforeAt, beforeKey); err != nil {
		return nil, fmt.Errorf("read timeline of episode %s: %w", episodeID, err)
	}
	if out.RetrospectiveDocID, err = s.readableRetrospective(ctx, ep); err != nil {
		return nil, err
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
	q := EpisodeQuery{StackID: out.StackID, Stack: sight.stack, Deploys: sight.deploys, Since: start, Until: until, BeforeKey: lastKey, Limit: episodePage + 1}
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
	page, more := pageLines(append(lines, listed...), beforeAt, beforeKey)
	var last EpisodeLine
	if more {
		last = page[len(page)-1]
	}
	page, hidden, err := s.readableRuns(ctx, page)
	if err != nil {
		return err
	}
	out.Lines, out.Partial = page, out.Partial || hidden > 0
	if more {
		out.Before = nextCursor(last, page)
	}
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
	s.holdAck(ep)
	return ep, stack, nil
}

// holdAck fills when ep's acknowledgement stops holding: AckSilence after it, or the episode's end when that is sooner.
func (s *Service) holdAck(ep *Episode) {
	a := ep.Acknowledged
	if a == nil {
		return
	}
	_, end := ep.span()
	a.Until = a.At.Add(AckSilence)
	if end != nil && end.Before(a.Until) {
		a.Until = *end
	}
	a.Live = end == nil && s.now().Before(a.Until)
}

// AcknowledgeEpisode records that the caller is on an open episode, holding its repeat notices back for AckSilence, and
// returns its newest page. A second press while one holds changes nothing. It needs stacks:write, or to be who was paged
// for it, and a person in the web app: an agent that acknowledged would hide an outage from the people it pages (ADR 0259).
func (s *Service) AcknowledgeEpisode(own identity.OwnDevice, stackID, episodeID string) (*EpisodeTimeline, error) {
	ctx := own.Context()
	actorID, ep, stack, err := s.ackTarget(ctx, stackID, episodeID)
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	evt := ackEvent(TopicEpisodeAcknowledged, stack, ep, actorID)
	if _, err := s.episodes.Acknowledge(ctx, ep, actorID, now, now.Add(-AckSilence), evt); err != nil {
		return nil, fmt.Errorf("acknowledge episode %s: %w", episodeID, err)
	}
	return s.EpisodeTimeline(ctx, stackID, episodeID, "")
}

// UnacknowledgeEpisode withdraws an open episode's acknowledgement, under the same rules; one with none changes nothing.
func (s *Service) UnacknowledgeEpisode(own identity.OwnDevice, stackID, episodeID string) (*EpisodeTimeline, error) {
	ctx := own.Context()
	actorID, ep, stack, err := s.ackTarget(ctx, stackID, episodeID)
	if err != nil {
		return nil, err
	}
	if _, err := s.episodes.Unacknowledge(ctx, ep, ackEvent(TopicEpisodeUnacknowledged, stack, ep, actorID)); err != nil {
		return nil, fmt.Errorf("unacknowledge episode %s: %w", episodeID, err)
	}
	return s.EpisodeTimeline(ctx, stackID, episodeID, "")
}

// A token, an agent's sign-in, an automation or a view-as would let whoever holds it, a run included, silence pages.
var errAckOnOwnDevice = fmt.Errorf("%w: acknowledge an episode in the web app, signed in as yourself; a token, an agent's sign-in or viewing as someone can't", apperrs.ErrForbidden)

// ackTarget is the caller and the open episode they may acknowledge.
func (s *Service) ackTarget(ctx context.Context, stackID, episodeID string) (string, *Episode, *Stack, error) {
	actor, ok := identity.ActorFromCtx(ctx)
	if !ok || actor.ID == "" {
		return "", nil, nil, fmt.Errorf("%w: an authenticated user is required", apperrs.ErrUnauthorized)
	}
	if s.episodes == nil {
		return "", nil, nil, fmt.Errorf("%w: episode %s", apperrs.ErrNotFound, episodeID)
	}
	ep, stack, err := s.episodeOf(ctx, stackID, episodeID)
	if err != nil {
		return "", nil, nil, err
	}
	needs := permissions.StacksWrite
	if wasPaged(ep, actor.ID) {
		needs = permissions.StacksRead
	}
	if err := s.requireStack(ctx, stack, needs); err != nil {
		return "", nil, nil, err
	}
	if ep.Degraded != nil {
		return "", nil, nil, fmt.Errorf("%w: an unhealthy container pages nobody, so there is nothing to acknowledge", apperrs.ErrInvalid)
	}
	if _, end := ep.span(); end != nil {
		return "", nil, nil, fmt.Errorf("%w: this episode is over, and an acknowledgement ends with it", apperrs.ErrConflict)
	}
	return actor.ID, ep, stack, nil
}

// ackEvent tells the episode's open pages to read it again; nothing else consumes it.
func ackEvent(topic string, stack *Stack, ep *Episode, actorID string) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: topic, Payload: EpisodeAckEvent{ProjectID: stack.ProjectID, StackID: stack.ID, EpisodeID: ep.id(), ActorID: actorID}}
}

func (s *Service) episodeSight(ctx context.Context, stack *Stack) (episodeSight, error) {
	var sight episodeSight
	var err error
	if sight.stack, err = allowed(s.requireStack(ctx, stack, permissions.StacksRead)); err != nil {
		return sight, err
	}
	if sight.stack {
		sight.deploys, err = s.readsDeploys(ctx, stack)
	}
	if err != nil || stack.ProjectID == "" {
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

// episodeTicket is the subject's crash ticket when it was filed by the episode's end, one filed later belonging to a
// later episode, and the caller reads tickets in the project it is in now; hidden says one was there for someone else.
func (s *Service) episodeTicket(ctx context.Context, stack *Stack, ep *Episode, until time.Time) (*EpisodeTicket, bool, error) {
	if stack.ProjectID == "" || ep.Degraded != nil {
		return nil, false, nil
	}
	t, err := s.episodes.CrashTicket(ctx, ep.stackID(), ep.subject())
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("get crash ticket of episode %s: %w", ep.id(), err)
	}
	if t.CreatedAt.After(until) {
		return nil, false, nil
	}
	can, err := allowed(s.requireIn(ctx, t.ProjectID, permissions.TicketsRead))
	if err != nil || !can {
		return nil, !can, err
	}
	return t, false, nil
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
	if sight.deploys {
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
	// No agent reads a memory proposal until a person accepts it (ADR 0238), so only a person in the web app sees one.
	if !inBrowser(ctx) {
		return lines, nil
	}
	lesson, projectID, err := s.episodes.Lesson(ctx, ticket.ID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return lines, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get lesson of ticket %s: %w", ticket.ID, err)
	}
	can, err := allowed(s.requireIn(ctx, projectID, permissions.MemoriesWrite))
	if err != nil || !can {
		return lines, err
	}
	lesson.Key = "lesson:" + lesson.ID
	return append(lines, *lesson), nil
}

// inBrowser is a person on their own web session: never a token, an agent's sign-in, an automation or a view-as.
func inBrowser(ctx context.Context) bool {
	actor, ok := identity.ActorFromCtx(ctx)
	return ok && actor.ID != "" && actor.OnOwnDevice()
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
	if ep.Degraded != nil {
		opened.Title = ep.Degraded.Service + " turned unhealthy"
	}
	lines := []EpisodeLine{opened}
	// One that carries the pages of the outage just before it shows only its own.
	if o := ep.Outage; o != nil && o.PageCount > 0 && !o.PagedAt.Before(o.StartedAt) {
		lines = append(lines, EpisodeLine{At: o.PagedAt, Kind: LinePaged, ID: ep.id(), Title: "Paged", Status: strconv.Itoa(o.PageCount), ActorID: o.PagedUserID, Key: "paged:" + ep.id()})
	}
	if a := ep.Acknowledged; a != nil {
		lines = append(lines, EpisodeLine{At: a.At, Kind: LineAck, ID: ep.id(), Title: "Acknowledged", ActorID: a.By, Key: "acknowledged:" + ep.id()})
	}
	if end == nil {
		return lines
	}
	kind, title := LineRecovered, "Recovered"
	if ep.Degraded != nil && ep.Degraded.EndedBy != DegradedHealthy {
		kind, title = LineEnded, degradedEnds[ep.Degraded.EndedBy]
	}
	return append(lines, EpisodeLine{At: *end, Kind: kind, ID: ep.id(), Title: title, Key: "recovered:" + ep.id()})
}

func suspectLine(d *Deploy) []EpisodeLine {
	if d == nil {
		return nil
	}
	return []EpisodeLine{{At: d.UpdatedAt, Kind: LineSuspect, ID: d.ID, Title: d.Ref, Detail: d.Commit, Status: string(d.Status), Key: "suspect:" + d.ID}}
}

// pageLines keeps the lines before the cursor, newest first, cut at one page, and says whether more follow.
func pageLines(lines []EpisodeLine, beforeAt time.Time, beforeKey string) ([]EpisodeLine, bool) {
	if !beforeAt.IsZero() {
		lines = slices.DeleteFunc(lines, func(l EpisodeLine) bool {
			return l.At.Unix() > beforeAt.Unix() || (l.At.Unix() == beforeAt.Unix() && l.Key >= beforeKey)
		})
	}
	slices.SortFunc(lines, func(a, b EpisodeLine) int {
		return cmp.Or(cmp.Compare(b.At.Unix(), a.At.Unix()), strings.Compare(b.Key, a.Key))
	})
	if len(lines) <= episodePage {
		return lines, false
	}
	return lines[:episodePage], true
}

// nextCursor continues after last, the page's last line before runs were filtered. A run the caller may not read ends
// the cursor at its second alone, so its id never reaches them, at the cost of any line sharing that second.
func nextCursor(last EpisodeLine, kept []EpisodeLine) string {
	at := strconv.FormatInt(last.At.Unix(), 10) + "."
	if len(kept) == 0 || kept[len(kept)-1].Key != last.Key {
		return at
	}
	return at + last.Key
}

func parseEpisodeCursor(before string) (time.Time, string, error) {
	if before == "" {
		return time.Time{}, "", nil
	}
	at, key, ok := strings.Cut(before, ".")
	sec, err := strconv.ParseInt(at, 10, 64)
	if !ok || err != nil {
		return time.Time{}, "", fmt.Errorf("%w: before is a cursor from an episode's earlier page", apperrs.ErrInvalid)
	}
	return time.Unix(sec, 0).UTC(), key, nil
}

// readableRuns drops the run lines the caller may not read and counts them; a page may come back short.
// shortcut: runs are filtered after paging, so a page can hold fewer lines; filter in SQL if a stack's runs outgrow a page.
func (s *Service) readableRuns(ctx context.Context, lines []EpisodeLine) ([]EpisodeLine, int, error) {
	owners := map[string]RunOwner{}
	for _, l := range lines {
		if l.Run != nil {
			owners[l.ID] = *l.Run
		}
	}
	if len(owners) == 0 {
		return lines, 0, nil
	}
	can := map[string]bool{}
	if s.runAccess != nil {
		var err error
		if can, err = s.runAccess.Readable(ctx, owners); err != nil {
			return nil, 0, fmt.Errorf("read which runs the caller may read: %w", err)
		}
	}
	hidden := 0
	for id := range owners {
		if !can[id] {
			hidden++
		}
	}
	return slices.DeleteFunc(lines, func(l EpisodeLine) bool { return l.Run != nil && !can[l.ID] }), hidden, nil
}
