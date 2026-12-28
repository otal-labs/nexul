// Package workspace implements projects, repositories, ticket moves, and the notifications inbox (ADR 0019).
package workspace

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/limits"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/repohost"
	"github.com/otal-labs/nexul/internal/platform/turns"
)

// projectPrefixPattern matches the immutable project prefix (ADR 0004): a letter then 1-4 letters or digits, checked after uppercasing.
var projectPrefixPattern = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,4}$`)

// Service is the workspace use-case layer (ADR 0019): projects, categories, ticket types, and status columns.
type Service struct {
	repo       Repo
	cats       CategoryRepo
	types      TicketTypeRepo
	statuses   StatusRepo
	gate       Gate
	workspaces WorkspaceGate
	tickets    TicketProjects
	instance   InstanceTemplates
	memories   MemorySeeds
	// shipped and shippedStacks are what a digest reads; SetShipped wires them.
	shipped       ShippedRepo
	shippedStacks ShippedStacks
	// projectReaders is who may open a project; see SetProjectReaders.
	projectReaders func(ctx context.Context, p Project) ([]string, error)
	now            func() time.Time
	// changingStatus has a status column's changes made one after the other.
	changingStatus turns.Turns
}

// InstanceTemplates reads the instance's text for a template kind and key, the code default until edited (ADR 0103).
type InstanceTemplates interface {
	Effective(ctx context.Context, kind, key string) (string, error)
}

// SetInstanceTemplates wires the instance layer a new project's ticket types take their body templates from.
func (s *Service) SetInstanceTemplates(t InstanceTemplates) { s.instance = t }

// MemorySeeds reads the memories a new project starts with, leaving out any that does not parse (ADR 0194).
type MemorySeeds interface {
	ProjectMemories(ctx context.Context) ([]SeedMemory, error)
}

// SetMemorySeeds wires the instance's default memories a new project copies in.
func (s *Service) SetMemorySeeds(m MemorySeeds) { s.memories = m }

// NewService wires the workspace use-cases over the given repos and gates.
func NewService(repo Repo, cats CategoryRepo, types TicketTypeRepo, statuses StatusRepo, gate Gate, workspaces WorkspaceGate) *Service {
	return &Service{repo: repo, cats: cats, types: types, statuses: statuses, gate: gate, workspaces: workspaces, now: time.Now}
}

// SetProjectReaders wires who may open a project: the audience of its deleted event, asked before the delete takes the
// project's rules with it.
func (s *Service) SetProjectReaders(readers func(ctx context.Context, p Project) ([]string, error)) {
	s.projectReaders = readers
}

// SetTicketProjects wires the ticket lookup a ticket move checks its source project through.
func (s *Service) SetTicketProjects(t TicketProjects) { s.tickets = t }

// requireIn checks action in workspaceID; permissions.Member asks only for membership.
func (s *Service) requireIn(ctx context.Context, workspaceID string, action permissions.Action) error {
	if s.gate == nil {
		return permissions.Ungated(ctx)
	}
	return s.gate.Require(ctx, workspaceID, action)
}

// requireOn is requireIn in the workspace projectID belongs to.
func (s *Service) requireOn(ctx context.Context, projectID string, action permissions.Action) error {
	if s.gate == nil {
		return permissions.Ungated(ctx)
	}
	return s.gate.RequireProject(ctx, projectID, action)
}

// Create adds a project to a workspace with the next display position (projects:create), listing its creator and their
// roles in it in the same write (ADR 0148); its setup starts finished.
func (s *Service) Create(ctx context.Context, workspaceID, name, prefix string, icon ProjectIcon) (*Project, error) {
	return s.create(ctx, workspaceID, name, prefix, icon, NewSetup(true))
}

// CreateInSetup is Create for the project wizard: the project's setup starts unfinished with its Info step done (ADR 0143).
func (s *Service) CreateInSetup(ctx context.Context, workspaceID, name, prefix string, icon ProjectIcon) (*Project, error) {
	return s.create(ctx, workspaceID, name, prefix, icon, NewSetup(false))
}

func (s *Service) create(ctx context.Context, workspaceID, name, prefix string, icon ProjectIcon, setup ProjectSetup) (*Project, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID == "" {
		return nil, fmt.Errorf("%w: workspace id is required — create a workspace before creating a project", apperrs.ErrInvalid)
	}
	if err := s.requireIn(ctx, workspaceID, permissions.ProjectsCreate); err != nil {
		return nil, err
	}
	ok, err := s.workspaces.WorkspaceExists(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("check workspace %s: %w", workspaceID, err)
	}
	if !ok {
		return nil, fmt.Errorf("%w: workspace %s not found", apperrs.ErrNotFound, workspaceID)
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("%w: project name is required", apperrs.ErrInvalid)
	}
	if err := limits.Name("a project's name", name, ""); err != nil {
		return nil, err
	}
	prefix = strings.ToUpper(strings.TrimSpace(prefix))
	if !projectPrefixPattern.MatchString(prefix) {
		return nil, fmt.Errorf("%w: project prefix must be 2-5 letters or digits, starting with a letter", apperrs.ErrInvalid)
	}
	icon = ProjectIcon(strings.TrimSpace(string(icon)))
	if icon != "" && !slices.Contains(projectIcons, icon) {
		return nil, fmt.Errorf("%w: project icon must be one of the suggested icons", apperrs.ErrInvalid)
	}
	position, err := s.nextPosition(ctx, workspaceID, prefix)
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	types, err := s.seedTicketTypes(ctx)
	if err != nil {
		return nil, err
	}
	seeds, err := s.seedMemories(ctx)
	if err != nil {
		return nil, err
	}
	creator, _ := identity.ActorFromCtx(ctx)
	p := &Project{ID: ids.New(), Name: name, Prefix: prefix, Position: position, WorkspaceID: workspaceID, Icon: icon, Setup: setup, CreatedAt: now, UpdatedAt: now, SeedTicketTypes: types, SeedMemories: seeds, CreatorID: creator.ID}
	// Default statuses, types and memories are seeded by ProjectsRepo.Create in the same transaction, not here.
	created := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicProjectCreated, Payload: ProjectCreatedEvent{
		ProjectID: p.ID, WorkspaceID: p.WorkspaceID, Name: p.Name, Prefix: p.Prefix, Icon: p.Icon, ActorID: identity.ActorID(ctx),
	}}
	if err := s.repo.Create(ctx, p, created); err != nil {
		return nil, fmt.Errorf("create project: %w", err)
	}
	return p, nil
}

// forViewer hides the wizard's service id and environment key names from a caller who may not read the project's stacks (ADR 0143).
func (s *Service) forViewer(ctx context.Context, p *Project) *Project {
	if (p.Setup.StackID == "" && len(p.Setup.EnvKeys) == 0) || s.requireOn(ctx, p.ID, permissions.StacksRead) == nil {
		return p
	}
	shaped := *p
	shaped.Setup = p.Setup.withoutService()
	return &shaped
}

// Get returns a project by id.
func (s *Service) Get(ctx context.Context, id string) (*Project, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: project id is required", apperrs.ErrInvalid)
	}
	p, err := s.repo.Get(ctx, id)
	if err == nil {
		err = s.requireOn(ctx, id, permissions.Member)
	}
	// One answer for a project that is missing and one the caller is not in, so it never tells them apart.
	if permissions.Refused(err) {
		err = apperrs.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get project %s: %w", id, err)
	}
	return s.forViewer(ctx, p), nil
}

// ResolveID returns the id of the project named by idOrKey: an id comes back as given, and a project key such as REF
// resolves among the projects the caller may open. A key in several of the caller's workspaces is refused, not guessed.
func (s *Service) ResolveID(ctx context.Context, idOrKey string) (string, error) {
	key := strings.ToUpper(strings.TrimSpace(idOrKey))
	if !projectPrefixPattern.MatchString(key) {
		return idOrKey, nil
	}
	projects, err := s.repo.ListByPrefix(ctx, key)
	if err != nil {
		return "", fmt.Errorf("resolve project %s: %w", key, err)
	}
	var found []string
	for _, p := range projects {
		if s.requireOn(ctx, p.ID, permissions.Member) == nil {
			found = append(found, p.ID)
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return "", fmt.Errorf("%w: no project with key %s that you can open", apperrs.ErrNotFound, key)
	}
	return "", fmt.Errorf("%w: project key %s is in more than one of your workspaces; pass the project's id from project_list", apperrs.ErrConflict, key)
}

// List returns the workspace's projects the caller may open, ordered by position (ADR 0097).
func (s *Service) List(ctx context.Context, workspaceID string) ([]*Project, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID == "" {
		return nil, fmt.Errorf("%w: workspace id is required", apperrs.ErrInvalid)
	}
	refused := s.requireIn(ctx, workspaceID, permissions.Member)
	if refused != nil && (s.gate == nil || !permissions.Refused(refused)) {
		return nil, refused
	}
	projects, err := s.repo.List(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	visible, err := s.openable(ctx, workspaceID, projects)
	if err != nil {
		return nil, err
	}
	// A project-scoped token is refused the workspace yet lists the projects it is held to there (ADR 0249).
	if refused != nil && len(visible) == 0 {
		return nil, refused
	}
	for i, p := range visible {
		visible[i] = s.forViewer(ctx, p)
	}
	return visible, nil
}

// openable is the projects of workspaceID the caller may open, from one batch of their access.
func (s *Service) openable(ctx context.Context, workspaceID string, projects []*Project) ([]*Project, error) {
	if s.gate == nil {
		return projects, nil
	}
	ids, all, err := s.gate.CallerProjectsIn(ctx, workspaceID, permissions.Member)
	if err != nil {
		return nil, fmt.Errorf("list the projects the caller opens: %w", err)
	}
	if all {
		return projects, nil
	}
	return slices.DeleteFunc(projects, func(p *Project) bool { return !slices.Contains(ids, p.ID) }), nil
}

// ProjectAccess answers the route that listed a project's Restricted members, none of whom remain (ADR 0148); it
// takes members:write in the project's workspace, as it did.
func (s *Service) ProjectAccess(ctx context.Context, projectID string) ([]ProjectAccessEntry, error) {
	p, err := s.Get(ctx, projectID)
	if err != nil {
		return nil, err
	}
	if err := s.requireIn(ctx, p.WorkspaceID, permissions.MembersWrite); err != nil {
		return nil, err
	}
	return []ProjectAccessEntry{}, nil
}

// Rename updates a project's name and/or icon (projects:write); nil keeps the stored one, and "" clears the icon.
func (s *Service) Rename(ctx context.Context, id string, name *string, icon *ProjectIcon) (*Project, error) {
	if err := s.requireOn(ctx, id, permissions.ProjectsWrite); err != nil {
		return nil, err
	}
	if name == nil && icon == nil || name != nil && strings.TrimSpace(*name) == "" {
		return nil, fmt.Errorf("%w: project name is required", apperrs.ErrInvalid)
	}
	if icon != nil {
		trimmed := ProjectIcon(strings.TrimSpace(string(*icon)))
		if trimmed != "" && !slices.Contains(projectIcons, trimmed) {
			return nil, fmt.Errorf("%w: project icon must be one of the suggested icons", apperrs.ErrInvalid)
		}
		icon = &trimmed
	}
	updated, err := s.repo.Update(ctx, id, func(p *Project) ([]eventbus.OutboxEvent, error) {
		before := *p
		p.UpdatedAt = s.now().UTC()
		if name != nil {
			p.Name = strings.TrimSpace(*name)
			if err := limits.Name("a project's name", p.Name, before.Name); err != nil {
				return nil, err
			}
		}
		if icon != nil {
			p.Icon = *icon
		}
		if p.Name == before.Name && p.Icon == before.Icon {
			return nil, nil
		}
		return []eventbus.OutboxEvent{projectUpdated(ctx, p)}, nil
	})
	if err != nil {
		return nil, fmt.Errorf("rename project %s: %w", id, err)
	}
	return s.forViewer(ctx, updated), nil
}

func projectUpdated(ctx context.Context, p *Project) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicProjectUpdated, Payload: updatedNow(ctx, p)}
}

func repositoriesChanged(ctx context.Context, p *Project) eventbus.OutboxEvent {
	payload := updatedNow(ctx, p)
	payload.Repositories = true
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicProjectUpdated, Payload: payload}
}

func updatedNow(ctx context.Context, p *Project) ProjectUpdatedEvent {
	return ProjectUpdatedEvent{ProjectID: p.ID, WorkspaceID: p.WorkspaceID, Name: p.Name, Icon: p.Icon, Prefix: p.Prefix, UpdatedAt: p.UpdatedAt, ActorID: identity.ActorID(ctx)}
}

// SetPrefix needs projects:write and is refused if the project already has one.
func (s *Service) SetPrefix(ctx context.Context, id, prefix string) (*Project, error) {
	if err := s.requireOn(ctx, id, permissions.ProjectsWrite); err != nil {
		return nil, err
	}
	prefix = strings.ToUpper(strings.TrimSpace(prefix))
	if !projectPrefixPattern.MatchString(prefix) {
		return nil, fmt.Errorf("%w: project prefix must be 2-5 letters or digits, starting with a letter", apperrs.ErrInvalid)
	}
	current, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("set prefix for project %s: %w", id, err)
	}
	// Same prefix again is a no-op, so the owner wizard's finish can be retried after a later step failed.
	if current.Prefix == prefix {
		return s.forViewer(ctx, current), nil
	}
	if current.Prefix != "" {
		return nil, fmt.Errorf("%w: project %s already has a prefix", apperrs.ErrConflict, id)
	}
	projects, err := s.repo.List(ctx, current.WorkspaceID)
	if err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	for _, p := range projects {
		if p.ID != current.ID && p.Prefix == prefix {
			return nil, fmt.Errorf("%w: project prefix %q is already in use", apperrs.ErrInvalid, prefix)
		}
	}
	updated, err := s.repo.Update(ctx, id, func(p *Project) ([]eventbus.OutboxEvent, error) {
		if p.Prefix == prefix {
			return nil, nil
		}
		if p.Prefix != "" {
			return nil, fmt.Errorf("%w: it already has a prefix", apperrs.ErrConflict)
		}
		p.Prefix, p.UpdatedAt = prefix, s.now().UTC()
		return []eventbus.OutboxEvent{projectUpdated(ctx, p)}, nil
	})
	if err != nil {
		return nil, fmt.Errorf("set prefix for project %s: %w", id, err)
	}
	return s.forViewer(ctx, updated), nil
}

// cleanReorderIDs is ids trimmed, refused unless they list every existingIDs entry exactly once, so what is saved is what
// was checked.
func cleanReorderIDs(ids, existingIDs []string, noun string) ([]string, error) {
	clean := make([]string, len(ids))
	seen := map[string]bool{}
	for i, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			return nil, fmt.Errorf("%w: %s ids are required", apperrs.ErrInvalid, noun)
		}
		if seen[id] {
			return nil, fmt.Errorf("%w: duplicate %s id %s", apperrs.ErrInvalid, noun, id)
		}
		clean[i], seen[id] = id, true
	}
	if len(ids) != len(existingIDs) {
		return nil, fmt.Errorf("%w: every %s must be listed in the new order", apperrs.ErrInvalid, noun)
	}
	for _, eid := range existingIDs {
		if !seen[eid] {
			return nil, fmt.Errorf("%w: every %s must be listed in the new order", apperrs.ErrInvalid, noun)
		}
	}
	return clean, nil
}

// Reorder sets the display order of the workspace's projects the caller is in (projects:create): each must appear
// exactly once, and a project hidden from them keeps its place among the others.
func (s *Service) Reorder(ctx context.Context, workspaceID string, order []string) error {
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID == "" {
		return fmt.Errorf("%w: workspace id is required", apperrs.ErrInvalid)
	}
	if err := s.requireIn(ctx, workspaceID, permissions.ProjectsCreate); err != nil {
		return err
	}
	projects, err := s.repo.List(ctx, workspaceID)
	if err != nil {
		return fmt.Errorf("list projects: %w", err)
	}
	visible, err := s.openable(ctx, workspaceID, slices.Clone(projects))
	if err != nil {
		return err
	}
	if order, err = cleanReorderIDs(order, projectIDs(visible), "project"); err != nil {
		return err
	}
	return s.repo.Reorder(ctx, inTheirSlots(projectIDs(projects), projectIDs(visible), order), eventbus.OutboxEvent{
		ID: ids.New(), Topic: TopicProjectReordered, Payload: ProjectReorderedEvent{WorkspaceID: workspaceID, ActorID: identity.ActorID(ctx)},
	})
}

func projectIDs(projects []*Project) []string {
	out := make([]string, len(projects))
	for i, p := range projects {
		out[i] = p.ID
	}
	return out
}

// inTheirSlots refills the slots of moved within all from ordered, so every other project keeps its place.
func inTheirSlots(all, moved, ordered []string) []string {
	out := slices.Clone(all)
	next := 0
	for i, id := range out {
		if !slices.Contains(moved, id) {
			continue
		}
		out[i] = ordered[next]
		next++
	}
	return out
}

// DeleteImpact reports what removing a project would affect, so the management UI can warn before the owner confirms.
func (s *Service) DeleteImpact(ctx context.Context, id string) (DeleteImpact, error) {
	if err := s.requireOn(ctx, id, permissions.ProjectsRead); err != nil {
		return DeleteImpact{}, fmt.Errorf("impact of deleting project %s: %w", id, err)
	}
	return s.deleteImpact(ctx, id)
}

func (s *Service) deleteImpact(ctx context.Context, id string) (DeleteImpact, error) {
	if _, err := s.repo.Get(ctx, id); err != nil {
		return DeleteImpact{}, fmt.Errorf("impact of deleting project %s: %w", id, err)
	}
	tickets, err := s.repo.CountTickets(ctx, id)
	if err != nil {
		return DeleteImpact{}, fmt.Errorf("impact of deleting project %s: %w", id, err)
	}
	repos, err := s.repo.CountRepos(ctx, id)
	if err != nil {
		return DeleteImpact{}, fmt.Errorf("impact of deleting project %s: %w", id, err)
	}
	services, err := s.repo.CountServices(ctx, id)
	if err != nil {
		return DeleteImpact{}, fmt.Errorf("impact of deleting project %s: %w", id, err)
	}
	docs, err := s.repo.CountDocs(ctx, id)
	if err != nil {
		return DeleteImpact{}, fmt.Errorf("impact of deleting project %s: %w", id, err)
	}
	return DeleteImpact{Tickets: tickets, Repos: repos, Services: services, Docs: docs, RestrictedMembers: []RestrictedMember{}}, nil
}

// TicketCounts counts the project's tickets by status, category, type and label, for the settings lists beside each row.
func (s *Service) TicketCounts(ctx context.Context, id string) (TicketUsage, error) {
	if err := s.requireOn(ctx, id, permissions.ProjectsRead); err != nil {
		return TicketUsage{}, fmt.Errorf("ticket counts of project %s: %w", id, err)
	}
	if _, err := s.repo.Get(ctx, id); err != nil {
		return TicketUsage{}, fmt.Errorf("ticket counts of project %s: %w", id, err)
	}
	usage, err := s.repo.CountTicketUsage(ctx, id)
	if err != nil {
		return TicketUsage{}, fmt.Errorf("ticket counts of project %s: %w", id, err)
	}
	return usage, nil
}

// Delete removes a project (projects:delete); refused while it has tickets, repos, services, or docs, to avoid orphans.
func (s *Service) Delete(ctx context.Context, id string) error {
	if err := s.requireOn(ctx, id, permissions.ProjectsDelete); err != nil {
		return err
	}
	current, err := s.repo.Get(ctx, id)
	if err != nil {
		return fmt.Errorf("delete project %s: %w", id, err)
	}
	impact, err := s.deleteImpact(ctx, id)
	if err != nil {
		return err
	}
	if impact.Tickets > 0 || impact.Repos > 0 || impact.Services > 0 || impact.Docs > 0 {
		return fmt.Errorf("%w: project has %d ticket(s), %d repo(s), %d service(s) and %d doc(s), docs in its trash included; move or delete them first",
			apperrs.ErrConflict, impact.Tickets, impact.Repos, impact.Services, impact.Docs)
	}
	var payload any = ProjectDeletedEvent{ProjectID: id, WorkspaceID: current.WorkspaceID, ActorID: identity.ActorID(ctx)}
	if s.projectReaders != nil {
		readers, err := s.projectReaders(ctx, *current)
		if err != nil {
			return fmt.Errorf("who opens project %s: %w", id, err)
		}
		payload = eventbus.ToPeople(payload, readers)
	}
	deleted := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicProjectDeleted, Payload: payload}
	if err := s.repo.Delete(ctx, id, deleted); err != nil {
		return fmt.Errorf("delete project %s: %w", id, err)
	}
	return nil
}

// AddRepo associates a repository with a project (projects:write); a tests repository also records tests as separate.
func (s *Service) AddRepo(ctx context.Context, projectID, owner, name, connectorID string, role RepoRole) error {
	if err := s.requireOn(ctx, projectID, permissions.ProjectsWrite); err != nil {
		return err
	}
	owner = strings.TrimSpace(owner)
	name = strings.TrimSpace(name)
	if err := checkRepoName(owner, name); err != nil {
		return err
	}
	// The owner says which host the repository is on, so a connector named beside it can only agree.
	hosted := repohost.ConnectorOf(owner)
	connectorID = strings.TrimSpace(connectorID)
	if connectorID != "" && connectorID != hosted && (connectorID == repohost.Connector || hosted == repohost.Connector) {
		return fmt.Errorf("%w: connector_id does not fit the owner %s: a repository on a connected git host is acme@git.example.com, one on GitHub acme", apperrs.ErrInvalid, owner)
	}
	connectorID = cmp.Or(connectorID, hosted)
	if role == "" {
		role = RepoRoleApp
	}
	if !role.Valid() {
		return fmt.Errorf("%w: repo role must be %q or %q", apperrs.ErrInvalid, RepoRoleApp, RepoRoleTests)
	}
	project, err := s.repo.Get(ctx, projectID)
	if err != nil {
		return fmt.Errorf("add repo to project %s: %w", projectID, err)
	}
	err = s.repo.AddRepo(ctx, projectID, RepoRef{Owner: owner, Name: name, FullName: owner + "/" + name, ConnectorID: connectorID, Role: role}, repositoriesChanged(ctx, project))
	if errors.Is(err, apperrs.ErrConflict) {
		err = s.explainRepoClash(ctx, projectID, owner, name, role)
	}
	if err != nil {
		return err
	}
	if role != RepoRoleTests || project.TestsLocation == TestsLocationSeparate {
		return nil
	}
	_, err = s.saveTestsLocation(ctx, project.ID, TestsLocationSeparate)
	return err
}

// explainRepoClash turns a repository already attached somewhere into a no-op when it is already here in this role,
// and otherwise into a conflict that says where it is, because a repository belongs to one project in one role.
func (s *Service) explainRepoClash(ctx context.Context, projectID, owner, name string, role RepoRole) error {
	existing, err := s.repo.GetRepoByFullName(ctx, owner, name)
	if err != nil {
		return fmt.Errorf("add repo %s/%s: %w", owner, name, err)
	}
	if existing.ProjectID != projectID {
		return fmt.Errorf("%w: %s/%s is already attached to another project", apperrs.ErrConflict, owner, name)
	}
	if existing.Role == role {
		return nil
	}
	if existing.Role == RepoRoleTests {
		return fmt.Errorf("%w: %s/%s is already this project's tests repository, so it can't also be deployed", apperrs.ErrConflict, owner, name)
	}
	return fmt.Errorf("%w: %s/%s is already the repository this project deploys; pick a different one for tests", apperrs.ErrConflict, owner, name)
}

func checkRepoName(owner, name string) error {
	if owner == "" || name == "" {
		return fmt.Errorf("%w: repo owner and name are required", apperrs.ErrInvalid)
	}
	return cmp.Or(limits.Name("a repository's owner", owner, ""), limits.Name("a repository's name", name, ""))
}

// SetTestsLocation records where a project's tests live (projects:write); "" withdraws the answer.
func (s *Service) SetTestsLocation(ctx context.Context, projectID string, location TestsLocation) (*Project, error) {
	if err := s.requireOn(ctx, projectID, permissions.ProjectsWrite); err != nil {
		return nil, err
	}
	location = TestsLocation(strings.TrimSpace(string(location)))
	if !location.Valid() {
		return nil, fmt.Errorf("%w: tests location must be %q, %q, or empty", apperrs.ErrInvalid, TestsLocationSame, TestsLocationSeparate)
	}
	saved, err := s.saveTestsLocation(ctx, projectID, location)
	if err != nil {
		return nil, err
	}
	return s.forViewer(ctx, saved), nil
}

func (s *Service) saveTestsLocation(ctx context.Context, projectID string, location TestsLocation) (*Project, error) {
	updated, err := s.repo.Update(ctx, projectID, func(p *Project) ([]eventbus.OutboxEvent, error) {
		if p.TestsLocation == location {
			return nil, nil
		}
		p.TestsLocation, p.UpdatedAt = location, s.now().UTC()
		return []eventbus.OutboxEvent{repositoriesChanged(ctx, p)}, nil
	})
	if err != nil {
		return nil, fmt.Errorf("set tests location for project %s: %w", projectID, err)
	}
	return updated, nil
}

// RemoveRepo dissociates a repository from its project (projects:write).
func (s *Service) RemoveRepo(ctx context.Context, owner, name string) error {
	owner = strings.TrimSpace(owner)
	name = strings.TrimSpace(name)
	if owner == "" || name == "" {
		return fmt.Errorf("%w: repo owner and name are required", apperrs.ErrInvalid)
	}
	ref, err := s.repo.GetRepoByFullName(ctx, owner, name)
	if err != nil {
		return fmt.Errorf("remove repo %s/%s: %w", owner, name, err)
	}
	if err := s.requireOn(ctx, ref.ProjectID, permissions.ProjectsWrite); err != nil {
		return err
	}
	project, err := s.repo.Get(ctx, ref.ProjectID)
	if err != nil {
		return fmt.Errorf("remove repo %s/%s: %w", owner, name, err)
	}
	if err := s.repo.RemoveRepo(ctx, ref.Owner, ref.Name, repositoriesChanged(ctx, project)); err != nil {
		return fmt.Errorf("remove repo %s/%s: %w", owner, name, err)
	}
	return nil
}

// GetRepoByFullName reverse-looks-up which RepoRef owner/name is linked under, regardless of project.
func (s *Service) GetRepoByFullName(ctx context.Context, owner, name string) (RepoRef, error) {
	owner = strings.TrimSpace(owner)
	name = strings.TrimSpace(name)
	if owner == "" || name == "" {
		return RepoRef{}, fmt.Errorf("%w: repo owner and name are required", apperrs.ErrInvalid)
	}
	ref, err := s.repo.GetRepoByFullName(ctx, owner, name)
	if err != nil {
		return RepoRef{}, fmt.Errorf("get repo %s/%s: %w", owner, name, err)
	}
	return ref, nil
}

// ListRepos returns the repositories associated with a project.
func (s *Service) ListRepos(ctx context.Context, projectID string) ([]RepoRef, error) {
	if strings.TrimSpace(projectID) == "" {
		return nil, fmt.Errorf("%w: project id is required", apperrs.ErrInvalid)
	}
	if err := s.requireOn(ctx, projectID, permissions.ProjectsRead); err != nil {
		return nil, err
	}
	repos, err := s.repo.ListRepos(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list repos for project %s: %w", projectID, err)
	}
	return repos, nil
}

// MoveTicket moves a ticket into a project under the same id; its number changes unless it is above every one used there.
func (s *Service) MoveTicket(ctx context.Context, ticketID, projectID string) error {
	if strings.TrimSpace(ticketID) == "" {
		return fmt.Errorf("%w: ticket id is required", apperrs.ErrInvalid)
	}
	if _, err := s.repo.Get(ctx, projectID); err != nil {
		return fmt.Errorf("move ticket to project %s: %w", projectID, err)
	}
	if err := s.requireOn(ctx, projectID, permissions.TicketsWrite); err != nil {
		return fmt.Errorf("move ticket to project %s: %w", projectID, err)
	}
	from, err := s.requireOnTicket(ctx, ticketID)
	if err != nil {
		return fmt.Errorf("move ticket %s: %w", ticketID, err)
	}
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicTicketProjectChanged, Payload: TicketProjectChangedEvent{TicketID: ticketID, ProjectID: projectID, PreviousProjectID: from}}
	if err := s.repo.MoveTicket(ctx, ticketID, projectID, evt); err != nil {
		return fmt.Errorf("move ticket %s: %w", ticketID, err)
	}
	return nil
}

// requireOnTicket checks tickets:write in the project a ticket sits in now, and returns that project.
func (s *Service) requireOnTicket(ctx context.Context, ticketID string) (string, error) {
	if s.tickets == nil {
		return "", permissions.Ungated(ctx)
	}
	projectID, err := s.tickets.ProjectOfTicket(ctx, ticketID)
	if err != nil {
		return "", err
	}
	return projectID, s.requireOn(ctx, projectID, permissions.TicketsWrite)
}

// nextPosition is the display position after workspaceID's last project, refusing a prefix already in use there.
func (s *Service) nextPosition(ctx context.Context, workspaceID, prefix string) (int, error) {
	projects, err := s.repo.List(ctx, workspaceID)
	if err != nil {
		return 0, fmt.Errorf("list projects: %w", err)
	}
	position := len(projects)
	for _, p := range projects {
		if p.Prefix == prefix {
			return 0, fmt.Errorf("%w: project prefix %q is already in use", apperrs.ErrInvalid, prefix)
		}
		if p.Position >= position {
			position = p.Position + 1
		}
	}
	return position, nil
}

// seedMemories is the instance's default memories, copied into the project once (ADR 0194); none until wired.
func (s *Service) seedMemories(ctx context.Context) ([]SeedMemory, error) {
	if s.memories == nil {
		return nil, nil
	}
	seeds, err := s.memories.ProjectMemories(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the default memories: %w", err)
	}
	return seeds, nil
}
