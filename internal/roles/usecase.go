package roles

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/limits"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/turns"
	"github.com/otal-labs/nexul/internal/platform/welcomestep"
)

// Service is the roles use-case layer: the workspace-scoped role catalog and its protected Owner role.
type Service struct {
	repo      Repo
	members   MemberGate
	perms     PermissionGate
	templates TemplateRoles
	now       func() time.Time
	// changing has a role's changes made one after the other.
	changing turns.Turns
}

// NewService wires the roles use-cases; members may be nil, wired later via SetMemberGate to break a cycle.
func NewService(repo Repo, members MemberGate) *Service {
	return &Service{repo: repo, members: members, now: time.Now}
}

// SetMemberGate wires the tenancy-domain member lookup after both services exist (see NewService).
func (s *Service) SetMemberGate(g MemberGate) {
	s.members = g
}

// SetPermissionGate wires the access domain's per-workspace grid; unset, nobody holds anything here.
func (s *Service) SetPermissionGate(g PermissionGate) {
	s.perms = g
}

// CreateOwnerRole creates workspaceID's protected Owner role; it bypasses every check via IsOwnerRole, not its set.
func (s *Service) CreateOwnerRole(ctx context.Context, workspaceID string) (*Role, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID == "" {
		return nil, fmt.Errorf("%w: workspace id is required", apperrs.ErrInvalid)
	}
	now := s.now().UTC()
	r := &Role{
		ID:          ids.New(),
		WorkspaceID: workspaceID,
		Name:        "Owner",
		IsOwnerRole: true,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.repo.Create(ctx, r); err != nil {
		return nil, fmt.Errorf("create owner role for workspace %s: %w", workspaceID, err)
	}
	return withOwnerSteps(r), nil
}

// withOwnerSteps gives the Owner role its welcome steps, which live in code and never in its row.
func withOwnerSteps(r *Role) *Role {
	if r.IsOwnerRole {
		r.WelcomeSteps = slices.Clone(welcomestep.Owner)
	}
	return r
}

// Create makes a new custom role in workspaceID; actorUserID must hold roles:write or the Owner bypass. A welcome step
// and the show locked actions switch give no power, so they need nothing more.
func (s *Service) Create(ctx context.Context, workspaceID, actorUserID, name, description string, perms permissions.Set, steps []string, showLockedActions bool) (*Role, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	name = strings.TrimSpace(name)
	if workspaceID == "" {
		return nil, fmt.Errorf("%w: workspace id is required", apperrs.ErrInvalid)
	}
	if name == "" {
		return nil, fmt.Errorf("%w: role name is required", apperrs.ErrInvalid)
	}
	if err := limits.Name("a role's name", name, ""); err != nil {
		return nil, err
	}
	description, err := checkDescription(description)
	if err != nil {
		return nil, err
	}
	steps, err = welcomestep.Parse(steps)
	if err != nil {
		return nil, err
	}
	if err := s.requireManageRoles(ctx, workspaceID, actorUserID); err != nil {
		return nil, err
	}
	if err := s.requireHolds(ctx, workspaceID, actorUserID, perms); err != nil {
		return nil, err
	}
	now := s.now().UTC()
	r := &Role{
		ID:                ids.New(),
		WorkspaceID:       workspaceID,
		Name:              name,
		Description:       description,
		Permissions:       perms,
		WelcomeSteps:      steps,
		ShowLockedActions: showLockedActions,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	if err := s.repo.Create(ctx, r, made(r, actorUserID)); err != nil {
		return nil, fmt.Errorf("create role in workspace %s: %w", workspaceID, err)
	}
	return r, nil
}

// made tells open pages of a new role, which nobody holds yet, so no Welcome step is given to anyone.
func made(r *Role, actorUserID string) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicUpdated, Payload: RoleEvent{
		RoleID: r.ID, WorkspaceID: r.WorkspaceID, ActorID: actorUserID, Description: r.Description, ShowLockedActions: r.ShowLockedActions,
	}}
}

// Get returns a role scoped to workspaceID; a role from another workspace is reported not found, never leaked.
func (s *Service) Get(ctx context.Context, workspaceID, roleID string) (*Role, error) {
	r, err := s.getInWorkspace(ctx, workspaceID, roleID)
	if err != nil {
		return nil, err
	}
	return r, nil
}

// List returns every role in workspaceID (Owner included).
func (s *Service) List(ctx context.Context, workspaceID string) ([]*Role, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID == "" {
		return nil, fmt.Errorf("%w: workspace id is required", apperrs.ErrInvalid)
	}
	rs, err := s.repo.List(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list roles for workspace %s: %w", workspaceID, err)
	}
	for _, r := range rs {
		withOwnerSteps(r)
	}
	return rs, nil
}

// ListForMember lists workspaceID's roles for one of its members, what each grants only to a holder of roles:read;
// anyone else is told it does not exist. Every member reads the names, which pickers and permission panels show.
func (s *Service) ListForMember(ctx context.Context, workspaceID, actorUserID string) ([]*Role, error) {
	if err := s.requireMember(ctx, workspaceID, actorUserID); err != nil {
		return nil, err
	}
	rs, err := s.List(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	held, err := s.held(ctx, workspaceID, actorUserID)
	if err != nil {
		return nil, err
	}
	if held.Has(permissions.RolesRead) {
		return rs, nil
	}
	for i, r := range rs {
		rs[i] = nameOnly(r)
	}
	return rs, nil
}

// GetForMember reads one of workspaceID's roles for one of its members as ListForMember does; anyone else is told it
// does not exist.
func (s *Service) GetForMember(ctx context.Context, workspaceID, roleID, actorUserID string) (*Role, error) {
	if err := s.requireMember(ctx, workspaceID, actorUserID); err != nil {
		return nil, err
	}
	r, err := s.Get(ctx, workspaceID, roleID)
	if err != nil {
		return nil, err
	}
	held, err := s.held(ctx, workspaceID, actorUserID)
	if err != nil {
		return nil, err
	}
	if held.Has(permissions.RolesRead) {
		return r, nil
	}
	return nameOnly(r), nil
}

// nameOnly is r without what it grants: its permissions, welcome steps and locked-actions switch.
func nameOnly(r *Role) *Role {
	out := *r
	out.Permissions, out.WelcomeSteps, out.ShowLockedActions = permissions.Set{}, []string{}, false
	return &out
}

// requireMember answers not found for a caller outside workspaceID, so its roles never leak to other workspaces.
func (s *Service) requireMember(ctx context.Context, workspaceID, actorUserID string) error {
	if strings.TrimSpace(actorUserID) == "" {
		return fmt.Errorf("%w: actor user id is required", apperrs.ErrInvalid)
	}
	if err := s.members.RequireMember(ctx, workspaceID, actorUserID); err != nil {
		if errors.Is(err, apperrs.ErrNotFound) || errors.Is(err, apperrs.ErrForbidden) {
			return fmt.Errorf("%w: workspace %s", apperrs.ErrNotFound, workspaceID)
		}
		return fmt.Errorf("resolve membership in workspace %s: %w", workspaceID, err)
	}
	return nil
}

// Update renames a custom role and replaces its permissions and welcome steps, a nil description or nil steps keeping
// what it has, and sets the show locked actions switch unless it is nil; the Owner role can't be renamed or edited. The
// steps the save adds are named on role.updated, which gives them again.
func (s *Service) Update(ctx context.Context, workspaceID, roleID, actorUserID, name string, description *string, perms permissions.Set, steps []string, showLockedActions *bool) (*Role, error) {
	defer s.changing.Take(roleID)()
	return s.update(ctx, workspaceID, roleID, actorUserID, name, description, perms, steps, showLockedActions)
}

func (s *Service) update(ctx context.Context, workspaceID, roleID, actorUserID, name string, description *string, perms permissions.Set, steps []string, showLockedActions *bool) (*Role, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("%w: role name is required", apperrs.ErrInvalid)
	}
	if description != nil {
		checked, err := checkDescription(*description)
		if err != nil {
			return nil, err
		}
		description = &checked
	}
	steps, err := welcomestep.Parse(steps)
	if err != nil {
		return nil, err
	}
	r, err := s.getInWorkspace(ctx, workspaceID, roleID)
	if err != nil {
		return nil, err
	}
	if r.IsOwnerRole {
		return nil, fmt.Errorf("%w: the Owner role can't be renamed or edited; its welcome steps are always %s", apperrs.ErrInvalid, strings.Join(welcomestep.Owner, ", "))
	}
	if err := s.requireManageRoles(ctx, workspaceID, actorUserID); err != nil {
		return nil, err
	}
	// Only what the edit adds is a grant; a permission the role already carried may stay without the editor holding it.
	if err := s.requireHolds(ctx, workspaceID, actorUserID, perms.Except(r.Permissions)); err != nil {
		return nil, err
	}
	var added []string
	if steps != nil {
		added = welcomestep.Added(r.WelcomeSteps, steps)
		r.WelcomeSteps = steps
	}
	if description != nil {
		r.Description = *description
	}
	if showLockedActions != nil {
		r.ShowLockedActions = *showLockedActions
	}
	if err := limits.Name("a role's name", name, r.Name); err != nil {
		return nil, err
	}
	r.Name = name
	r.Permissions = perms
	r.UpdatedAt = s.now().UTC()
	event := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicUpdated, Payload: RoleEvent{
		RoleID: r.ID, WorkspaceID: r.WorkspaceID, ActorID: actorUserID, Description: r.Description, WelcomeStepsAdded: added, ShowLockedActions: r.ShowLockedActions,
	}}
	if err := s.repo.Update(ctx, r, event); err != nil {
		return nil, fmt.Errorf("update role %s: %w", roleID, err)
	}
	return r, nil
}

// Delete removes a custom role, also from everyone holding it, who may be left with none (ADR 0148); the Owner role
// can't be deleted. Its holders are told as for an edit, and each one's membership as for a role taken away.
func (s *Service) Delete(ctx context.Context, workspaceID, roleID, actorUserID string) error {
	r, err := s.getInWorkspace(ctx, workspaceID, roleID)
	if err != nil {
		return err
	}
	if r.IsOwnerRole {
		return fmt.Errorf("%w: the Owner role can't be deleted", apperrs.ErrInvalid)
	}
	// Delete on top of the write deleting took before delete was checked, so no role gains it.
	if err := s.requireManageRoles(ctx, workspaceID, actorUserID); err != nil {
		return err
	}
	if err := s.requireAction(ctx, workspaceID, actorUserID, permissions.RolesDelete); err != nil {
		return err
	}
	holders, err := s.members.HolderEvents(ctx, workspaceID, roleID, actorUserID)
	if err != nil {
		return fmt.Errorf("list holders of role %s: %w", roleID, err)
	}
	if len(holders) > 0 {
		if err := s.requireTakeable(ctx, r, actorUserID); err != nil {
			return fmt.Errorf("deleting a role takes it from everyone holding it, and you can't take away a role you couldn't give: %w", err)
		}
	}
	event := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicUpdated, Payload: RoleEvent{RoleID: r.ID, WorkspaceID: r.WorkspaceID, ActorID: actorUserID, Description: r.Description}}
	if err := s.repo.Delete(ctx, roleID, append(holders, event)...); err != nil {
		return fmt.Errorf("delete role %s: %w", roleID, err)
	}
	return nil
}

// requireTakeable is the check on taking r away from someone (ADR 0148), which deleting it does to everyone. The
// workspace's Owner deletes any role of it, one carrying instance permissions they don't hold included.
func (s *Service) requireTakeable(ctx context.Context, r *Role, actorUserID string) error {
	if s.perms == nil {
		return permissions.RequireHeld(r.Permissions, nil)
	}
	owner, err := s.perms.IsOwner(ctx, actorUserID, r.WorkspaceID)
	if err != nil {
		return fmt.Errorf("read whether %s owns workspace %s: %w", actorUserID, r.WorkspaceID, err)
	}
	if owner {
		return nil
	}
	if err := s.requireHolds(ctx, r.WorkspaceID, actorUserID, r.Permissions); err != nil {
		return err
	}
	return s.perms.RequireRoleRules(ctx, actorUserID, r.WorkspaceID, []string{r.ID}, true)
}

// Clone copies a custom role into another workspace, needing roles:clone in the source ("" = the role's own) and roles:write in the target.
func (s *Service) Clone(ctx context.Context, sourceWorkspaceID, roleID, targetWorkspaceID, actorUserID string) (*Role, error) {
	targetWorkspaceID = strings.TrimSpace(targetWorkspaceID)
	if targetWorkspaceID == "" {
		return nil, fmt.Errorf("%w: target workspace id is required", apperrs.ErrInvalid)
	}
	source, err := s.cloneSource(ctx, sourceWorkspaceID, roleID)
	if err != nil {
		return nil, err
	}
	if err := s.requireAction(ctx, source.WorkspaceID, actorUserID, permissions.RolesClone); err != nil {
		return nil, err
	}
	if source.IsOwnerRole {
		return nil, fmt.Errorf("%w: the Owner role can't be cloned; every workspace already has its own", apperrs.ErrInvalid)
	}
	if targetWorkspaceID == source.WorkspaceID {
		return nil, fmt.Errorf("%w: pick a workspace other than the one the role is in", apperrs.ErrInvalid)
	}
	if err := s.requireAction(ctx, targetWorkspaceID, actorUserID, permissions.RolesWrite); err != nil {
		if errors.Is(err, apperrs.ErrNotFound) {
			return nil, fmt.Errorf("%w: you aren't a member of the target workspace", apperrs.ErrForbidden)
		}
		return nil, err
	}
	if err := s.requireHolds(ctx, targetWorkspaceID, actorUserID, source.Permissions); err != nil {
		return nil, err
	}
	taken, err := s.repo.List(ctx, targetWorkspaceID)
	if err != nil {
		return nil, fmt.Errorf("list roles for workspace %s: %w", targetWorkspaceID, err)
	}
	now := s.now().UTC()
	r := &Role{
		ID:                ids.New(),
		WorkspaceID:       targetWorkspaceID,
		Name:              freeName(source.Name, taken),
		Description:       source.Description,
		Permissions:       permissions.SetOf(source.Permissions...),
		WelcomeSteps:      slices.Clone(source.WelcomeSteps),
		ShowLockedActions: source.ShowLockedActions,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	if err := s.repo.Create(ctx, r, made(r, actorUserID)); err != nil {
		return nil, fmt.Errorf("clone role %s into workspace %s: %w", roleID, targetWorkspaceID, err)
	}
	return r, nil
}

func (s *Service) cloneSource(ctx context.Context, sourceWorkspaceID, roleID string) (*Role, error) {
	if strings.TrimSpace(sourceWorkspaceID) != "" {
		return s.getInWorkspace(ctx, sourceWorkspaceID, roleID)
	}
	roleID = strings.TrimSpace(roleID)
	if roleID == "" {
		return nil, fmt.Errorf("%w: role id is required", apperrs.ErrInvalid)
	}
	r, err := s.repo.Get(ctx, roleID)
	if err != nil {
		return nil, fmt.Errorf("get role %s: %w", roleID, err)
	}
	return r, nil
}

// freeName returns name, or the first "<name> (copy)", "<name> (copy 2)", ... no role in taken already uses.
func freeName(name string, taken []*Role) string {
	used := make(map[string]bool, len(taken))
	for _, r := range taken {
		used[strings.ToLower(r.Name)] = true
	}
	candidate := limits.CutName(name)
	for n := 1; used[strings.ToLower(candidate)]; n++ {
		candidate = limits.NameWith(name, " (copy)")
		if n > 1 {
			candidate = limits.NameWith(name, fmt.Sprintf(" (copy %d)", n))
		}
	}
	return candidate
}

func (s *Service) getInWorkspace(ctx context.Context, workspaceID, roleID string) (*Role, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	roleID = strings.TrimSpace(roleID)
	if workspaceID == "" {
		return nil, fmt.Errorf("%w: workspace id is required", apperrs.ErrInvalid)
	}
	if roleID == "" {
		return nil, fmt.Errorf("%w: role id is required", apperrs.ErrInvalid)
	}
	r, err := s.repo.Get(ctx, roleID)
	if err != nil {
		return nil, fmt.Errorf("get role %s: %w", roleID, err)
	}
	if r.WorkspaceID != workspaceID {
		return nil, fmt.Errorf("get role %s: %w", roleID, apperrs.ErrNotFound)
	}
	return withOwnerSteps(r), nil
}

// requireHolds refuses a role carrying an action actorUserID does not hold in workspaceID, or an instance area's they do
// not hold at instance level (ADR 0088, ADR 0151).
func (s *Service) requireHolds(ctx context.Context, workspaceID, actorUserID string, grant permissions.Set) error {
	if s.perms == nil {
		return permissions.RequireHeld(grant, nil)
	}
	return permissions.Told(ctx, func(ctx context.Context) error {
		return permissions.RequireHeld(grant, permissions.SetOfStrings(s.perms.GrantablePermissions(ctx, actorUserID, workspaceID)))
	})
}

// held is everything actorUserID holds in workspaceID, the union of their roles as the access domain answers it, or the
// read behind that answer that failed.
func (s *Service) held(ctx context.Context, workspaceID, actorUserID string) (permissions.Set, error) {
	if s.perms == nil {
		return nil, nil
	}
	return permissions.ToldOf(ctx, func(ctx context.Context) (permissions.Set, error) {
		return permissions.SetOfStrings(s.perms.WorkspacePermissions(ctx, actorUserID, workspaceID)), nil
	})
}

// requireManageRoles checks the Owner bypass, then roles:write, gating Create/Update/Delete on custom roles.
func (s *Service) requireManageRoles(ctx context.Context, workspaceID, actorUserID string) error {
	return s.requireAction(ctx, workspaceID, actorUserID, permissions.RolesWrite)
}

// requireAction checks the actor is a member of workspaceID holding action there, through the access domain's answer.
func (s *Service) requireAction(ctx context.Context, workspaceID, actorUserID string, action permissions.Action) error {
	actorUserID = strings.TrimSpace(actorUserID)
	if actorUserID == "" {
		return fmt.Errorf("%w: actor user id is required", apperrs.ErrInvalid)
	}
	if err := s.members.RequireMember(ctx, workspaceID, actorUserID); err != nil {
		return fmt.Errorf("resolve membership in workspace %s: %w", workspaceID, err)
	}
	held, err := s.held(ctx, workspaceID, actorUserID)
	if err != nil {
		return err
	}
	if !held.Has(action) {
		return fmt.Errorf("%w: %s required", apperrs.ErrForbidden, action)
	}
	return nil
}
