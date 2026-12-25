package crashintake

import (
	"cmp"
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/fence"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// An error group's statuses; resolving or archiving one only files it away, a new event still counts on it.
const (
	StatusOpen     = "open"
	StatusResolved = "resolved"
	StatusArchived = "archived"
)

// The intake's hard limits (ADR 0226), so a crash loop can't fill SQLite or the board: per DSN, events a minute and new
// groups an hour; per stack, the groups it keeps.
const (
	EventsPerMinute  = 120
	NewGroupsPerHour = 20
	MaxStackGroups   = 500
	Retention        = 30 * 24 * time.Hour
	// Reporter names who files a new group's ticket, an automation of the instance's own rather than a person. Stored
	// tickets carry it and are a stranger's by it (strangerBase in storage), so renaming it needs a migration.
	Reporter      = "Error tracking"
	noteEvery     = time.Minute
	countNoteFile = "error-count.md"
)

// ErrStackFull is a new group refused because its stack already keeps MaxStackGroups.
var ErrStackFull = fmt.Errorf("%w: this stack keeps %d error groups already", apperrs.ErrRateLimited, MaxStackGroups)

// DSN is a stack's Sentry-protocol endpoint key; Number is the DSN's project id.
type DSN struct {
	Number    int64
	StackID   string
	PublicKey string
	CreatedAt time.Time
}

// Group is the events of one fingerprint on one stack.
type Group struct {
	ID          string    `json:"id"`
	StackID     string    `json:"stack_id"`
	Fingerprint string    `json:"fingerprint"`
	Title       string    `json:"title"`
	Culprit     string    `json:"culprit,omitempty"`
	Level       string    `json:"level"`
	Status      string    `json:"status"`
	Count       int64     `json:"count"`
	FirstSeen   time.Time `json:"first_seen"`
	LastSeen    time.Time `json:"last_seen"`
	TicketID    string    `json:"ticket_id,omitempty"`
	Latest      Sample    `json:"latest"`
	NotedAt     time.Time `json:"-"`
	ResolvedAt  time.Time `json:"-"`
	// FirstDeploy is the stack's deploy that was live when the group first appeared; nil when none was.
	FirstDeploy *DeployRef `json:"first_deploy,omitempty"`
	// RegressedIn is the deploy the group last came back under after being resolved, its suspect.
	RegressedIn *DeployRef `json:"regressed_in,omitempty"`
}

// DeployRef is a deploy the server made of a stack, as error tracking names it; never one an SDK claims (ADR 0237).
type DeployRef struct {
	ID     string `json:"id"`
	Commit string `json:"commit,omitempty"`
	// LiveAt is when the deploy went healthy.
	LiveAt time.Time `json:"-"`
}

// Tracking is a stack's error tracking: its DSN while it is on, and one page of its groups seen in the retention window.
type Tracking struct {
	StackID string  `json:"stack_id"`
	DSN     string  `json:"dsn,omitempty"`
	Groups  []Group `json:"groups"`
	Total   int     `json:"total"`
	// DeploysHidden is that the caller may not read the stack's deploys, so no group names one.
	DeploysHidden bool `json:"deploys_hidden,omitempty"`
}

// StackRef is what the intake needs of a stack.
type StackRef struct {
	ID        string
	Name      string
	ProjectID string
}

// Stacks reads a stack for the intake, wired over the deploy domain (ADR 0017).
type Stacks interface {
	// Stack checks action on the stack for the caller, the server's own call passing, and returns it.
	Stack(ctx context.Context, id string, action permissions.Action) (StackRef, error)
	// LiveDeploy is the stack's newest deploy that was healthy at at, false when none was.
	LiveDeploy(ctx context.Context, stackID string, at time.Time) (DeployRef, bool, error)
	// Assignee is who the stack's ownership gives an error in file to, by login, and the paragraph saying why; empty
	// for nobody.
	Assignee(ctx context.Context, stackID, file string) (login, reason string, err error)
}

// GroupRepo stores DSNs and error groups.
type GroupRepo interface {
	DSN(ctx context.Context, number int64) (DSN, error)
	StackDSN(ctx context.Context, stackID string) (DSN, error)
	// CreateDSN stores d and sets its Number.
	CreateDSN(ctx context.Context, d *DSN, evts ...eventbus.OutboxEvent) error
	DeleteDSN(ctx context.Context, stackID string, evts ...eventbus.OutboxEvent) error
	// Record folds g's event into its group, filling g from the stored row, and reports whether the event opened it.
	// With allowNew false an event of no existing group is ErrNotFound; a stack keeping maxGroups seen since since
	// refuses a new one with ErrStackFull.
	Record(ctx context.Context, g *Group, allowNew bool, since time.Time, maxGroups int) (bool, error)
	Groups(ctx context.Context, stackID string, archived bool, since time.Time, w paging.Window) ([]Group, int, error)
	Group(ctx context.Context, id string) (Group, error)
	// SetStatus records resolvedAt with a resolved status.
	SetStatus(ctx context.Context, id, status string, resolvedAt time.Time, evts ...eventbus.OutboxEvent) error
	// Regress reopens a resolved group under d, false when it is no longer resolved or already regressed under d.
	Regress(ctx context.Context, id string, d DeployRef, evts ...eventbus.OutboxEvent) (bool, error)
	SetTicket(ctx context.Context, id, ticketID string, evts ...eventbus.OutboxEvent) error
	// ClaimNote moves the group's noted_at to at while it is at or before due, false when another event claimed it.
	ClaimNote(ctx context.Context, id string, at, due time.Time, evts ...eventbus.OutboxEvent) (bool, error)
}

// RateLimitError is an event refused by a DSN's limit, with how long the sender waits.
type RateLimitError struct {
	RetryAfter time.Duration
	What       string
}

func (e *RateLimitError) Error() string {
	return fmt.Sprintf("%s: this DSN is over its %s; retry after %s", apperrs.ErrRateLimited, e.What, e.RetryAfter.Round(time.Second))
}

func (e *RateLimitError) Unwrap() error { return apperrs.ErrRateLimited }

// WithErrors wires error tracking; siteURL reads the instance's public address, which the DSN names.
func (s *Service) WithErrors(groups GroupRepo, stacks Stacks, siteURL func(context.Context) (string, error)) *Service {
	s.groups, s.stacks, s.siteURL = groups, stacks, siteURL
	s.eventLimit = &fixedWindow{limit: EventsPerMinute, size: time.Minute}
	s.groupLimit = &fixedWindow{limit: NewGroupsPerHour, size: time.Hour}
	return s
}

// Authenticate returns the DSN numbered number when key is its key; it runs before the body is read, so an unknown
// or turned-off DSN costs one lookup.
func (s *Service) Authenticate(ctx context.Context, number int64, key string) (DSN, error) {
	dsn, err := s.groups.DSN(ctx, number)
	if errors.Is(err, apperrs.ErrNotFound) || (err == nil && subtle.ConstantTimeCompare([]byte(dsn.PublicKey), []byte(key)) != 1) {
		return DSN{}, fmt.Errorf("%w: no DSN has this project number and key", apperrs.ErrUnauthorized)
	}
	return dsn, err
}

// Ingest folds a Sentry envelope's events into the groups of dsn, from Authenticate.
func (s *Service) Ingest(ctx context.Context, dsn DSN, body []byte) error {
	// Every envelope counts, whatever its items, so one of only sessions or transactions is limited like an event.
	if err := s.spend(dsn); err != nil {
		return err
	}
	samples, err := ParseEnvelope(body, EventsPerMinute)
	if err != nil {
		return fmt.Errorf("%w: %w", apperrs.ErrInvalid, err)
	}
	if len(samples) == 0 {
		return nil
	}
	stack, err := s.stacks.Stack(ctx, dsn.StackID, permissions.StacksRead)
	if err != nil {
		return fmt.Errorf("stack of DSN %d: %w", dsn.Number, err)
	}
	for i, sample := range samples {
		if i > 0 {
			if err := s.spend(dsn); err != nil {
				return err
			}
		}
		if err := s.record(ctx, dsn, stack, sample); err != nil {
			return err
		}
	}
	return nil
}

// spend takes one of the DSN's events this minute; the envelope pays for its first event.
func (s *Service) spend(dsn DSN) error {
	if _, wait, ok := s.eventLimit.take(dsn.Number, s.now().UTC()); !ok {
		return &RateLimitError{RetryAfter: wait, What: fmt.Sprintf("%d events a minute", EventsPerMinute)}
	}
	return nil
}

func (s *Service) record(ctx context.Context, dsn DSN, stack StackRef, sample Sample) error {
	now := s.now().UTC().Truncate(time.Second)
	gr := sample.Group()
	g := &Group{ID: ids.New(), StackID: stack.ID, Fingerprint: gr.Fingerprint, Title: gr.Title, Culprit: gr.Culprit,
		Level: sample.Level, Status: StatusOpen, Count: 1, FirstSeen: now, LastSeen: now, Latest: sample.fit(), NotedAt: now}
	// A known group never touches the hourly cap; a new one spends its slot before the write, so parallel events can't
	// all pass the cap, and gives it back when another event opened the group first.
	created, err := s.groups.Record(ctx, g, false, now.Add(-Retention), MaxStackGroups)
	if errors.Is(err, apperrs.ErrNotFound) {
		start, wait, ok := s.groupLimit.take(dsn.Number, now)
		if !ok {
			return &RateLimitError{RetryAfter: wait, What: fmt.Sprintf("%d new error groups an hour", NewGroupsPerHour)}
		}
		g.FirstDeploy, err = s.liveDeploy(ctx, stack.ID, now)
		if err == nil {
			created, err = s.groups.Record(ctx, g, true, now.Add(-Retention), MaxStackGroups)
		}
		if !created {
			s.groupLimit.give(dsn.Number, start)
		}
	}
	if errors.Is(err, ErrStackFull) {
		return &RateLimitError{RetryAfter: time.Hour, What: fmt.Sprintf("%d error groups a stack keeps", MaxStackGroups)}
	}
	if err != nil {
		return fmt.Errorf("record an event on stack %s: %w", stack.ID, err)
	}
	if created {
		return s.openGroup(ctx, stack, g)
	}
	if g.Status == StatusResolved {
		if err := s.regress(ctx, stack, g, now); err != nil {
			return err
		}
	}
	return s.noteCount(ctx, stack, g, now)
}

// liveDeploy is the stack's deploy live at at, nil when it had none.
func (s *Service) liveDeploy(ctx context.Context, stackID string, at time.Time) (*DeployRef, error) {
	d, ok, err := s.stacks.LiveDeploy(ctx, stackID, at)
	if err != nil || !ok {
		return nil, err
	}
	return &d, nil
}

// regress reopens a resolved group whose event came under a deploy that went live after it was resolved, the fix
// deploy that didn't fix it, and puts its ticket back on the board, or files one when the group has none left, as after its
// stack moved to another project; under the deploy it was resolved in, an event only
// counts. The conditional write makes it once per deploy per group, however many events race.
func (s *Service) regress(ctx context.Context, stack StackRef, g *Group, now time.Time) error {
	d, err := s.liveDeploy(ctx, stack.ID, now)
	if err != nil || d == nil || !d.LiveAt.After(g.ResolvedAt) {
		return err
	}
	back := *g
	back.Status, back.RegressedIn = StatusOpen, d
	claimed, err := s.groups.Regress(ctx, g.ID, *d, groupEvent(TopicGroupRegressed, &back, stack.ProjectID, ""))
	if err != nil || !claimed {
		return err
	}
	*g = back
	if g.TicketID == "" {
		s.fileTicket(ctx, stack, g, "\n\n"+regressionComment(g, d))
		if g.TicketID == "" {
			return nil
		}
		return s.groups.SetTicket(ctx, g.ID, g.TicketID, groupEvent(TopicGroupUpdated, g, stack.ProjectID, ""))
	}
	if err := s.desk.Reopen(ctx, g.TicketID, Reporter, noMentions(regressionComment(g, d))); err != nil {
		s.log.WarnContext(ctx, "error tracking: couldn't reopen a regressed group's ticket", "group", g.ID, "ticket", g.TicketID, "error", err)
	}
	return nil
}

// fileTicket files the group's ticket when its stack has a project; one that fails to file leaves the group without one
// rather than refusing the event.
func (s *Service) fileTicket(ctx context.Context, stack StackRef, g *Group, more string) {
	if stack.ProjectID == "" {
		return
	}
	developer, why := s.assignee(ctx, stack, g)
	id, err := s.desk.File(ctx, Bug{ProjectID: stack.ProjectID, Title: noMentions(errorTitle(g)), Body: noMentions(errorBody(stack, g) + why + more), Reporter: Reporter, Developer: developer})
	if err != nil {
		s.log.WarnContext(ctx, "error tracking: couldn't open a ticket", "group", g.ID, "stack", stack.ID, "error", err)
	}
	g.TicketID = id
}

// openGroup files the new group's ticket, then announces the group.
func (s *Service) openGroup(ctx context.Context, stack StackRef, g *Group) error {
	s.fileTicket(ctx, stack, g, "")
	return s.groups.SetTicket(ctx, g.ID, g.TicketID, groupEvent(TopicGroupCreated, g, stack.ProjectID, ""))
}

// assignee is who the stack's ownership gives the new group's ticket to; it only adds to the ticket, so one that can't
// be read files it unassigned.
func (s *Service) assignee(ctx context.Context, stack StackRef, g *Group) (string, string) {
	login, why, err := s.stacks.Assignee(ctx, stack.ID, g.Latest.CulpritFile())
	if err != nil {
		s.log.WarnContext(ctx, "error tracking: ticket filed without its owner", "group", g.ID, "stack", stack.ID, "error", err)
		return "", ""
	}
	return login, why
}

// noteCount sends the group's count out at most once a minute: a live frame, and the running note on its ticket.
// shortcut: a burst's last minute shows only once the group's next event lands; add a flush timer if a count must settle.
func (s *Service) noteCount(ctx context.Context, stack StackRef, g *Group, now time.Time) error {
	claimed, err := s.groups.ClaimNote(ctx, g.ID, now, now.Add(-noteEvery), groupEvent(TopicGroupUpdated, g, stack.ProjectID, ""))
	if err != nil || !claimed || g.TicketID == "" {
		return err
	}
	note, ok, err := s.notes.Find(ctx, g.TicketID, countNoteFile)
	if err == nil && ok {
		err = s.notes.Replace(ctx, g.TicketID, note.ID, countNote(g))
	}
	if err == nil && !ok {
		err = s.notes.Post(ctx, g.TicketID, countNoteFile, countNote(g))
	}
	if err != nil {
		s.log.WarnContext(ctx, "error tracking: couldn't update a ticket's count", "group", g.ID, "ticket", g.TicketID, "error", err)
	}
	return nil
}

// Tracking reads a stack's DSN and one page of its groups, archived ones or the rest; it takes stacks:logs, since an
// event carries what the app printed.
func (s *Service) Tracking(ctx context.Context, stackID string, archived bool, w paging.Window) (Tracking, error) {
	if _, err := s.stacks.Stack(ctx, stackID, permissions.StacksLogs); err != nil {
		return Tracking{}, err
	}
	return s.tracking(ctx, stackID, archived, w)
}

func (s *Service) tracking(ctx context.Context, stackID string, archived bool, w paging.Window) (Tracking, error) {
	t := Tracking{StackID: stackID, Groups: []Group{}}
	dsn, err := s.groups.StackDSN(ctx, stackID)
	if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		return Tracking{}, err
	}
	if err == nil {
		t.DSN = s.dsnURL(ctx, dsn)
	}
	groups, total, err := s.groups.Groups(ctx, stackID, archived, s.now().Add(-Retention), w.Clamped())
	if err != nil {
		return Tracking{}, err
	}
	t.Groups, t.Total = groups, total
	reads, err := s.readsDeploys(ctx, stackID)
	if err != nil {
		return Tracking{}, err
	}
	if !reads {
		t.DeploysHidden = true
		for i := range t.Groups {
			t.Groups[i] = t.Groups[i].withoutDeploys()
		}
	}
	return t, nil
}

// readsDeploys is whether a caller who reads the stack's errors may read its deploys too.
func (s *Service) readsDeploys(ctx context.Context, stackID string) (bool, error) {
	_, err := s.stacks.Stack(ctx, stackID, permissions.DeploysRead)
	if permissions.Refused(err) || errors.Is(err, apperrs.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

func (g Group) withoutDeploys() Group {
	g.FirstDeploy, g.RegressedIn = nil, nil
	return g
}

// SetTracking turns a stack's DSN on, keeping one that exists, or off, which stops its key at once; on again issues
// a new number and key.
func (s *Service) SetTracking(ctx context.Context, stackID string, on bool) (Tracking, error) {
	stack, err := s.stacks.Stack(ctx, stackID, permissions.StacksWrite)
	if err != nil {
		return Tracking{}, err
	}
	changed := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicTrackingChanged, Payload: TrackingChangedEvent{StackID: stackID, ProjectID: stack.ProjectID, Enabled: on}}
	if !on {
		if err := s.groups.DeleteDSN(ctx, stackID, changed); err != nil {
			return Tracking{}, err
		}
		return s.tracking(ctx, stackID, false, paging.Window{})
	}
	_, err = s.groups.StackDSN(ctx, stackID)
	if errors.Is(err, apperrs.ErrNotFound) {
		err = s.groups.CreateDSN(ctx, &DSN{StackID: stackID, PublicKey: crypto.RandomHex(16), CreatedAt: s.now().UTC()}, changed)
	}
	if err != nil {
		return Tracking{}, err
	}
	return s.tracking(ctx, stackID, false, paging.Window{})
}

// SetGroupStatus resolves, archives or reopens a group.
func (s *Service) SetGroupStatus(ctx context.Context, id, status string) (Group, error) {
	if !slices.Contains([]string{StatusOpen, StatusResolved, StatusArchived}, status) {
		return Group{}, fmt.Errorf("%w: status is open, resolved or archived, not %q", apperrs.ErrInvalid, status)
	}
	g, err := s.groups.Group(ctx, id)
	if err != nil {
		return Group{}, err
	}
	stack, err := s.stacks.Stack(ctx, g.StackID, permissions.StacksWrite)
	if err != nil {
		return Group{}, err
	}
	reads, err := s.readsDeploys(ctx, g.StackID)
	if err != nil {
		return Group{}, err
	}
	shown := g
	if !reads {
		shown = g.withoutDeploys()
	}
	if g.Status == status {
		return shown, nil
	}
	g.Status, shown.Status = status, status
	by, _ := identity.ActorFromCtx(ctx)
	if err := s.groups.SetStatus(ctx, id, status, s.now().UTC(), groupEvent(TopicGroupUpdated, &g, stack.ProjectID, by.ID)); err != nil {
		return Group{}, err
	}
	return shown, nil
}

// dsnURL is the DSN a Sentry SDK takes: the instance's address with the key as its user and the number as its path.
func (s *Service) dsnURL(ctx context.Context, d DSN) string {
	site, err := s.siteURL(ctx)
	if err != nil {
		s.log.WarnContext(ctx, "error tracking: couldn't read the instance's address", "error", err)
	}
	u, err := url.Parse(cmp.Or(site, "http://localhost"))
	if err != nil {
		return ""
	}
	u.User = url.User(d.PublicKey)
	u.Path = strings.TrimSuffix(u.Path, "/") + "/" + strconv.FormatInt(d.Number, 10)
	u.RawQuery, u.Fragment = "", ""
	return u.String()
}

func errorTitle(g *Group) string {
	title := "Error: " + g.Title
	if g.Culprit != "" {
		title += " in " + g.Culprit
	}
	return clip(title, maxTitle)
}

// errorBody is a new group's ticket: everything the SDK sent sits inside one fence, so none of it renders as markdown.
func errorBody(stack StackRef, g *Group) string {
	s := g.Latest
	var lines []string
	add := func(label, value string) {
		if value != "" {
			lines = append(lines, label+": "+value)
		}
	}
	for _, ex := range slices.Backward(s.Exceptions) {
		lines = append(lines, strings.TrimSuffix(ex.Type+": "+ex.Value, ": "))
		for _, f := range slices.Backward(ex.Frames) {
			lines = append(lines, "  at "+frameLine(f))
		}
		lines = append(lines, "")
	}
	add("Message", s.Message)
	add("Level", s.Level)
	add("Platform", s.Platform)
	add("Release", s.Release)
	add("Environment", s.Environment)
	add("Server", s.ServerName)
	add("Request", s.Request)
	for _, t := range s.Tags {
		add("Tag "+t.Key, t.Value)
	}
	text := strings.Join(lines, "\n")
	return fmt.Sprintf("Error group `%s` on stack %s (`%s`), first seen %s%s. Newest frame first; frames marked [app] are the app's own.\n\n%s\n\n"+
		"Its count and last event are on the stack's Errors tab, and in error_group_list on stack `%s`.\n",
		g.ID, stack.Name, stack.ID, g.FirstSeen.Format(time.RFC3339), deployClause(g.FirstDeploy), fence.Block("text", text), stack.ID)
}

// deployClause names the deploy live at a moment, from the server's own records.
func deployClause(d *DeployRef) string {
	if d == nil {
		return ", with no healthy deploy of the stack live"
	}
	return ", while deploy `" + d.ID + "` was live" + commitClause(d)
}

func commitClause(d *DeployRef) string {
	if d.Commit == "" {
		return " (an image, no commit)"
	}
	return " (commit `" + short(d.Commit) + "`)"
}

// regressionComment is what the reopened ticket says: the suspect is the commit the deploy built, not a range.
func regressionComment(g *Group, d *DeployRef) string {
	return fmt.Sprintf("Error group `%s` came back after it was resolved: deploy `%s` went live at %s%s, and the group was seen again under it. "+
		"That deploy's commit is the suspect. Nexul records the commit a deploy built, not the commits since the deploy before it, so compare the two on the stack's deploy list.",
		g.ID, d.ID, d.LiveAt.Format(time.RFC3339), commitClause(d))
}

// noMentions swaps @ for a look-alike, since a ticket's title and body are read for @-mentions and nothing an app
// sends may notify a person; an email in an exception would otherwise mention whoever's login is its domain.
func noMentions(text string) string {
	return strings.ReplaceAll(text, "@", "\uff20")
}

func frameLine(f Frame) string {
	line := cmp.Or(f.Function, "?")
	if where := cmp.Or(f.Filename, f.Module); where != "" {
		line += " (" + where
		if f.Line > 0 {
			line += ":" + strconv.Itoa(f.Line)
		}
		line += ")"
	}
	if f.InApp {
		line += " [app]"
	}
	return line
}

func countNote(g *Group) string {
	return fmt.Sprintf("## Seen %d times\n\nFirst seen: %s\n\nLast seen: %s\n\nThis note catches up at most once a minute; the stack's Errors tab has the live count.\n",
		g.Count, g.FirstSeen.Format(time.RFC3339), g.LastSeen.Format(time.RFC3339))
}

// fixedWindow counts hits per DSN in fixed windows, as Sentry's own quotas do.
// shortcut: in memory in one process, so a restart forgets the counts; move them to SQLite if Nexul runs more than one server.
type fixedWindow struct {
	mu     sync.Mutex
	limit  int
	size   time.Duration
	starts map[int64]time.Time
	counts map[int64]int
}

// give returns a hit take spent in the window that began at start; once that window has passed there is nothing to
// return, and giving it to the next would lift that window's limit.
func (w *fixedWindow) give(key int64, start time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.starts[key].Equal(start) {
		w.counts[key] = max(w.counts[key]-1, 0)
	}
}

// take spends one of key's hits if one is left, returning the window's start and how long until it ends.
func (w *fixedWindow) take(key int64, now time.Time) (time.Time, time.Duration, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	wait := w.roll(key, now)
	if w.counts[key] >= w.limit {
		return w.starts[key], wait, false
	}
	w.counts[key]++
	return w.starts[key], wait, true
}

func (w *fixedWindow) roll(key int64, now time.Time) time.Duration {
	if w.starts == nil {
		w.starts, w.counts = map[int64]time.Time{}, map[int64]int{}
	}
	if now.Sub(w.starts[key]) >= w.size {
		w.starts[key], w.counts[key] = now, 0
	}
	return w.starts[key].Add(w.size).Sub(now)
}
