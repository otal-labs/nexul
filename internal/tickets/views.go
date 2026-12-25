package tickets

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// ViewFilter is a saved view's board filter (ADR 0222); each set field narrows, and the zero value keeps every ticket.
type ViewFilter struct {
	// CategoryID keeps one category's tickets, or when empty the uncategorized ones, or with CurrentCycle those of each
	// project's cycle running today; nil keeps every category.
	CategoryID *string  `json:"category_id"`
	StatusIDs  []string `json:"status_ids"`
	// Labels keeps the tickets carrying any of them.
	Labels []string `json:"labels"`
	TypeID string   `json:"type_id"`
	// Developers keeps these people's tickets, each named as a ticket names its developer: user id, or login (ADR 0170).
	Developers []string `json:"developers"`
	// Unblocked keeps the tickets waiting on no blocker.
	Unblocked bool `json:"unblocked"`
	// Search keeps the tickets whose title holds it, or whose number it names ("12", "WEB-12"), as the board's text filter does.
	Search string `json:"search"`
	// Priorities keeps the tickets at any of them, "" for those without one; a view saved before priority has none.
	Priorities []Priority `json:"priorities"`
}

// WithLists is f with every list it leaves out as an empty one, so a client reading a view never meets null where it
// reads a list; a view saved through the API may name only some of them.
func (f ViewFilter) WithLists() ViewFilter {
	for _, list := range []*[]string{&f.StatusIDs, &f.Labels, &f.Developers} {
		if *list == nil {
			*list = []string{}
		}
	}
	if f.Priorities == nil {
		f.Priorities = []Priority{}
	}
	return f
}

// View is a named ViewFilter in one project, its owner's alone until Shared with everyone who can read the project.
type View struct {
	ID         string     `json:"id"`
	ProjectID  string     `json:"project_id"`
	OwnerID    string     `json:"owner_id"`
	OwnerLogin string     `json:"owner_login"`
	Name       string     `json:"name"`
	Shared     bool       `json:"shared"`
	Filter     ViewFilter `json:"filter"`
	// Mine and CanEdit are answered for the caller: whether they own it, and whether they may rename, share or delete it.
	Mine      bool      `json:"mine"`
	CanEdit   bool      `json:"can_edit"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ViewPatch changes a view; a nil field keeps its value.
type ViewPatch struct {
	Name   *string     `json:"name"`
	Shared *bool       `json:"shared"`
	Filter *ViewFilter `json:"filter"`
}

// ViewRepo persists saved views.
type ViewRepo interface {
	CreateView(ctx context.Context, v *View, evts ...eventbus.OutboxEvent) error
	GetView(ctx context.Context, id string) (*View, error)
	// ListViews returns ownerID's views of a project and the ones shared there, the owner's first, then by name.
	ListViews(ctx context.Context, projectID, ownerID string) ([]*View, error)
	UpdateView(ctx context.Context, id string, change ViewChange) (*View, error)
	DeleteView(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error
}

// SetViews wires saved views; unset, every view call fails as not found.
func (s *Service) SetViews(r ViewRepo) { s.views = r }

const (
	maxViewName   = 80
	maxViewSearch = 200
	maxViewValues = 100
)

// viewer is the signed-in person whose views the caller sees, or "" for an automation, an integration, the server, or someone viewing
// as a member, who see only shared ones: a private view stays its owner's (ADR 0160).
func viewer(ctx context.Context) string {
	actor, ok := identity.ActorFromCtx(ctx)
	if !ok || actor.Automation != nil || actor.Narrowed() || actor.Viewer != nil {
		return ""
	}
	return actor.ID
}

// owner is the signed-in person a view is saved for.
func owner(ctx context.Context) (string, error) {
	if me := viewer(ctx); me != "" {
		return me, nil
	}
	return "", fmt.Errorf("%w: saved views belong to a signed-in person", apperrs.ErrForbidden)
}

// ListViews returns the caller's views of a project and the views shared there; it needs tickets:read in the project.
func (s *Service) ListViews(ctx context.Context, projectID string) ([]*View, error) {
	if strings.TrimSpace(projectID) == "" {
		return nil, fmt.Errorf("%w: project_id is required", apperrs.ErrInvalid)
	}
	if err := s.require(ctx, projectID, permissions.TicketsRead); err != nil {
		return nil, err
	}
	me := viewer(ctx)
	if s.views == nil {
		return nil, nil
	}
	vs, err := s.views.ListViews(ctx, projectID, me)
	if err != nil {
		return nil, fmt.Errorf("list views of project %s: %w", projectID, err)
	}
	// One project, so the admin answer is read once for every shared view in it.
	admin := s.require(ctx, projectID, permissions.ProjectsWrite) == nil
	for _, v := range vs {
		v.Mine = me != "" && v.OwnerID == me
		v.CanEdit = v.Mine || (admin && me != "")
	}
	return vs, nil
}

// CreateView saves a filter as a view of a project: reading the project is enough for a private one, and sharing it
// with the project needs tickets:write there.
func (s *Service) CreateView(ctx context.Context, projectID, name string, shared bool, f ViewFilter) (*View, error) {
	me, err := owner(ctx)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(projectID) == "" {
		return nil, fmt.Errorf("%w: project_id is required", apperrs.ErrInvalid)
	}
	if err := s.require(ctx, projectID, permissions.TicketsRead); err != nil {
		return nil, err
	}
	if shared {
		if err := s.require(ctx, projectID, permissions.TicketsWrite); err != nil {
			return nil, err
		}
	}
	name, err = shownName("view", name, maxViewName)
	if err != nil {
		return nil, err
	}
	f, err = cleanViewFilter(f)
	if err != nil {
		return nil, err
	}
	if s.views == nil {
		return nil, fmt.Errorf("%w: saved views are not available", apperrs.ErrNotFound)
	}
	now := s.now().UTC()
	v := &View{ID: ids.New(), ProjectID: projectID, OwnerID: me, Name: name, Shared: shared, Filter: f, Mine: true, CanEdit: true, CreatedAt: now, UpdatedAt: now}
	if err := s.views.CreateView(ctx, v, viewChanged(v, v.Shared, false)); err != nil {
		return nil, fmt.Errorf("create view: %w", err)
	}
	saved, err := s.views.GetView(ctx, v.ID)
	if err != nil {
		return nil, err
	}
	saved.Mine, saved.CanEdit = true, true
	return saved, nil
}

// view loads a view the caller may see: their own, or one shared in a project they can read. Anything else is not found,
// so a private view's id says nothing about it.
func (s *Service) view(ctx context.Context, id string) (*View, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: view id is required", apperrs.ErrInvalid)
	}
	if s.views == nil {
		return nil, fmt.Errorf("view %s: %w", id, apperrs.ErrNotFound)
	}
	v, err := s.views.GetView(ctx, id)
	if err != nil {
		return nil, err
	}
	me := viewer(ctx)
	v.Mine = me != "" && v.OwnerID == me
	if !v.Mine && !v.Shared {
		return nil, fmt.Errorf("view %s: %w", id, apperrs.ErrNotFound)
	}
	if err := s.require(ctx, v.ProjectID, permissions.TicketsRead); err != nil {
		if errors.Is(err, apperrs.ErrForbidden) {
			return nil, fmt.Errorf("view %s: %w", id, apperrs.ErrNotFound)
		}
		return nil, err
	}
	return v, nil
}

// editable loads a view the caller may change: their own, or a shared one in a project they hold projects:write in.
func (s *Service) editable(ctx context.Context, id string) (*View, error) {
	if _, err := owner(ctx); err != nil {
		return nil, err
	}
	v, err := s.view(ctx, id)
	if err != nil {
		return nil, err
	}
	if !v.Mine {
		if err := s.require(ctx, v.ProjectID, permissions.ProjectsWrite); err != nil {
			return nil, fmt.Errorf("only its owner or a project admin changes view %q: %w", v.Name, err)
		}
	}
	v.CanEdit = true
	return v, nil
}

func viewChanged(v *View, shared, deleted bool) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicViewChanged, Payload: ViewChangedEvent{ViewID: v.ID, ProjectID: v.ProjectID, OwnerID: v.OwnerID, Shared: shared, Deleted: deleted}}
}

// ViewChange changes a view as stored and returns its events, called inside the write.
type ViewChange func(*View) ([]eventbus.OutboxEvent, error)

// UpdateView renames, shares or unshares a view, or replaces its filter; sharing it needs tickets:write in its project.
func (s *Service) UpdateView(ctx context.Context, id string, p ViewPatch) (*View, error) {
	read, err := s.editable(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := p.clean(); err != nil {
		return nil, err
	}
	var mayShare error
	if p.Shared != nil && *p.Shared {
		mayShare = s.require(ctx, read.ProjectID, permissions.TicketsWrite)
	}
	if mayShare != nil && !read.Shared {
		return nil, mayShare
	}
	v, err := s.views.UpdateView(ctx, id, func(v *View) ([]eventbus.OutboxEvent, error) {
		wasShared := v.Shared
		if !read.Mine && !wasShared {
			return nil, apperrs.ErrNotFound
		}
		if mayShare != nil && !wasShared {
			return nil, mayShare
		}
		p.apply(v)
		v.UpdatedAt = s.now().UTC()
		return []eventbus.OutboxEvent{viewChanged(v, wasShared || v.Shared, false)}, nil
	})
	if err != nil {
		return nil, fmt.Errorf("update view %s: %w", id, err)
	}
	v.Mine, v.CanEdit = read.Mine, read.CanEdit
	return v, nil
}

// clean checks the name and filter p gives and tidies them.
func (p *ViewPatch) clean() error {
	if p.Name != nil {
		name, err := shownName("view", *p.Name, maxViewName)
		if err != nil {
			return err
		}
		p.Name = &name
	}
	if p.Filter == nil {
		return nil
	}
	filter, err := cleanViewFilter(*p.Filter)
	if err != nil {
		return err
	}
	p.Filter = &filter
	return nil
}

func (p *ViewPatch) apply(v *View) {
	if p.Name != nil {
		v.Name = *p.Name
	}
	if p.Shared != nil {
		v.Shared = *p.Shared
	}
	if p.Filter != nil {
		v.Filter = *p.Filter
	}
}

// DeleteView removes a view for everyone who sees it.
func (s *Service) DeleteView(ctx context.Context, id string) error {
	v, err := s.editable(ctx, id)
	if err != nil {
		return err
	}
	if err := s.views.DeleteView(ctx, v.ID, viewChanged(v, v.Shared, true)); err != nil {
		return fmt.Errorf("delete view %s: %w", id, err)
	}
	return nil
}

// withView folds the view f.ViewID names into f: its project, unless f names the same one, and its filter.
func (s *Service) withView(ctx context.Context, f TicketFilter) (TicketFilter, error) {
	if f.ViewID == "" {
		return f, nil
	}
	v, err := s.view(ctx, f.ViewID)
	if err != nil {
		return f, err
	}
	if f.ProjectID != "" && f.ProjectID != v.ProjectID {
		return f, fmt.Errorf("%w: view %q is in another project; drop project_id or pass its own", apperrs.ErrInvalid, v.Name)
	}
	f.ProjectID, f.View = v.ProjectID, v.Filter
	return f, nil
}

// shownName is name trimmed, refused when it is empty or longer than most; what says whose name it is.
func shownName(what, name string, most int) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("%w: a %s needs a name", apperrs.ErrInvalid, what)
	}
	if utf8.RuneCountInString(name) > most {
		return "", fmt.Errorf("%w: a %s's name is at most %d characters", apperrs.ErrInvalid, what, most)
	}
	return name, nil
}

// cleanViewFilter trims the filter and holds it to sizes a board can show, since it is stored as the caller sent it.
func cleanViewFilter(f ViewFilter) (ViewFilter, error) {
	f = f.WithLists()
	f.Search = strings.TrimSpace(f.Search)
	f.TypeID = strings.TrimSpace(f.TypeID)
	if utf8.RuneCountInString(f.Search) > maxViewSearch {
		return f, fmt.Errorf("%w: a view's search is at most %d characters", apperrs.ErrInvalid, maxViewSearch)
	}
	for _, list := range [][]string{f.StatusIDs, f.Labels, f.Developers} {
		if len(list) > maxViewValues {
			return f, fmt.Errorf("%w: a view filters by at most %d values of each kind", apperrs.ErrInvalid, maxViewValues)
		}
	}
	var err error
	f.Priorities, err = cleanPriorities(f.Priorities)
	return f, err
}
