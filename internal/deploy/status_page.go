package deploy

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// The bounds a status page lives in (ADR 0270).
const (
	MaxStatusStacks    = 20
	MaxStatusTitle     = 80
	MaxStatusName      = 60
	MaxIncidentSummary = 200
	// statusWindow is how far back the page's history reaches; an open incident shows however old it is.
	statusWindow = 30 * 24 * time.Hour
	// statusStretches bounds the rows one read takes; statusIncidents the incidents a page shows.
	statusStretches = 200
	statusIncidents = 30
	// statusCacheFor is how long a stranger's read of a page is served from memory, so a busy page costs one read per
	// this; any change to the page moves its version and is read on the next request.
	statusCacheFor = 30 * time.Second
	// statusCacheSize bounds the cache's memory; past it the cache starts again.
	statusCacheSize = 1000
	// StatusPath is where a page is served on the instance, its address after it.
	StatusPath = "/pub/status/"
)

// StatusState is what a stranger reads about a listed stack, and about the worst of them.
type StatusState string

const (
	StatusOperational StatusState = "operational"
	StatusDegraded    StatusState = "degraded"
	StatusDown        StatusState = "down"
)

// defaultSummary is an incident's line until an Owner writes one: it says only what the state says.
var defaultSummary = map[StatusState]string{StatusDown: "Outage", StatusDegraded: "Degraded performance"}

// StatusPage is a project's public status page as its settings show it: what an Owner chose to list and under which
// names. It exists once an Owner first saves it; Public with its address while strangers may read it.
type StatusPage struct {
	ProjectID string            `json:"project_id"`
	Public    bool              `json:"public"`
	URL       string            `json:"url,omitempty"`
	Title     string            `json:"title"`
	Stacks    []StatusPageStack `json:"stacks"`
	UpdatedAt time.Time         `json:"updated_at"`
	Site      string            `json:"-"`
	Version   int               `json:"-"`
	UpdatedBy string            `json:"-"`
}

// StatusPageStack is a stack listed on the page under the name strangers read, never its own.
type StatusPageStack struct {
	StackID string `json:"stack_id"`
	Name    string `json:"name"`
}

// StatusPageInput is the whole page as an Owner saves it.
type StatusPageInput struct {
	Public bool              `json:"public"`
	Title  string            `json:"title"`
	Stacks []StatusPageStack `json:"stacks"`
}

// StatusIncident is a listed stack's stretch of trouble: its outages, error-rate episodes and failing checks that
// overlap, as one. ID is the id of the stretch that opened it, which an Owner's summary is kept by.
type StatusIncident struct {
	ID        string      `json:"id"`
	StackID   string      `json:"stack_id"`
	Name      string      `json:"name"`
	State     StatusState `json:"state"`
	StartedAt time.Time   `json:"started_at"`
	EndedAt   *time.Time  `json:"ended_at,omitempty"`
	Summary   string      `json:"summary"`
	// Written is true when an Owner wrote Summary, false while it is the default.
	Written bool `json:"written"`
}

// StatusPageView is the page's settings with the incidents it shows now; Page is nil before an Owner first saves one.
type StatusPageView struct {
	Page      *StatusPage      `json:"page"`
	Incidents []StatusIncident `json:"incidents"`
}

// PublicStatus is everything a stranger reads: the page's title, each listed stack's display name and state, and its
// incidents as times and a summary. Nothing in it is a stack's own name, a host, a service, an error or a person.
type PublicStatus struct {
	Title string
	// State is empty while nothing is listed: a page with no services claims nothing about them.
	State  StatusState
	Stacks []PublicStatusStack
	Open   []StatusIncident
	Past   []StatusIncident
	ReadAt time.Time
}

// PublicStatusStack is one listed stack as a stranger reads it.
type PublicStatusStack struct {
	Name  string
	State StatusState
}

// StatusStretch is one stretch of trouble on a stack: an outage, an error-rate episode or a check's episode.
type StatusStretch struct {
	Kind      string
	ID        string
	StackID   string
	StartedAt time.Time
	EndedAt   *time.Time
}

// StatusPageChangedEvent is the stack.status_page_changed payload: a page was saved, switched on or off, or an
// incident's summary changed.
type StatusPageChangedEvent struct {
	WorkspaceID string `json:"workspace_id" jsonschema:"The workspace of the page's project."`
	ProjectID   string `json:"project_id" jsonschema:"The project whose status page changed."`
	Public      bool   `json:"public" jsonschema:"Whether strangers may read the page now."`
	ActorID     string `json:"actor_id" jsonschema:"Who changed it."`
}

// StatusPageRepo persists status pages; each write carries its events in the same transaction.
type StatusPageRepo interface {
	// StatusPage is the project's page with its listed stacks; ErrNotFound before one is saved.
	StatusPage(ctx context.Context, projectID string) (*StatusPage, error)
	// StatusPageBySite is the public page at site, without its stacks; ErrNotFound for any other address, an off
	// page's and an archived workspace's included.
	StatusPageBySite(ctx context.Context, site string) (*StatusPage, error)
	// SaveStatusPage stores the page and replaces its listed stacks, moving its version.
	SaveStatusPage(ctx context.Context, p *StatusPage, evts ...eventbus.OutboxEvent) error
	// SaveIncidentSummary stores an Owner's summary, or with an empty one removes it, moving the page's version.
	SaveIncidentSummary(ctx context.Context, projectID, incidentID, summary, by string, at time.Time, evts ...eventbus.OutboxEvent) error
	// StatusStacks are the listed stacks still in the page's project, in the page's order.
	StatusStacks(ctx context.Context, projectID string) ([]StatusPageStack, error)
	// StatusStretches are the listed stacks' open stretches and those that started since, open first, at most limit.
	StatusStretches(ctx context.Context, projectID string, since time.Time, limit int) ([]StatusStretch, error)
	// IncidentSummaries are the Owner-written summaries among incidentIDs.
	IncidentSummaries(ctx context.Context, projectID string, incidentIDs []string) (map[string]string, error)
}

// statusCache keeps each page's last read for strangers by project, valid while its version is the page's.
type statusCache struct {
	mu    sync.Mutex
	pages map[string]cachedStatus
}

type cachedStatus struct {
	version int
	at      time.Time
	status  *PublicStatus
}

// SetStatusPages wires status pages; unset, no project has one and every address is not found.
func (s *Service) SetStatusPages(r StatusPageRepo) {
	s.statusPages = r
	s.statusCache = &statusCache{pages: map[string]cachedStatus{}}
}

// statusSite is a page's address: 22 base64url characters, 128 random bits, unrelated to any id.
var statusSite = regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`)

// StatusPage reads a project's page and the incidents it shows now (stacks:read).
func (s *Service) StatusPage(ctx context.Context, projectID string) (*StatusPageView, error) {
	if err := s.requireStatusPages(ctx, projectID, permissions.StacksRead); err != nil {
		return nil, err
	}
	p, err := s.statusPages.StatusPage(ctx, projectID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return &StatusPageView{Incidents: []StatusIncident{}}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("status page of project %s: %w", projectID, err)
	}
	s.withStatusURL(ctx, p)
	_, incidents, err := s.statusOf(ctx, projectID, p.Stacks)
	if err != nil {
		return nil, err
	}
	return &StatusPageView{Page: p, Incidents: incidents}, nil
}

// SaveStatusPage sets which stacks the page lists under which names, its title, and whether strangers may read it
// (stacks:publish, from a person's own device). Switching it on mints a new address; switching it off drops it,
// so an old link never comes back.
func (s *Service) SaveStatusPage(own identity.OwnDevice, projectID string, in StatusPageInput) (*StatusPage, error) {
	ctx := own.Context()
	if err := s.requireStatusWriter(ctx, projectID); err != nil {
		return nil, err
	}
	title, err := statusLine(in.Title, "title", MaxStatusTitle)
	if err != nil {
		return nil, err
	}
	stacks, err := s.statusStacksOf(ctx, projectID, in.Stacks)
	if err != nil {
		return nil, err
	}
	if in.Public && len(stacks) == 0 {
		return nil, fmt.Errorf("%w: list at least one stack before the page goes public", apperrs.ErrInvalid)
	}
	p, err := s.statusPages.StatusPage(ctx, projectID)
	if errors.Is(err, apperrs.ErrNotFound) {
		p, err = &StatusPage{ProjectID: projectID}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("status page of project %s: %w", projectID, err)
	}
	p.Title, p.Stacks, p.Public = title, stacks, in.Public
	p.UpdatedBy, p.UpdatedAt = actorID(ctx), s.now().UTC()
	switch {
	case !in.Public:
		p.Site = ""
	case p.Site == "":
		if p.Site, err = newStatusSite(); err != nil {
			return nil, err
		}
	}
	evt, err := s.statusChanged(ctx, projectID, in.Public)
	if err != nil {
		return nil, err
	}
	if err := s.statusPages.SaveStatusPage(ctx, p, evt); err != nil {
		return nil, fmt.Errorf("save status page of project %s: %w", projectID, err)
	}
	s.withStatusURL(ctx, p)
	return p, nil
}

// SaveIncidentSummary sets the one line strangers read for an incident the page shows now, or with an empty summary
// puts the default back (stacks:publish, from a person's own device).
func (s *Service) SaveIncidentSummary(own identity.OwnDevice, projectID, incidentID, summary string) error {
	ctx := own.Context()
	if err := s.requireStatusWriter(ctx, projectID); err != nil {
		return err
	}
	line := strings.TrimSpace(summary)
	if line != "" {
		var err error
		if line, err = statusLine(summary, "summary", MaxIncidentSummary); err != nil {
			return err
		}
	}
	p, err := s.statusPages.StatusPage(ctx, projectID)
	if err != nil {
		return fmt.Errorf("status page of project %s: %w", projectID, err)
	}
	_, incidents, err := s.statusOf(ctx, projectID, p.Stacks)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(incidents, func(i StatusIncident) bool { return i.ID == incidentID })
	if at < 0 {
		return fmt.Errorf("incident %s: %w", incidentID, apperrs.ErrNotFound)
	}
	if _, err := s.publishableStack(ctx, projectID, incidents[at].StackID); err != nil {
		return err
	}
	evt, err := s.statusChanged(ctx, projectID, p.Public)
	if err != nil {
		return err
	}
	if err := s.statusPages.SaveIncidentSummary(ctx, projectID, incidentID, line, actorID(ctx), s.now().UTC(), evt); err != nil {
		return fmt.Errorf("save summary of incident %s: %w", incidentID, err)
	}
	return nil
}

// PublicStatus is the page at site as a stranger reads it. The page itself is read fresh every time, so one switched
// off or in an archived workspace is not found on the next request; what it shows is read at most once per
// statusCacheFor and page version.
func (s *Service) PublicStatus(ctx context.Context, site string) (*PublicStatus, error) {
	if s.statusPages == nil || !statusSite.MatchString(site) {
		return nil, fmt.Errorf("status page %s: %w", site, apperrs.ErrNotFound)
	}
	p, err := s.statusPages.StatusPageBySite(ctx, site)
	if err != nil {
		return nil, fmt.Errorf("status page %s: %w", site, err)
	}
	now := s.now().UTC()
	s.statusCache.mu.Lock()
	c, ok := s.statusCache.pages[p.ProjectID]
	s.statusCache.mu.Unlock()
	if ok && c.version == p.Version && now.Sub(c.at) < statusCacheFor {
		return c.status, nil
	}
	listed, err := s.statusPages.StatusStacks(ctx, p.ProjectID)
	if err != nil {
		return nil, fmt.Errorf("stacks of status page %s: %w", site, err)
	}
	stacks, incidents, err := s.statusOf(ctx, p.ProjectID, listed)
	if err != nil {
		return nil, err
	}
	out := &PublicStatus{Title: p.Title, Stacks: stacks, ReadAt: now}
	for _, st := range stacks {
		out.State = cmp.Or(out.State, StatusOperational)
		out.State = worse(out.State, st.State)
	}
	for _, i := range incidents {
		if i.EndedAt == nil {
			out.Open = append(out.Open, i)
			continue
		}
		out.Past = append(out.Past, i)
	}
	s.statusCache.mu.Lock()
	if len(s.statusCache.pages) >= statusCacheSize {
		s.statusCache.pages = map[string]cachedStatus{}
	}
	s.statusCache.pages[p.ProjectID] = cachedStatus{version: p.Version, at: now, status: out}
	s.statusCache.mu.Unlock()
	return out, nil
}

// statusOf reads the listed stacks' stretches in one statement and folds them into each stack's state and the
// incidents, open first then newest first, with their summaries.
func (s *Service) statusOf(ctx context.Context, projectID string, listed []StatusPageStack) ([]PublicStatusStack, []StatusIncident, error) {
	stretches, err := s.statusPages.StatusStretches(ctx, projectID, s.now().Add(-statusWindow), statusStretches)
	if err != nil {
		return nil, nil, fmt.Errorf("stretches of status page %s: %w", projectID, err)
	}
	incidents := foldIncidents(listed, stretches)
	if len(incidents) > statusIncidents {
		incidents = incidents[:statusIncidents]
	}
	idList := make([]string, len(incidents))
	for i, inc := range incidents {
		idList[i] = inc.ID
	}
	summaries, err := s.statusPages.IncidentSummaries(ctx, projectID, idList)
	if err != nil {
		return nil, nil, fmt.Errorf("summaries of status page %s: %w", projectID, err)
	}
	for i := range incidents {
		incidents[i].Summary = defaultSummary[incidents[i].State]
		if line, ok := summaries[incidents[i].ID]; ok {
			incidents[i].Summary, incidents[i].Written = line, true
		}
	}
	stacks := make([]PublicStatusStack, len(listed))
	for i, l := range listed {
		stacks[i] = PublicStatusStack{Name: l.Name, State: StatusOperational}
		for _, inc := range incidents {
			if inc.StackID == l.StackID && inc.EndedAt == nil {
				stacks[i].State = worse(stacks[i].State, inc.State)
			}
		}
	}
	return stacks, incidents, nil
}

// foldIncidents joins each listed stack's overlapping stretches into one incident: a failing check is the stack down
// from outside, a crashed service or an error-rate episode is it degraded. An open incident is as bad as the stretches
// still open, so a recovered check inside a longer outage stops reading as down; a past one keeps the worst it was.
func foldIncidents(listed []StatusPageStack, stretches []StatusStretch) []StatusIncident {
	byStack := map[string][]StatusStretch{}
	for _, st := range stretches {
		byStack[st.StackID] = append(byStack[st.StackID], st)
	}
	out := []StatusIncident{}
	for _, l := range listed {
		own := byStack[l.StackID]
		slices.SortFunc(own, func(a, b StatusStretch) int { return a.StartedAt.Compare(b.StartedAt) })
		var cur *StatusIncident
		var openState StatusState
		push := func() {
			if cur == nil {
				return
			}
			if cur.EndedAt == nil {
				cur.State = openState
			}
			out = append(out, *cur)
		}
		for _, st := range own {
			state := StatusDegraded
			if st.Kind == "check" {
				state = StatusDown
			}
			if cur == nil || (cur.EndedAt != nil && st.StartedAt.After(*cur.EndedAt)) {
				push()
				cur, openState = &StatusIncident{ID: st.ID, StackID: l.StackID, Name: l.Name, State: state, StartedAt: st.StartedAt, EndedAt: st.EndedAt}, StatusOperational
			}
			cur.State = worse(cur.State, state)
			cur.EndedAt = laterEnd(cur.EndedAt, st.EndedAt)
			if st.EndedAt == nil {
				openState = worse(openState, state)
			}
		}
		push()
	}
	slices.SortFunc(out, func(a, b StatusIncident) int {
		if (a.EndedAt == nil) != (b.EndedAt == nil) {
			if a.EndedAt == nil {
				return -1
			}
			return 1
		}
		if c := b.StartedAt.Compare(a.StartedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

// laterEnd is when two overlapping stretches are both over: never while either is open.
func laterEnd(a, b *time.Time) *time.Time {
	if a == b {
		return a
	}
	if a == nil || b == nil {
		return nil
	}
	if b.After(*a) {
		return b
	}
	return a
}

func worse(a, b StatusState) StatusState {
	rank := map[StatusState]int{StatusOperational: 0, StatusDegraded: 1, StatusDown: 2}
	if rank[b] > rank[a] {
		return b
	}
	return a
}

// statusStacksOf checks the listed stacks: at most MaxStatusStacks, each once, each a stack of the project the caller
// reads and may publish through the stack's own rules, each under a one-line name.
func (s *Service) statusStacksOf(ctx context.Context, projectID string, in []StatusPageStack) ([]StatusPageStack, error) {
	if len(in) > MaxStatusStacks {
		return nil, fmt.Errorf("%w: a status page lists at most %d stacks", apperrs.ErrInvalid, MaxStatusStacks)
	}
	out := make([]StatusPageStack, 0, len(in))
	seen := map[string]bool{}
	for _, l := range in {
		if seen[l.StackID] {
			return nil, fmt.Errorf("%w: a stack is listed twice", apperrs.ErrInvalid)
		}
		seen[l.StackID] = true
		name, err := statusLine(l.Name, "stack's display name", MaxStatusName)
		if err != nil {
			return nil, err
		}
		st, err := s.publishableStack(ctx, projectID, l.StackID)
		if err != nil {
			return nil, err
		}
		out = append(out, StatusPageStack{StackID: st.ID, Name: name})
	}
	return out, nil
}

// publishableStack is a stack of projectID the caller reads and may put on the page: a rule on the stack that denies
// stacks:publish holds it back, whatever the caller's role holds on the project.
func (s *Service) publishableStack(ctx context.Context, projectID, stackID string) (*Stack, error) {
	st, err := s.stacks.GetByID(ctx, stackID)
	if err != nil {
		return nil, fmt.Errorf("stack %s: %w", stackID, err)
	}
	if st.ProjectID != projectID {
		return nil, fmt.Errorf("stack %s: %w", stackID, apperrs.ErrNotFound)
	}
	if err := s.requireStack(ctx, st, permissions.StacksRead); err != nil {
		return nil, err
	}
	if err := s.requireStack(ctx, st, permissions.StacksPublish); err != nil {
		return nil, err
	}
	return st, nil
}

// statusLine is text strangers read, typed by an Owner: one line, no control characters, at most max characters.
func statusLine(raw, what string, maxRunes int) (string, error) {
	line := strings.TrimSpace(raw)
	if line == "" {
		return "", fmt.Errorf("%w: the %s is required", apperrs.ErrInvalid, what)
	}
	if utf8.RuneCountInString(line) > maxRunes {
		return "", fmt.Errorf("%w: the %s is at most %d characters", apperrs.ErrInvalid, what, maxRunes)
	}
	if strings.ContainsFunc(line, unicode.IsControl) {
		return "", fmt.Errorf("%w: the %s is one line", apperrs.ErrInvalid, what)
	}
	return line, nil
}

func (s *Service) requireStatusPages(ctx context.Context, projectID string, action permissions.Action) error {
	if s.statusPages == nil {
		return fmt.Errorf("%w: status pages are not available on this server", apperrs.ErrInvalid)
	}
	if strings.TrimSpace(projectID) == "" {
		return fmt.Errorf("%w: project id is required", apperrs.ErrInvalid)
	}
	return s.requireIn(ctx, projectID, action)
}

var errStatusPageOnOwnDevice = fmt.Errorf("%w: only a person signed in as themselves changes a status page; a token, an agent's sign-in, an automation or viewing as someone can't", apperrs.ErrForbidden)

// requireStatusWriter is stacks:publish from a person's own device: what a status page shows is read by strangers,
// so no token, agent's sign-in, automation or view-as changes it, however much it may do elsewhere.
func (s *Service) requireStatusWriter(ctx context.Context, projectID string) error {
	return s.requireStatusPages(ctx, projectID, permissions.StacksPublish)
}

func (s *Service) statusChanged(ctx context.Context, projectID string, public bool) (eventbus.OutboxEvent, error) {
	e := StatusPageChangedEvent{ProjectID: projectID, Public: public, ActorID: actorID(ctx)}
	if s.projects != nil {
		ws, err := s.projects.WorkspaceOf(ctx, projectID)
		if err != nil {
			return eventbus.OutboxEvent{}, fmt.Errorf("find workspace of project %s: %w", projectID, err)
		}
		e.WorkspaceID = ws
	}
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicStatusPageChanged, Payload: e}, nil
}

// withStatusURL sets the page's address while it is public, a path alone when the instance has no address yet.
func (s *Service) withStatusURL(ctx context.Context, p *StatusPage) {
	p.Public, p.URL = p.Site != "", ""
	if !p.Public {
		return
	}
	p.URL = StatusPath + p.Site
	if s.instanceURL == nil {
		return
	}
	if base, err := s.instanceURL(ctx); err == nil && base != "" {
		p.URL = strings.TrimRight(base, "/") + p.URL
	}
}

func newStatusSite() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("make status page address: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func actorID(ctx context.Context) string {
	a, _ := identity.ActorFromCtx(ctx)
	return a.ID
}
