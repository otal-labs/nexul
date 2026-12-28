package composite

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/otal-labs/nexul/internal/codereview"
	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/issuesync"
	"github.com/otal-labs/nexul/internal/platform/colors"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

// rows is an ordered in-memory table; its order stands in for the stored position.
type rows[T any] struct {
	items []T
	id    func(T) string
}

func (r *rows[T]) get(id string) (T, error) {
	for _, it := range r.items {
		if r.id(it) == id {
			return it, nil
		}
	}
	var zero T
	return zero, apperrs.ErrNotFound
}

func (r *rows[T]) put(v T) error {
	for i, it := range r.items {
		if r.id(it) == r.id(v) {
			r.items[i] = v
			return nil
		}
	}
	r.items = append(r.items, v)
	return nil
}

func (r *rows[T]) remove(id string) error {
	n := len(r.items)
	r.items = slices.DeleteFunc(r.items, func(it T) bool { return r.id(it) == id })
	if len(r.items) == n {
		return apperrs.ErrNotFound
	}
	return nil
}

func (r *rows[T]) where(keep func(T) bool) []T {
	var out []T
	for _, it := range r.items {
		if keep(it) {
			out = append(out, it)
		}
	}
	return out
}

func (r *rows[T]) reorder(ids []string) error {
	slices.SortStableFunc(r.items, func(a, b T) int { return slices.Index(ids, r.id(a)) - slices.Index(ids, r.id(b)) })
	return nil
}

// world is the one store behind every fake repo, so a move in one domain shows in the other, as in SQLite.
type world struct {
	// capacity, when set, refuses a new ticket once this many exist, so a test can fail a batch part way.
	capacity   int
	tickets    map[string]*tickets.Ticket
	order      []string
	links      []tickets.TicketLink
	prs        map[string][]tickets.PRLink
	branches   map[string][]tickets.BranchLink
	labelColor map[string]colors.Color
	projects   rows[*workspace.Project]
	stacks     map[string]string
	repos      map[string][]workspace.RepoRef
	statuses   rows[*workspace.Status]
	categories rows[*workspace.Category]
	usage      workspace.TicketUsage
	types      rows[*workspace.TicketType]
	reviews    map[string][]*codereview.CodeReview
	owner      bool
	denied     permissions.Action
	target     tickets.TestTarget
	fail       string
	gets       int // ticket reads by id, so a test can pin how often a tool loads each ticket
	moves      []eventbus.OutboxEvent
	placed     tickets.Neighbours
	versions   map[string][]tickets.DescriptionVersion // newest last, as the store keeps a ticket's description versions
	changes    map[string][]tickets.Change
	between    func()
}

var errBoom = errors.New("storage is down")

// meanwhile runs what someone else does between a tool's read and its write.
func (w *world) meanwhile() {
	if w.between != nil {
		w.between()
	}
}

// check fails the fake method named by fail, so a test can reach each storage error path.
func (w *world) check(method string) error {
	if w.fail == method {
		return errBoom
	}
	return nil
}

type fixture struct {
	w        *world
	tickets  *tickets.Service
	projects *workspace.Service
	reviews  *codereview.Service
	folders  *docFolders
	syncs    *issuesync.Service
}

// newFixture seeds project REF with three columns, two types, a category, and tickets REF-1 (todo) and REF-2 (done).
func newFixture(t *testing.T) fixture {
	t.Helper()
	w := &world{
		tickets: map[string]*tickets.Ticket{}, prs: map[string][]tickets.PRLink{}, branches: map[string][]tickets.BranchLink{},
		labelColor: map[string]colors.Color{}, repos: map[string][]workspace.RepoRef{}, reviews: map[string][]*codereview.CodeReview{},
		projects:   rows[*workspace.Project]{id: func(p *workspace.Project) string { return p.ID }},
		statuses:   rows[*workspace.Status]{id: func(s *workspace.Status) string { return s.ID }},
		categories: rows[*workspace.Category]{id: func(c *workspace.Category) string { return c.ID }},
		types:      rows[*workspace.TicketType]{id: func(tt *workspace.TicketType) string { return tt.ID }},
		owner:      true,
		versions:   map[string][]tickets.DescriptionVersion{}, changes: map[string][]tickets.Change{},
		stacks: map[string]string{},
	}
	must(t, w.projects.put(&workspace.Project{ID: "p-1", Name: "Backend", Prefix: "REF", WorkspaceID: "ws-1", Icon: workspace.ProjectIconServer, TestsLocation: workspace.TestsLocationSame}))
	must(t, w.projects.put(&workspace.Project{ID: "p-2", Name: "Frontend", Prefix: "WEB", WorkspaceID: "ws-1"}))
	for _, s := range []*workspace.Status{
		{ID: "st-todo", ProjectID: "p-1", Name: "Todo", Kind: workspace.StatusKindBacklog, Icon: workspace.StatusIconTodo},
		{ID: "st-doing", ProjectID: "p-1", Name: "Doing", Kind: workspace.StatusKindProgress},
		{ID: "st-done", ProjectID: "p-1", Name: "Shipped", Kind: workspace.StatusKindDone},
		{ID: "st-web", ProjectID: "p-2", Name: "Web todo", Kind: workspace.StatusKindBacklog},
	} {
		must(t, w.statuses.put(s))
	}
	must(t, w.types.put(&workspace.TicketType{ID: "tt-task", ProjectID: "p-1", Name: "task", Color: colors.Cyan, BodyTemplate: "## What needs doing\n"}))
	must(t, w.types.put(&workspace.TicketType{ID: "tt-bug", ProjectID: "p-1", Name: "bug"}))
	must(t, w.categories.put(&workspace.Category{ID: "c-1", ProjectID: "p-1", Name: "Sprint 1", Color: colors.Lime}))
	w.addTicket(&tickets.Ticket{ID: "t-1", ProjectID: "p-1", Title: "Login times out", Body: "On slow networks.", Status: "st-todo", TypeID: "tt-task", CategoryID: "c-1", Developer: "oscar", Labels: []string{"urgent"}})
	w.addTicket(&tickets.Ticket{ID: "t-2", ProjectID: "p-1", Title: "Sign-in page", Status: "st-done"})

	ts := tickets.NewService(ticketRepo{w: w}, statusStore{w}, nil)
	ts.SetTicketTypes(typeLookup{w})
	ts.SetGate(allowGate{})
	ts.SetTesting(tickets.Testing{Targets: testTargets{w}})
	ws := workspace.NewService(projectRepo{w: w}, categoryRepo{w: w}, typeRepo{w}, statusRepo{w}, ownerGate{w}, workspaceGate{})
	ws.SetTicketProjects(ticketProjects{w})
	reviews := codereview.NewService(reviewRepo{w: w})
	reviews.SetGate(allowGate{})
	folders := &docFolders{items: []*docs.Folder{
		{ID: "f-main", ProjectID: "p-1", Name: "Main", IsDefault: true},
		{ID: "f-web", ProjectID: "p-2", Name: "Main", IsDefault: true},
	}}
	syncs := issuesync.New(issuesync.Deps{Repo: &issueSyncRepo{}, Repos: issueRepos{projectRepo{w: w}}, Gate: ownerProjectGate{w}})
	return fixture{w: w, tickets: ts, projects: ws, reviews: reviews, folders: folders, syncs: syncs}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (w *world) addTicket(t *tickets.Ticket) {
	n := 1
	for _, other := range w.tickets {
		if other.ProjectID == t.ProjectID {
			n++
		}
	}
	t.Number = n
	w.tickets[t.ID] = t
	w.order = append(w.order, t.ID)
	w.versions[t.ID] = []tickets.DescriptionVersion{{TicketID: t.ID, Version: 1, Body: t.Body}}
}

func (w *world) linked(id string) *tickets.LinkedTicket {
	t, ok := w.tickets[id]
	if !ok {
		return nil
	}
	l := &tickets.LinkedTicket{ID: t.ID, ProjectID: t.ProjectID, Number: t.Number, Title: t.Title, Status: t.Status}
	if p, err := w.projects.get(t.ProjectID); err == nil {
		l.Prefix = p.Prefix
	}
	if s, err := w.statuses.get(string(t.Status)); err == nil {
		l.Done = s.Kind == workspace.StatusKindDone
	}
	return l
}

func (f fixture) ticketTools() []mcptool.Tool {
	return TicketTools(f.tickets, f.projects, f.reviews)
}

func (f fixture) projectTools() []mcptool.Tool {
	return ProjectTools(f.projects, f.tickets, f.folders, f.syncs, nil, nil, nil)
}

func call(t *testing.T, ctx context.Context, tools []mcptool.Tool, name, args string) (any, error) {
	t.Helper()
	for _, tool := range tools {
		if tool.Name == name {
			return tool.Call(ctx, json.RawMessage(args))
		}
	}
	t.Fatalf("tool %s not found", name)
	return nil, nil
}

func asUser(ctx context.Context) context.Context {
	return identity.WithActor(ctx, identity.Actor{ID: "u-1"})
}

func anonymous(ctx context.Context) context.Context { return ctx }

type ticketRepo struct {
	tickets.Repo
	w *world
}

// StrangerWritten: a ticket mailed in is a stranger's.
func (r ticketRepo) StrangerWritten(_ context.Context, ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, id := range ids {
		t, ok := r.w.tickets[id]
		out[id] = ok && t.Reporter.Kind == tickets.ReporterKindEmail
	}
	return out, nil
}

func (r ticketRepo) Create(_ context.Context, t *tickets.Ticket, _ ...eventbus.OutboxEvent) error {
	if r.w.capacity > 0 && len(r.w.tickets) >= r.w.capacity {
		return fmt.Errorf("%w: the project is full", apperrs.ErrConflict)
	}
	r.w.addTicket(t)
	return nil
}

func (r ticketRepo) CreateWithLinks(ctx context.Context, t *tickets.Ticket, links []tickets.TicketLink, _ ...eventbus.OutboxEvent) error {
	r.w.addTicket(t)
	r.w.links = append(r.w.links, links...)
	return nil
}

// TakeClaim and ReleaseClaim hold a claim in memory; the conditional writes are storage's, tested there.
func (r ticketRepo) TakeClaim(_ context.Context, id, _ string, c tickets.Claim, _ time.Time, _ ...eventbus.OutboxEvent) error {
	r.w.tickets[id].Claim = &c
	return nil
}

func (r ticketRepo) ReleaseClaim(_ context.Context, id string, _ ...eventbus.OutboxEvent) (bool, error) {
	r.w.tickets[id].Claim = nil
	return true, nil
}

func (r ticketRepo) GetByID(_ context.Context, id string) (*tickets.Ticket, error) {
	r.w.gets++
	t, ok := r.w.tickets[id]
	if !ok {
		return nil, apperrs.ErrNotFound
	}
	c := *t
	c.Labels = slices.Clone(t.Labels)
	return &c, nil
}

func (r ticketRepo) ListByKey(ctx context.Context, prefix string, number int) ([]tickets.KeyMatch, error) {
	var out []tickets.KeyMatch
	for _, id := range r.w.order {
		l := r.w.linked(id)
		if l == nil || l.Prefix != prefix || l.Number != number {
			continue
		}
		t, err := r.GetByID(ctx, id)
		if err != nil {
			return nil, err
		}
		p, err := r.w.projects.get(t.ProjectID)
		if err != nil {
			return nil, err
		}
		out = append(out, tickets.KeyMatch{Ticket: t, WorkspaceID: p.WorkspaceID, WorkspaceSlug: p.WorkspaceID})
	}
	return out, nil
}

func (r ticketRepo) filter(keep func(*tickets.Ticket) bool) []*tickets.Ticket {
	var out []*tickets.Ticket
	for _, id := range r.w.order {
		if t, ok := r.w.tickets[id]; ok && keep(t) {
			out = append(out, t)
		}
	}
	return out
}

func (r ticketRepo) List(context.Context) ([]*tickets.Ticket, error) {
	if err := r.w.check("List"); err != nil {
		return nil, err
	}
	return r.filter(func(*tickets.Ticket) bool { return true }), nil
}

func (r ticketRepo) ListByProject(_ context.Context, projectID string) ([]*tickets.Ticket, error) {
	if err := r.w.check("ListByProject"); err != nil {
		return nil, err
	}
	return r.filter(func(t *tickets.Ticket) bool { return t.ProjectID == projectID }), nil
}

func (r ticketRepo) ListByProjectWithoutBody(ctx context.Context, projectID string) ([]*tickets.Ticket, error) {
	return r.ListByProject(ctx, projectID)
}

func (r ticketRepo) ListOpenByProject(ctx context.Context, projectID string) ([]*tickets.Ticket, error) {
	return r.ListByProject(ctx, projectID)
}

func (r ticketRepo) OpenFeedbackTicket(_ context.Context, projectID, docID string) (string, error) {
	for _, t := range r.filter(func(t *tickets.Ticket) bool {
		return t.ProjectID == projectID && t.DocID == docID && slices.Contains(t.Labels, tickets.FeedbackLabel)
	}) {
		return t.ID, nil
	}
	return "", nil
}

// feedbackDocs knows doc d-1, in project p-1, and keeps what reports post on ticket threads.
type feedbackDocs struct{ posts *[]string }

func (feedbackDocs) RequireReadable(ctx context.Context, docID string) error {
	_, err := feedbackDocs{}.ProjectOf(ctx, docID)
	return err
}

func (feedbackDocs) ProjectOf(_ context.Context, docID string) (string, error) {
	if docID != "d-1" {
		return "", apperrs.ErrNotFound
	}
	return "p-1", nil
}

func (d feedbackDocs) PostToTicketThread(_ context.Context, t *tickets.Ticket, _, body string) error {
	*d.posts = append(*d.posts, t.ID+": "+body)
	return nil
}

func (r ticketRepo) ListByDoc(_ context.Context, docID string) ([]*tickets.Ticket, error) {
	return r.filter(func(t *tickets.Ticket) bool { return t.DocID == docID }), nil
}

func (r ticketRepo) Search(_ context.Context, scope tickets.TicketScope, _, query string, limit int) ([]tickets.SearchResult, error) {
	if err := r.w.check("Search"); err != nil {
		return nil, err
	}
	var out []tickets.SearchResult
	for _, t := range r.filter(func(t *tickets.Ticket) bool {
		return (scope.All || slices.Contains(scope.ProjectIDs, t.ProjectID)) && strings.Contains(strings.ToLower(t.Title+" "+t.Body), strings.ToLower(query))
	}) {
		out = append(out, tickets.SearchResult{ID: t.ID, Title: t.Title})
	}
	return out[:min(limit, len(out))], nil
}

func (r ticketRepo) edit(id string, change func(*tickets.Ticket)) error {
	t, ok := r.w.tickets[id]
	if !ok {
		return apperrs.ErrNotFound
	}
	change(t)
	return nil
}

func (r ticketRepo) UpdateTicket(_ context.Context, id string, title, body *string, _ tickets.SaveGuard, changes []tickets.Change, credit *tickets.Credit, events tickets.SavedEvents) error {
	if err := r.w.check("UpdateTicket"); err != nil {
		return err
	}
	err := r.edit(id, func(t *tickets.Ticket) {
		t.Title, t.Body = valueOr(title, t.Title), valueOr(body, t.Body)
		if events != nil {
			events(t.Title, t.Body)
		}
	})
	if err != nil {
		return err
	}
	r.w.changes[id] = append(slices.Clone(changes), r.w.changes[id]...)
	versions := r.w.versions[id]
	if credit == nil || (len(versions) > 0 && versions[len(versions)-1].Body == *body) {
		return nil
	}
	r.w.versions[id] = append(versions, tickets.DescriptionVersion{TicketID: id, Version: len(versions) + 1, Body: *body, EditorIDs: credit.EditorIDs, Via: credit.Via})
	return nil
}

func (r ticketRepo) ListDescriptionVersions(_ context.Context, id string) ([]tickets.VersionSummary, error) {
	out := []tickets.VersionSummary{}
	for _, v := range slices.Backward(r.w.versions[id]) {
		out = append(out, tickets.VersionSummary{Version: v.Version, EditorIDs: v.EditorIDs, Via: v.Via})
	}
	return out, nil
}

func (r ticketRepo) GetDescriptionVersion(_ context.Context, id string, version int) (*tickets.DescriptionVersion, error) {
	for _, v := range r.w.versions[id] {
		if v.Version == version {
			return &v, nil
		}
	}
	return nil, apperrs.ErrNotFound
}

func (r ticketRepo) ListChanges(_ context.Context, id string) ([]tickets.Change, error) {
	return slices.Clone(r.w.changes[id]), nil
}

func (r ticketRepo) UpdateStatus(_ context.Context, id string, status tickets.Status, _ tickets.UnblockedEvents, _ []tickets.Change, evts ...eventbus.OutboxEvent) error {
	r.w.moves = append(r.w.moves, evts...)
	return r.edit(id, func(t *tickets.Ticket) { t.Status = status })
}

func (r ticketRepo) SetPosition(_ context.Context, id string, position int, _ time.Time, _ func(tickets.Cell) eventbus.OutboxEvent) error {
	return r.edit(id, func(t *tickets.Ticket) { t.Position = position })
}

func (r ticketRepo) SetNeighbours(_ context.Context, id string, next tickets.Neighbours, _ time.Time, _ func(tickets.Cell) eventbus.OutboxEvent) error {
	r.w.placed = next
	return r.edit(id, func(*tickets.Ticket) {})
}

func (r ticketRepo) UpdateType(_ context.Context, id, typeID string, _ []tickets.Change, _ ...eventbus.OutboxEvent) error {
	return r.edit(id, func(t *tickets.Ticket) { t.TypeID = typeID })
}

func (r ticketRepo) UpdateDoc(_ context.Context, id, docID string, _ []tickets.Change, _ ...eventbus.OutboxEvent) error {
	return r.edit(id, func(t *tickets.Ticket) { t.DocID = docID })
}

func (r ticketRepo) UpdatePerson(_ context.Context, id string, role tickets.Role, p tickets.Person, _ []tickets.Change, _ ...eventbus.OutboxEvent) error {
	return r.edit(id, func(t *tickets.Ticket) {
		if role == tickets.RoleTester {
			t.Tester, t.TesterID = p.Login, p.ID
			return
		}
		t.Developer, t.DeveloperID = p.Login, p.ID
	})
}

func (r ticketRepo) AddLabel(_ context.Context, id, label string, _ []tickets.Change, _ ...eventbus.OutboxEvent) error {
	return r.edit(id, func(t *tickets.Ticket) {
		if !slices.Contains(t.Labels, label) {
			t.Labels = append(t.Labels, label)
		}
	})
}

func (r ticketRepo) RemoveLabel(_ context.Context, id, label string, _ []tickets.Change, _ ...eventbus.OutboxEvent) error {
	return r.edit(id, func(t *tickets.Ticket) {
		t.Labels = slices.DeleteFunc(t.Labels, func(l string) bool { return l == label })
	})
}

func (r ticketRepo) SetLabelColor(_ context.Context, projectID, label string, color colors.Color, _ ...eventbus.OutboxEvent) error {
	r.w.labelColor[projectID+"/"+label] = color
	return nil
}

func (r ticketRepo) LabelColors(_ context.Context, projectID string, labels []string) (map[string]colors.Color, error) {
	if err := r.w.check("LabelColors"); err != nil {
		return nil, err
	}
	out := map[string]colors.Color{}
	for _, l := range labels {
		if c, ok := r.w.labelColor[projectID+"/"+l]; ok {
			out[l] = c
		}
	}
	return out, nil
}

func (r ticketRepo) ListLabelNames(_ context.Context, scope tickets.TicketScope) ([]string, error) {
	if err := r.w.check("ListLabelNames"); err != nil {
		return nil, err
	}
	var out []string
	for _, t := range r.filter(func(t *tickets.Ticket) bool { return scope.All || slices.Contains(scope.ProjectIDs, t.ProjectID) }) {
		out = append(out, t.Labels...)
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

func (r ticketRepo) ColoredLabels(_ context.Context, projectID string) ([]string, error) {
	var out []string
	for key := range r.w.labelColor {
		if l, ok := strings.CutPrefix(key, projectID+"/"); ok {
			out = append(out, l)
		}
	}
	return out, nil
}

func (r ticketRepo) DeleteUnusedLabel(_ context.Context, projectID, label string, _ ...eventbus.OutboxEvent) (bool, error) {
	if len(r.filter(func(t *tickets.Ticket) bool { return t.ProjectID == projectID && slices.Contains(t.Labels, label) })) > 0 {
		return false, nil
	}
	_, ok := r.w.labelColor[projectID+"/"+label]
	delete(r.w.labelColor, projectID+"/"+label)
	return ok, nil
}

func (r ticketRepo) LinkPR(_ context.Context, id string, ref tickets.PRRef, state tickets.PRState) error {
	r.w.prs[id] = append(r.w.prs[id], tickets.PRLink{PRRef: ref, State: state})
	return nil
}

func (r ticketRepo) UnlinkPR(_ context.Context, id string, ref tickets.PRRef) error {
	r.w.prs[id] = slices.DeleteFunc(r.w.prs[id], func(l tickets.PRLink) bool {
		return l.Owner == ref.Owner && l.Repo == ref.Repo && l.Number == ref.Number
	})
	return nil
}

func (r ticketRepo) UnlinkBranch(_ context.Context, id string, link tickets.BranchLink) error {
	r.w.branches[id] = slices.DeleteFunc(r.w.branches[id], func(l tickets.BranchLink) bool { return l == link })
	return nil
}

func (r ticketRepo) ListPRLinks(_ context.Context, id string) ([]tickets.PRLink, error) {
	if err := r.w.check("ListPRLinks"); err != nil {
		return nil, err
	}
	return r.w.prs[id], nil
}

func (r ticketRepo) LinkBranch(_ context.Context, id string, link tickets.BranchLink) error {
	r.w.branches[id] = append(r.w.branches[id], link)
	return nil
}

func (r ticketRepo) ListBranchLinks(_ context.Context, id string) ([]tickets.BranchLink, error) {
	return r.w.branches[id], nil
}

func (r ticketRepo) ListLinkEnds(_ context.Context, id string) (from, to []tickets.LinkEnd, err error) {
	if err := r.w.check("ListLinkEnds"); err != nil {
		return nil, nil, err
	}
	for _, l := range r.w.links {
		if l.TicketID == id {
			from = append(from, tickets.LinkEnd{Kind: l.Kind, Ticket: r.w.linked(l.TargetID)})
		}
		if l.TargetID == id {
			to = append(to, tickets.LinkEnd{Kind: l.Kind, Ticket: r.w.linked(l.TicketID)})
		}
	}
	return from, to, nil
}

func (r ticketRepo) BlockerIDs(_ context.Context, id string) ([]string, error) {
	var out []string
	for _, l := range r.w.links {
		if l.TicketID == id && l.Kind == tickets.LinkBlockedBy {
			out = append(out, l.TargetID)
		}
	}
	return out, nil
}

func (ticketRepo) SameWorkspace(context.Context, string, string) (bool, error) { return true, nil }

func sameLink(a, b tickets.TicketLink) bool {
	return a.TicketID == b.TicketID && a.Kind == b.Kind && (a.Kind == tickets.LinkFoundIn || a.TargetID == b.TargetID)
}

func (r ticketRepo) PutLink(_ context.Context, link tickets.TicketLink, _ []tickets.Change, _ ...eventbus.OutboxEvent) error {
	r.w.links = slices.DeleteFunc(r.w.links, func(l tickets.TicketLink) bool { return sameLink(l, link) })
	r.w.links = append(r.w.links, link)
	return nil
}

func (r ticketRepo) DeleteLink(_ context.Context, link tickets.TicketLink, _ tickets.UnblockedEvents, _ []tickets.Change, _ ...eventbus.OutboxEvent) (bool, error) {
	n := len(r.w.links)
	r.w.links = slices.DeleteFunc(r.w.links, func(l tickets.TicketLink) bool { return sameLink(l, link) })
	return len(r.w.links) < n, nil
}

// Page keeps the world's tickets f names, in the order they were added; access is the storage tests' to cover.
func (r ticketRepo) Page(ctx context.Context, f tickets.TicketFilter, _ tickets.TicketScope, w paging.Window) ([]*tickets.Ticket, int, error) {
	if err := r.w.check(map[bool]string{false: "List", true: "Search"}[f.Query != ""]); err != nil {
		return nil, 0, err
	}
	blockers, err := r.UnclearedBlockers(ctx, tickets.TicketScope{All: true})
	if err != nil {
		return nil, 0, err
	}
	all := r.filter(func(t *tickets.Ticket) bool {
		return (f.ProjectID == "" || t.ProjectID == f.ProjectID) && (f.DocID == "" || t.DocID == f.DocID) &&
			strings.Contains(strings.ToLower(t.Title+" "+t.Body), strings.ToLower(f.Query)) &&
			(!f.BlockedOnly || len(blockers[t.ID]) > 0) && dueWithin(f, t) && onBoard(f, t)
	})
	if f.DueFrom != "" || f.DueTo != "" {
		slices.SortStableFunc(all, func(a, b *tickets.Ticket) int { return strings.Compare(a.DueOn+a.ID, b.DueOn+b.ID) })
	}
	return all[min(w.Offset, len(all)):min(w.Offset+w.Limit, len(all))], len(all), nil
}

func (r ticketRepo) UnclearedBlockersOf(ctx context.Context, ids []string) (map[string][]tickets.LinkedTicket, error) {
	all, err := r.UnclearedBlockers(ctx, tickets.TicketScope{All: true})
	if err != nil {
		return nil, err
	}
	out := map[string][]tickets.LinkedTicket{}
	for _, id := range ids {
		if bs, ok := all[id]; ok {
			out[id] = bs
		}
	}
	return out, nil
}

func (r ticketRepo) UnclearedBlockers(_ context.Context, scope tickets.TicketScope) (map[string][]tickets.LinkedTicket, error) {
	if err := r.w.check("UnclearedBlockers"); err != nil {
		return nil, err
	}
	out := map[string][]tickets.LinkedTicket{}
	for _, l := range r.w.links {
		if b := r.w.linked(l.TargetID); l.Kind == tickets.LinkBlockedBy && b != nil && !b.Cleared() && (scope.All || slices.Contains(scope.ProjectIDs, b.ProjectID)) {
			out[l.TicketID] = append(out[l.TicketID], *b)
		}
	}
	return out, nil
}

type statusStore struct{ w *world }

func (s statusStore) Columns(_ context.Context, projectID string) ([]tickets.Column, error) {
	var out []tickets.Column
	for _, st := range s.w.statuses.where(func(st *workspace.Status) bool { return st.ProjectID == projectID }) {
		out = append(out, tickets.Column{ID: st.ID, Name: st.Name})
	}
	return out, nil
}

func (s statusStore) Name(_ context.Context, id string) (string, error) {
	st, err := s.w.statuses.get(id)
	if err != nil {
		return "", err
	}
	return st.Name, nil
}

func (s statusStore) FirstStatus(_ context.Context, projectID string) (string, error) {
	for _, st := range s.w.statuses.where(func(st *workspace.Status) bool { return st.ProjectID == projectID }) {
		return st.ID, nil
	}
	return "", nil
}

type typeLookup struct{ w *world }

func (l typeLookup) FirstType(_ context.Context, projectID string) (string, error) {
	for _, tt := range l.w.types.where(func(tt *workspace.TicketType) bool { return tt.ProjectID == projectID }) {
		return tt.ID, nil
	}
	return "", nil
}

func (l typeLookup) TypeName(_ context.Context, id string) (string, error) {
	tt, err := l.w.types.get(id)
	if err != nil {
		return "", err
	}
	return tt.Name, nil
}

func (l typeLookup) TypeProject(_ context.Context, id string) (string, error) {
	tt, err := l.w.types.get(id)
	if err != nil {
		return "", err
	}
	return tt.ProjectID, nil
}

func (l typeLookup) BodyTemplate(_ context.Context, id string) (string, error) {
	tt, err := l.w.types.get(id)
	if err != nil {
		return "", err
	}
	return tt.BodyTemplate, nil
}

func (l typeLookup) DoneChecklist(_ context.Context, id string) ([]string, error) {
	tt, err := l.w.types.get(id)
	if err != nil {
		return nil, err
	}
	return tt.DoneChecklist, nil
}

type testTargets struct{ w *world }

func (t testTargets) ResolveTestTarget(context.Context, string, []tickets.BranchLink) (tickets.TestTarget, error) {
	return t.w.target, nil
}

type reviewRepo struct {
	codereview.Repo
	w *world
}

func (r reviewRepo) ListByTicket(_ context.Context, ticketID string) ([]*codereview.CodeReview, error) {
	if err := r.w.check("ListReviews"); err != nil {
		return nil, err
	}
	return r.w.reviews[ticketID], nil
}

type projectRepo struct {
	workspace.Repo
	w *world
}

func (r projectRepo) Get(_ context.Context, id string) (*workspace.Project, error) {
	p, err := r.w.projects.get(id)
	if err != nil {
		return nil, err
	}
	c := *p
	return &c, nil
}

func (r projectRepo) List(_ context.Context, workspaceID string) ([]*workspace.Project, error) {
	if err := r.w.check("ListProjects"); err != nil {
		return nil, err
	}
	return r.w.projects.where(func(p *workspace.Project) bool { return p.WorkspaceID == workspaceID }), nil
}

func (r projectRepo) Update(_ context.Context, id string, change workspace.ChangeOf[workspace.Project]) (*workspace.Project, error) {
	r.w.meanwhile()
	row, err := r.w.projects.get(id)
	if err != nil {
		return nil, err
	}
	if _, err := change(row); err != nil {
		return nil, err
	}
	return row, r.w.projects.put(row)
}

func (r projectRepo) SaveSetup(_ context.Context, id string, apply func(*workspace.Project) []eventbus.OutboxEvent) (*workspace.Project, error) {
	p, err := r.w.projects.get(id)
	if err != nil {
		return nil, err
	}
	apply(p)
	return p, r.w.projects.put(p)
}

func (r projectRepo) Reorder(_ context.Context, ids []string, _ ...eventbus.OutboxEvent) error {
	return r.w.projects.reorder(ids)
}

func (r projectRepo) CountTickets(_ context.Context, projectID string) (int, error) {
	if err := r.w.check("CountTickets"); err != nil {
		return 0, err
	}
	n := 0
	for _, t := range r.w.tickets {
		if t.ProjectID == projectID {
			n++
		}
	}
	return n, nil
}

func (r projectRepo) CountRepos(_ context.Context, projectID string) (int, error) {
	return len(r.w.repos[projectID]), nil
}

func (r projectRepo) ProjectForStack(_ context.Context, stackID string) (string, error) {
	projectID, ok := r.w.stacks[stackID]
	if !ok {
		return "", apperrs.ErrNotFound
	}
	return projectID, nil
}

func (r projectRepo) CountServices(context.Context, string) (int, error) { return 0, nil }

func (r projectRepo) CountDocs(context.Context, string) (int, error) { return 0, nil }

func (r projectRepo) CountTicketUsage(context.Context, string) (workspace.TicketUsage, error) {
	return r.w.usage, nil
}

func (r projectRepo) AddRepo(_ context.Context, projectID string, ref workspace.RepoRef, _ ...eventbus.OutboxEvent) error {
	r.w.repos[projectID] = append(r.w.repos[projectID], ref)
	return nil
}

func (r projectRepo) RemoveRepo(_ context.Context, owner, name string, _ ...eventbus.OutboxEvent) error {
	for id, refs := range r.w.repos {
		r.w.repos[id] = slices.DeleteFunc(refs, func(ref workspace.RepoRef) bool { return ref.Owner == owner && ref.Name == name })
	}
	return nil
}

func (r projectRepo) GetRepoByFullName(_ context.Context, owner, name string) (workspace.RepoRef, error) {
	for id, refs := range r.w.repos {
		for _, ref := range refs {
			if ref.Owner == owner && ref.Name == name {
				ref.ProjectID = id
				return ref, nil
			}
		}
	}
	return workspace.RepoRef{}, apperrs.ErrNotFound
}

func (r projectRepo) ListRepos(_ context.Context, projectID string) ([]workspace.RepoRef, error) {
	if err := r.w.check("ListRepos"); err != nil {
		return nil, err
	}
	return r.w.repos[projectID], nil
}

func (r projectRepo) MoveTicket(_ context.Context, ticketID, projectID string, _ ...eventbus.OutboxEvent) error {
	return ticketRepo{w: r.w}.edit(ticketID, func(t *tickets.Ticket) { t.ProjectID = projectID })
}

type statusRepo struct{ w *world }

func (r statusRepo) Create(_ context.Context, s *workspace.Status, _ ...eventbus.OutboxEvent) error {
	return r.w.statuses.put(s)
}

func (r statusRepo) Get(_ context.Context, id string) (*workspace.Status, error) {
	return r.w.statuses.get(id)
}

func (r statusRepo) ListByProject(_ context.Context, projectID string) ([]*workspace.Status, error) {
	if err := r.w.check("ListStatuses"); err != nil {
		return nil, err
	}
	return r.w.statuses.where(func(s *workspace.Status) bool { return s.ProjectID == projectID }), nil
}

func (r statusRepo) Update(_ context.Context, s *workspace.Status, _ ...eventbus.OutboxEvent) error {
	return r.w.statuses.put(s)
}

func (r statusRepo) Delete(_ context.Context, id string, _ ...eventbus.OutboxEvent) error {
	return r.w.statuses.remove(id)
}

func (r statusRepo) Reorder(_ context.Context, _ string, ids []string, _ ...eventbus.OutboxEvent) error {
	return r.w.statuses.reorder(ids)
}

func (r statusRepo) CountTickets(_ context.Context, id string) (int, error) {
	return len(ticketRepo{w: r.w}.filter(func(t *tickets.Ticket) bool { return string(t.Status) == id })), nil
}

type categoryRepo struct {
	workspace.CategoryRepo
	w *world
}

func (r categoryRepo) Create(_ context.Context, c *workspace.Category, _ ...eventbus.OutboxEvent) error {
	return r.w.categories.put(c)
}

func (r categoryRepo) Get(_ context.Context, id string) (*workspace.Category, error) {
	return r.w.categories.get(id)
}

func (r categoryRepo) ListByProject(_ context.Context, projectID string) ([]*workspace.Category, error) {
	if err := r.w.check("ListCategories"); err != nil {
		return nil, err
	}
	return r.w.categories.where(func(c *workspace.Category) bool { return c.ProjectID == projectID }), nil
}

func (r categoryRepo) Update(_ context.Context, id string, change workspace.ChangeOf[workspace.Category]) (*workspace.Category, error) {
	r.w.meanwhile()
	row, err := r.w.categories.get(id)
	if err != nil {
		return nil, err
	}
	if _, err := change(row); err != nil {
		return nil, err
	}
	return row, r.w.categories.put(row)
}

func (r categoryRepo) Delete(_ context.Context, id string, _ ...eventbus.OutboxEvent) error {
	return r.w.categories.remove(id)
}

func (r categoryRepo) Reorder(_ context.Context, _ string, ids []string, _ ...eventbus.OutboxEvent) error {
	return r.w.categories.reorder(ids)
}

func (r categoryRepo) SetTicketCategory(_ context.Context, ticketID, categoryID string, _ ...func(workspace.TicketPlace) eventbus.OutboxEvent) error {
	return ticketRepo{w: r.w}.edit(ticketID, func(t *tickets.Ticket) { t.CategoryID = categoryID })
}

type typeRepo struct{ w *world }

func (r typeRepo) Create(_ context.Context, tt *workspace.TicketType, _ ...eventbus.OutboxEvent) error {
	return r.w.types.put(tt)
}

func (r typeRepo) Get(_ context.Context, id string) (*workspace.TicketType, error) {
	return r.w.types.get(id)
}

func (r typeRepo) ListByProject(_ context.Context, projectID string) ([]*workspace.TicketType, error) {
	if err := r.w.check("ListTypes"); err != nil {
		return nil, err
	}
	return r.w.types.where(func(tt *workspace.TicketType) bool { return tt.ProjectID == projectID }), nil
}

func (r typeRepo) Update(_ context.Context, id string, change workspace.ChangeOf[workspace.TicketType]) (*workspace.TicketType, error) {
	r.w.meanwhile()
	row, err := r.w.types.get(id)
	if err != nil {
		return nil, err
	}
	if _, err := change(row); err != nil {
		return nil, err
	}
	return row, r.w.types.put(row)
}

func (r typeRepo) Delete(_ context.Context, id string, _ ...eventbus.OutboxEvent) error {
	return r.w.types.remove(id)
}

func (r typeRepo) Reorder(_ context.Context, _ string, ids []string, _ ...eventbus.OutboxEvent) error {
	return r.w.types.reorder(ids)
}

func (r typeRepo) CountTickets(_ context.Context, id string) (int, error) {
	return len(ticketRepo{w: r.w}.filter(func(t *tickets.Ticket) bool { return t.TypeID == id })), nil
}

type ownerGate struct{ w *world }

func (g ownerGate) Require(_ context.Context, _ string, action permissions.Action) error {
	if (!g.w.owner && action != permissions.Member) || (g.w.denied != "" && action == g.w.denied) {
		return apperrs.ErrForbidden
	}
	return nil
}

// ownerProjectGate is ownerGate for a use-case that asks about one project.
type ownerProjectGate struct{ w *world }

func (g ownerProjectGate) RequireProject(ctx context.Context, _ string, action permissions.Action) error {
	return ownerGate(g).Require(ctx, "", action)
}

type ticketProjects struct{ w *world }

func (p ticketProjects) ProjectOfTicket(_ context.Context, ticketID string) (string, error) {
	t, ok := p.w.tickets[ticketID]
	if !ok {
		return "", apperrs.ErrNotFound
	}
	return t.ProjectID, nil
}

// allowGate lets every ticket and review call through; the permission table is tested in server/cmd.
type allowGate struct{}

func (allowGate) RequireProject(context.Context, string, permissions.Action) error { return nil }

func (allowGate) CallerProjects(context.Context, permissions.Action) ([]string, bool, error) {
	return nil, true, nil
}

func (allowGate) RequireRepo(context.Context, string, string, permissions.Action) error { return nil }

func (allowGate) RequireTicket(context.Context, string, permissions.Action) error { return nil }

func (g ownerGate) RequireProject(ctx context.Context, _ string, action permissions.Action) error {
	return g.Require(ctx, "", action)
}

func (g ownerGate) CallerProjectsIn(ctx context.Context, _ string, action permissions.Action) ([]string, bool, error) {
	return []string{}, g.Require(ctx, "", action) == nil, nil
}

type workspaceGate struct{}

func (workspaceGate) WorkspaceExists(context.Context, string) (bool, error) { return true, nil }

// docFolders stands in for the docs use-cases; their rules are the docs domain's own tests.
type docFolders struct {
	items []*docs.Folder
}

func (d *docFolders) ListFolders(_ context.Context, projectID string) ([]*docs.Folder, error) {
	var out []*docs.Folder
	for _, f := range d.items {
		if f.ProjectID == projectID {
			out = append(out, f)
		}
	}
	return out, nil
}

func (d *docFolders) CreateFolder(_ context.Context, projectID, parentID, name string) (*docs.Folder, error) {
	f := &docs.Folder{ID: "f-" + strings.ToLower(name), ProjectID: projectID, ParentID: parentID, Name: name}
	d.items = append(d.items, f)
	return f, nil
}

func (d *docFolders) RenameFolder(_ context.Context, id, name string) (*docs.Folder, error) {
	for _, f := range d.items {
		if f.ID == id {
			f.Name = name
			return f, nil
		}
	}
	return nil, apperrs.ErrNotFound
}

func (d *docFolders) MoveFolder(_ context.Context, id, parentID string) (*docs.Folder, error) {
	if parentID != "" && !slices.ContainsFunc(d.items, func(f *docs.Folder) bool { return f.ID == parentID }) {
		return nil, apperrs.ErrNotFound
	}
	for _, f := range d.items {
		if f.ID == id {
			f.ParentID = parentID
			return f, nil
		}
	}
	return nil, apperrs.ErrNotFound
}

func (d *docFolders) DeleteFolder(_ context.Context, id string) error {
	n := len(d.items)
	d.items = slices.DeleteFunc(d.items, func(f *docs.Folder) bool { return f.ID == id && !f.IsDefault })
	if len(d.items) == n {
		return apperrs.ErrInvalid
	}
	return nil
}

func (d *docFolders) PublishFolder(_ context.Context, id string, indexable bool) (*docs.Folder, error) {
	return d.setPublic(id, &docs.Publication{Site: "site-" + id, Indexable: indexable})
}

func (d *docFolders) UnpublishFolder(_ context.Context, id string) (*docs.Folder, error) {
	return d.setPublic(id, nil)
}

func (d *docFolders) GetMirror(context.Context, string) (*docs.Mirror, error) { return nil, nil }

func (d *docFolders) setPublic(id string, p *docs.Publication) (*docs.Folder, error) {
	for _, f := range d.items {
		if f.ID == id {
			f.Public = p
			return f, nil
		}
	}
	return nil, apperrs.ErrNotFound
}

func (allowGate) Require(context.Context, string, permissions.Action) error { return nil }

func (allowGate) CallerProjectsIn(context.Context, string, permissions.Action) ([]string, bool, error) {
	return nil, true, nil
}

func (r ticketRepo) UpdateDueOn(_ context.Context, id, dueOn string, _ []tickets.Change, _ ...eventbus.OutboxEvent) error {
	return r.edit(id, func(t *tickets.Ticket) { t.DueOn = dueOn })
}

func (ticketRepo) ListDue(context.Context, string, string, string, tickets.TicketScope) ([]*tickets.Ticket, error) {
	return nil, nil
}

// onBoard is the column and category part of the filter.
func onBoard(f tickets.TicketFilter, t *tickets.Ticket) bool {
	category := f.CategoryID == nil || t.CategoryID == *f.CategoryID
	developer := f.Developer == nil || t.Developer == *f.Developer
	return category && developer && (f.StatusID == "" || string(t.Status) == f.StatusID)
}

// dueWithin is the due-date part of the filter: a ticket with no date never matches a range.
func dueWithin(f tickets.TicketFilter, t *tickets.Ticket) bool {
	if f.DueFrom == "" && f.DueTo == "" {
		return true
	}
	return t.DueOn != "" && t.DueOn >= f.DueFrom && (f.DueTo == "" || t.DueOn <= f.DueTo)
}

// issueSyncRepo stores syncs only; the project tools never read links or pushes.
type issueSyncRepo struct {
	issuesync.LinkRepo
	issuesync.PushRepo
	issuesync.MergeRepo
	syncs []issuesync.Sync
}

func (r *issueSyncRepo) GetSync(_ context.Context, owner, repo string) (issuesync.Sync, error) {
	for _, s := range r.syncs {
		if s.Owner == owner && s.Repo == repo {
			return s, nil
		}
	}
	return issuesync.Sync{}, apperrs.ErrNotFound
}

func (r *issueSyncRepo) ListSyncsByProject(_ context.Context, projectID string) ([]issuesync.Sync, error) {
	var out []issuesync.Sync
	for _, s := range r.syncs {
		if s.ProjectID == projectID {
			out = append(out, s)
		}
	}
	return out, nil
}

func (r *issueSyncRepo) ListEnabledSyncs(context.Context) ([]issuesync.Sync, error) { return nil, nil }

func (r *issueSyncRepo) PutSync(_ context.Context, s issuesync.Sync, _ ...eventbus.OutboxEvent) error {
	r.syncs = slices.DeleteFunc(r.syncs, func(have issuesync.Sync) bool { return have.Owner == s.Owner && have.Repo == s.Repo })
	r.syncs = append(r.syncs, s)
	return nil
}

func (r *issueSyncRepo) SetSwept(context.Context, string, string, time.Time) error { return nil }

type issueRepos struct{ repos projectRepo }

func (r issueRepos) ProjectOf(ctx context.Context, owner, repo string) (string, error) {
	ref, err := r.repos.GetRepoByFullName(ctx, owner, repo)
	return ref.ProjectID, err
}
