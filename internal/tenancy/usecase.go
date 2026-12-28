package tenancy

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
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/turns"
)

// DefaultWorkspaceID is the id of the seeded single-tenant workspace the Owner Wizard binds new users to.
const DefaultWorkspaceID = "workspace-default"

// Service is the tenancy use-case layer: creating and listing workspaces.
type Service struct {
	// renaming has a workspace's name, address and mention chip changed one change after the other.
	renaming  turns.Turns
	repo      Repo
	members   MemberRepo
	invites   InviteRepo
	roles     RoleGate
	perm      PermissionGate
	roleNames RoleNameGate
	wsPerms   WorkspacePermissionGate
	allowlist AllowlistGate
	users     UserLookupGate
	channels  ChannelGate
	defaults  DefaultsGate
	accounts  AccountGate
	projects  ProjectGate
	instance  InstanceTemplates
	progress  TeamProgress
	now       func() time.Time
}

// InstanceTemplates reads the instance's text for a template kind and key, the code default until edited (ADR 0103).
type InstanceTemplates interface {
	Effective(ctx context.Context, kind, key string) (string, error)
}

// SetInstanceTemplates wires the instance layer an unedited workspace's mention chip template follows.
func (s *Service) SetInstanceTemplates(t InstanceTemplates) { s.instance = t }

// TeamProgress reads how far each person got after joining, without tenancy importing welcome (ADR 0017).
type TeamProgress interface {
	// WelcomeOf is each of userIDs' Welcome wizard progress, in one read per seam whatever their number.
	WelcomeOf(ctx context.Context, userIDs []string) (map[string]any, error)
	// Joins is the first invitation each person accepted, in one read.
	Joins(ctx context.Context) (map[string]*Joined, error)
}

// SetTeamProgress wires the Team's progress reads once the welcome domain exists; unset, Team shows none.
func (s *Service) SetTeamProgress(p TeamProgress) { s.progress = p }

// NewService wires the tenancy use-cases over their repos and permission gates.
func NewService(repo Repo, members MemberRepo, invites InviteRepo, roles RoleGate, perm PermissionGate, roleNames RoleNameGate, wsPerms WorkspacePermissionGate, allowlist AllowlistGate, users UserLookupGate, channels ChannelGate, defaults DefaultsGate, accounts AccountGate) *Service {
	return &Service{repo: repo, members: members, invites: invites, roles: roles, perm: perm, roleNames: roleNames, wsPerms: wsPerms, allowlist: allowlist, users: users, channels: channels, defaults: defaults, accounts: accounts, now: time.Now}
}

// Create adds a workspace and binds userID as its Owner; requires workspaces:create in any workspace, which makes
// that permission as strong as Owner (ADR 0088).
func (s *Service) Create(ctx context.Context, userID, name string) (*Workspace, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, fmt.Errorf("%w: user id is required", apperrs.ErrInvalid)
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("%w: workspace name is required", apperrs.ErrInvalid)
	}
	if err := limits.Name("a workspace's name", name, ""); err != nil {
		return nil, err
	}
	ok, err := s.perm.HoldsAnywhere(ctx, userID, permissions.WorkspacesCreate)
	if err != nil {
		return nil, fmt.Errorf("check %s: %w", permissions.WorkspacesCreate, err)
	}
	if !ok {
		return nil, fmt.Errorf("%w: %s required", apperrs.ErrForbidden, permissions.WorkspacesCreate)
	}
	slug, err := s.freeSlug(ctx, Slugify(name))
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	w := &Workspace{ID: ids.New(), Name: name, Slug: slug, CreatedAt: now, UpdatedAt: now}
	if err := s.repo.Create(ctx, w); err != nil {
		return nil, fmt.Errorf("create workspace: %w", err)
	}
	if err := s.furnish(ctx, w.ID, userID); err != nil {
		return nil, err
	}
	return w, s.withChips(ctx, w)
}

// furnish gives a workspace its defaults and #general, and userID as its Owner last: whoever is in a workspace finds all of
// it there, and one that stopped halfway has nobody in it, which is what a retry goes by.
func (s *Service) furnish(ctx context.Context, workspaceID, userID string) error {
	// A closed tab must not stop it halfway.
	ctx = context.WithoutCancel(ctx)
	if err := s.defaults.SeedWorkspaceDefaults(ctx, workspaceID); err != nil {
		return fmt.Errorf("seed defaults for workspace %s: %w", workspaceID, err)
	}
	if err := s.channels.CreateGeneralChannel(ctx, workspaceID, userID); err != nil {
		return fmt.Errorf("create general channel for workspace %s: %w", workspaceID, err)
	}
	roleID, err := s.roles.CreateOwnerRole(ctx, workspaceID)
	if err != nil {
		return fmt.Errorf("create owner role for workspace %s: %w", workspaceID, err)
	}
	if err := s.join(ctx, userID, userID, workspaceID, roleID); err != nil {
		return fmt.Errorf("bind %s as owner of workspace %s: %w", userID, workspaceID, err)
	}
	return nil
}

// freeSlug returns base, or base-2, base-3, and so on: the first that is neither reserved nor taken.
func (s *Service) freeSlug(ctx context.Context, base string) (string, error) {
	for n := 1; ; n++ {
		candidate := base
		if n > 1 {
			suffix := fmt.Sprintf("-%d", n)
			candidate = strings.TrimRight(base[:min(len(base), maxSlugLength-len(suffix))], "-") + suffix
		}
		if reservedSlugs[candidate] {
			continue
		}
		_, err := s.repo.GetBySlug(ctx, candidate)
		if errors.Is(err, apperrs.ErrNotFound) {
			return candidate, nil
		}
		if err != nil {
			return "", fmt.Errorf("check slug %s: %w", candidate, err)
		}
	}
}

// Rename changes the name, the slug, or both, and requires workspaces:write in the workspace. A nil field is kept, so
// links keep working through a rename unless the caller moves them on purpose; a change that alters neither is a no-op
// that publishes nothing.
func (s *Service) Rename(ctx context.Context, userID, id string, name, slug *string) (*Workspace, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, fmt.Errorf("%w: user id is required", apperrs.ErrInvalid)
	}
	if name != nil && strings.TrimSpace(*name) == "" {
		return nil, fmt.Errorf("%w: workspace name is required", apperrs.ErrInvalid)
	}
	if err := s.requireWorkspacePermission(ctx, userID, id, permissions.WorkspacesWrite); err != nil {
		return nil, err
	}
	defer s.renaming.Take(id)()
	current, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	updated := *current
	if name != nil {
		updated.Name = strings.TrimSpace(*name)
		if err := limits.Name("a workspace's name", updated.Name, current.Name); err != nil {
			return nil, err
		}
	}
	// One a workspace already has stays, though a later release may have come to need it.
	if slug != nil && *slug != current.Slug {
		if err := s.checkSlugFor(ctx, id, *slug); err != nil {
			return nil, err
		}
		updated.Slug = *slug
	}
	if updated.Name == current.Name && updated.Slug == current.Slug {
		return current, nil
	}
	updated.UpdatedAt = s.now().UTC()
	event := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicWorkspaceUpdated, Payload: WorkspaceEvent{WorkspaceID: id, Name: updated.Name, Slug: updated.Slug, ActorID: userID}}
	if err := s.repo.Update(ctx, &updated, event); err != nil {
		return nil, fmt.Errorf("rename workspace %s: %w", id, err)
	}
	return &updated, nil
}

func (s *Service) checkSlugFor(ctx context.Context, id, slug string) error {
	if !ValidSlug(slug) {
		return fmt.Errorf("%w: slug %q must be lowercase letters and digits joined by single dashes, at most %d characters, and not a reserved path such as settings", apperrs.ErrInvalid, slug, maxSlugLength)
	}
	other, err := s.repo.GetBySlug(ctx, slug)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("check slug %s: %w", slug, err)
	}
	if other.ID != id {
		return fmt.Errorf("%w: slug %q is taken by another workspace", apperrs.ErrConflict, slug)
	}
	return nil
}

// SetMentionChipTemplate changes how @-mention ticket chips render in workspace id; requires workspaces:write there.
// An empty template drops the workspace's own, so it follows the instance's again.
func (s *Service) SetMentionChipTemplate(ctx context.Context, actorID, id, template string) (*Workspace, error) {
	id = strings.TrimSpace(id)
	if err := s.requireWorkspacePermission(ctx, actorID, id, permissions.WorkspacesWrite); err != nil {
		return nil, err
	}
	defer s.renaming.Take(id)()
	current, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := limits.Text("a mention template", template, current.MentionChipTemplate); err != nil {
		return nil, err
	}
	updated := *current
	updated.MentionChipTemplate = template
	updated.MentionChipTemplateEdited = strings.TrimSpace(template) != ""
	updated.UpdatedAt = s.now().UTC()
	event := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicWorkspaceUpdated, Payload: WorkspaceEvent{WorkspaceID: id, Name: updated.Name, Slug: updated.Slug, ActorID: actorID}}
	if err := s.repo.Update(ctx, &updated, event); err != nil {
		return nil, fmt.Errorf("set mention chip template for workspace %s: %w", id, err)
	}
	return &updated, s.withChips(ctx, &updated)
}

// MentionChipTemplate is the chip template a member of workspace id sees, and whether the workspace edited its own.
func (s *Service) MentionChipTemplate(ctx context.Context, actorID, id string) (string, bool, error) {
	if _, err := s.members.RoleIDFor(ctx, id, actorID); err != nil {
		return "", false, fmt.Errorf("workspace %s: %w", id, err)
	}
	w, err := s.Get(ctx, id)
	if err != nil {
		return "", false, err
	}
	return w.MentionChipTemplate, w.MentionChipTemplateEdited, nil
}

// withChips fills in the instance's chip template wherever a workspace has not edited its own.
func (s *Service) withChips(ctx context.Context, ws ...*Workspace) error {
	instance := ""
	for _, w := range ws {
		if w.MentionChipTemplateEdited {
			continue
		}
		if instance == "" {
			body, err := s.instanceChip(ctx)
			if err != nil {
				return err
			}
			instance = body
		}
		w.MentionChipTemplate = instance
	}
	return nil
}

func (s *Service) instanceChip(ctx context.Context) (string, error) {
	if s.instance == nil {
		return DefaultMentionChipTemplate, nil
	}
	body, err := s.instance.Effective(ctx, TemplateKind, "")
	if err != nil {
		return "", fmt.Errorf("get the instance mention chip template: %w", err)
	}
	return body, nil
}

// BindDefaultWorkspaceOwner binds userID as owner of the pre-seeded default workspace without creating a new row.
func (s *Service) BindDefaultWorkspaceOwner(ctx context.Context, userID string) error {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return fmt.Errorf("%w: user id is required", apperrs.ErrInvalid)
	}
	if _, err := s.repo.Get(ctx, DefaultWorkspaceID); err != nil {
		return fmt.Errorf("get default workspace: %w", err)
	}
	// Idempotent: a retried wizard finish must not mint a second Owner role for an already-bound member.
	_, err := s.members.RoleIDFor(ctx, DefaultWorkspaceID, userID)
	if err == nil {
		return nil
	}
	if !errors.Is(err, apperrs.ErrNotFound) {
		return fmt.Errorf("read the default workspace's role of %s: %w", userID, err)
	}
	return s.furnish(ctx, DefaultWorkspaceID, userID)
}

// MemberRoleID is the first role userID holds in workspaceID, "" for none; apperrs.ErrNotFound for a non-member.
func (s *Service) MemberRoleID(ctx context.Context, workspaceID, userID string) (string, error) {
	roleID, err := s.members.RoleIDFor(ctx, workspaceID, userID)
	if err != nil {
		return "", fmt.Errorf("resolve role for user %s in workspace %s: %w", userID, workspaceID, err)
	}
	return roleID, nil
}

// Member returns userID's membership of workspaceID with their roles; apperrs.ErrNotFound for a non-member.
func (s *Service) Member(ctx context.Context, workspaceID, userID string) (*Member, error) {
	m, err := s.members.Member(ctx, workspaceID, userID)
	if err != nil {
		return nil, fmt.Errorf("resolve membership of %s in workspace %s: %w", userID, workspaceID, err)
	}
	return m, nil
}

// RolesEverywhere is MemberRoles in every workspace userID belongs to, by workspace id, in one read.
func (s *Service) RolesEverywhere(ctx context.Context, userID string) (map[string][]*TeamRole, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, fmt.Errorf("%w: user id is required", apperrs.ErrInvalid)
	}
	return s.members.TeamRolesEverywhere(ctx, strings.TrimSpace(userID))
}

// MemberRoles is every role userID holds in workspaceID, in the order given; apperrs.ErrNotFound for a non-member.
func (s *Service) MemberRoles(ctx context.Context, workspaceID, userID string) ([]*TeamRole, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	userID = strings.TrimSpace(userID)
	if workspaceID == "" || userID == "" {
		return nil, fmt.Errorf("%w: workspace id and user id are required", apperrs.ErrInvalid)
	}
	m, err := s.Member(ctx, workspaceID, userID)
	if err != nil {
		return nil, err
	}
	out := make([]*TeamRole, 0, len(m.RoleIDs))
	for _, roleID := range m.RoleIDs {
		name, err := s.roleNames.RoleName(ctx, workspaceID, roleID)
		if err != nil {
			return nil, fmt.Errorf("resolve role name %s: %w", roleID, err)
		}
		owner, err := s.roleNames.IsOwnerRole(ctx, workspaceID, roleID)
		if err != nil {
			return nil, fmt.Errorf("check owner role %s: %w", roleID, err)
		}
		out = append(out, &TeamRole{ID: roleID, Name: name, IsOwner: owner})
	}
	return out, nil
}

// MemberRoleName is the name of MemberRoleID's role.
func (s *Service) MemberRoleName(ctx context.Context, workspaceID, userID string) (string, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	userID = strings.TrimSpace(userID)
	if workspaceID == "" {
		return "", fmt.Errorf("%w: workspace id is required", apperrs.ErrInvalid)
	}
	if userID == "" {
		return "", fmt.Errorf("%w: user id is required", apperrs.ErrInvalid)
	}
	roleID, err := s.MemberRoleID(ctx, workspaceID, userID)
	if err != nil || roleID == "" {
		return "", err
	}
	name, err := s.roleNames.RoleName(ctx, workspaceID, roleID)
	if err != nil {
		return "", fmt.Errorf("resolve role name %s: %w", roleID, err)
	}
	return name, nil
}

// MemberPermissions returns an empty list, not an error, for an unresolvable member. An instance action is in it only
// when they hold it at instance level: being Owner of a workspace doesn't give it (ADR 0151).
func (s *Service) MemberPermissions(ctx context.Context, workspaceID, userID string) []string {
	return s.wsPerms.GrantablePermissions(ctx, userID, workspaceID)
}

// MyAccess is userID's own access in workspaceID: their roles, what they hold outside any project, and each project
// they are in with what they hold there. Every non-Owner reads as Restricted did, so a phone build from before projects
// were opt-in answers each project from its own list (ADR 0082, 0148).
func (s *Service) MyAccess(ctx context.Context, workspaceID, userID string) (*MyAccess, error) {
	roles, err := s.MemberRoles(ctx, workspaceID, userID)
	if err != nil {
		return nil, err
	}
	owner := slices.ContainsFunc(roles, func(r *TeamRole) bool { return r.IsOwner })
	held := s.MemberPermissions(ctx, workspaceID, userID)
	var newProject []string
	if !owner {
		inProject := func(a string) bool { return permissions.AreaOf(permissions.Action(a)) == permissions.AreaProject }
		if slices.Contains(held, string(permissions.ProjectsCreate)) {
			newProject = slices.DeleteFunc(slices.Clone(held), func(a string) bool { return !inProject(a) })
		}
		held = slices.DeleteFunc(held, inProject)
	}
	ws, err := s.repo.Get(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("get workspace %s: %w", workspaceID, err)
	}
	me := &MyAccess{Roles: roles, Permissions: held, Restricted: !owner, Projects: []MeProject{}, NewProjectActions: newProject, AccessSetupFinished: ws.AccessSetupFinished}
	for _, r := range roles {
		show, err := s.roleNames.ShowLockedActions(ctx, workspaceID, r.ID)
		if err != nil {
			return nil, fmt.Errorf("read the switch of role %s: %w", r.ID, err)
		}
		me.ShowLockedActions = me.ShowLockedActions || show
	}
	if s.projects == nil {
		return me, nil
	}
	if me.Projects, err = s.projects.ProjectActions(ctx, userID, workspaceID); err != nil {
		return nil, fmt.Errorf("read the projects %s is in: %w", userID, err)
	}
	return me, nil
}

// requireWorkspacePermission already covers Owner via WorkspacePermissionGate's bypass.
func (s *Service) requireWorkspacePermission(ctx context.Context, actorID, workspaceID string, action permissions.Action) error {
	return permissions.Told(ctx, func(ctx context.Context) error {
		if slices.Contains(s.wsPerms.WorkspacePermissions(ctx, actorID, workspaceID), string(action)) {
			return nil
		}
		return fmt.Errorf("%w: %s permission required", apperrs.ErrForbidden, action)
	})
}

func (s *Service) requireManageWorkspaceMembers(ctx context.Context, actorID, workspaceID string) error {
	return s.requireWorkspacePermission(ctx, actorID, workspaceID, permissions.MembersWrite)
}

// requireRemoveMembers is removing a member or an invite: the delete the role editor shows, on top of the write it took
// before delete was checked, so no role gains it.
func (s *Service) requireRemoveMembers(ctx context.Context, actorID, workspaceID string) error {
	if err := s.requireManageWorkspaceMembers(ctx, actorID, workspaceID); err != nil {
		return err
	}
	return s.requireWorkspacePermission(ctx, actorID, workspaceID, permissions.MembersDelete)
}

// requireHolds refuses a grant in workspaceID carrying an action actorID does not hold there, or an instance area's they
// do not hold at instance level (ADR 0088, ADR 0151).
func (s *Service) requireHolds(ctx context.Context, actorID, workspaceID string, grant permissions.Set) error {
	return permissions.Told(ctx, func(ctx context.Context) error {
		return permissions.RequireHeld(grant, permissions.SetOfStrings(s.wsPerms.GrantablePermissions(ctx, actorID, workspaceID)))
	})
}

// requireHoldsRole refuses assigning roleID unless actorID holds every action it grants in workspaceID.
func (s *Service) requireHoldsRole(ctx context.Context, actorID, workspaceID, roleID string) error {
	grant, err := s.roleNames.RolePermissions(ctx, workspaceID, roleID)
	if err != nil {
		return fmt.Errorf("read role %s: %w", roleID, err)
	}
	return s.requireHolds(ctx, actorID, workspaceID, grant)
}

// InviteMember requires login to already be allowlisted; an unknown login is held pending until first sign-in, with
// the one role a pending invite gives.
func (s *Service) InviteMember(ctx context.Context, actorID, workspaceID, login string, roleIDs ...string) error {
	workspaceID = strings.TrimSpace(workspaceID)
	login = strings.ToLower(strings.TrimSpace(login))
	roleIDs = trimmedIDs(roleIDs)
	if login == "" {
		return fmt.Errorf("%w: login is required", apperrs.ErrInvalid)
	}
	if len(roleIDs) == 0 {
		return fmt.Errorf("%w: role id is required", apperrs.ErrInvalid)
	}
	if err := s.requireManageWorkspaceMembers(ctx, actorID, workspaceID); err != nil {
		return err
	}
	if err := s.RequireGivable(ctx, actorID, workspaceID, roleIDs); err != nil {
		return err
	}
	allowed, err := s.allowlist.IsAllowlisted(ctx, login)
	if err != nil {
		return fmt.Errorf("check allowlist for %s: %w", login, err)
	}
	if !allowed {
		return fmt.Errorf("%w: %s must be on the instance allowlist before they can be invited to a workspace", apperrs.ErrInvalid, login)
	}
	userID, found, err := s.users.UserIDForLogin(ctx, login)
	if err != nil {
		return fmt.Errorf("resolve user for %s: %w", login, err)
	}
	if found {
		if err := s.join(ctx, actorID, userID, workspaceID, roleIDs...); err != nil {
			return fmt.Errorf("add member %s to workspace %s: %w", userID, workspaceID, err)
		}
		return nil
	}
	if len(roleIDs) > 1 {
		return fmt.Errorf("%w: %s hasn't signed in yet, and a pending invite gives one role; give the others once they join", apperrs.ErrInvalid, login)
	}
	if err := s.invites.Upsert(ctx, &Invite{WorkspaceID: workspaceID, Login: login, RoleID: roleIDs[0], InvitedBy: actorID, CreatedAt: s.now().UTC()}); err != nil {
		return fmt.Errorf("upsert invite for %s to workspace %s: %w", login, workspaceID, err)
	}
	return nil
}

// RequireGivable refuses giving any of roleIDs: the Owner role, a role holding more than actorID holds (ADR 0088), or one
// whose rules reach a machine or an instance area where actorID doesn't (ADR 0148).
func (s *Service) RequireGivable(ctx context.Context, actorID, workspaceID string, roleIDs []string) error {
	return s.requireMovable(ctx, actorID, workspaceID, roleIDs, false)
}

// requireMovable is RequireGivable, and with taking set the check on taking them away, which also hands back what their
// rules deny.
func (s *Service) requireMovable(ctx context.Context, actorID, workspaceID string, roleIDs []string, taking bool) error {
	for _, roleID := range roleIDs {
		isOwner, err := s.roleNames.IsOwnerRole(ctx, workspaceID, roleID)
		if err != nil {
			return fmt.Errorf("check owner role %s: %w", roleID, err)
		}
		if isOwner {
			return fmt.Errorf("%w: the Owner role is never given or taken", apperrs.ErrInvalid)
		}
		if err := s.requireHoldsRole(ctx, actorID, workspaceID, roleID); err != nil {
			return err
		}
	}
	return s.wsPerms.RequireRoleRules(ctx, actorID, workspaceID, roleIDs, taking)
}

// trimmedIDs is ids trimmed, without blanks or repeats, in their order.
func trimmedIDs(ids []string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// CancelInvite withdraws a pending invite before it ever resolves into a membership.
func (s *Service) CancelInvite(ctx context.Context, actorID, workspaceID, login string) error {
	workspaceID = strings.TrimSpace(workspaceID)
	login = strings.ToLower(strings.TrimSpace(login))
	if err := s.requireRemoveMembers(ctx, actorID, workspaceID); err != nil {
		return err
	}
	if err := s.invites.Delete(ctx, workspaceID, login); err != nil {
		return fmt.Errorf("cancel invite for %s in workspace %s: %w", login, workspaceID, err)
	}
	return nil
}

// ListWorkspaceMembers returns the roster enriched with login, plus pending invites.
func (s *Service) ListWorkspaceMembers(ctx context.Context, actorID, workspaceID string) (*MembersList, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	if err := s.requireManageWorkspaceMembers(ctx, actorID, workspaceID); err != nil {
		return nil, err
	}
	// The list names each member's role and the open invites: members:read, beside the write managing them always took.
	if err := s.requireWorkspacePermission(ctx, actorID, workspaceID, permissions.MembersRead); err != nil {
		return nil, err
	}
	members, err := s.members.ListByWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list members for workspace %s: %w", workspaceID, err)
	}
	views := make([]MemberView, 0, len(members))
	for _, m := range members {
		login, err := s.users.LoginForUserID(ctx, m.UserID)
		if err != nil {
			return nil, fmt.Errorf("resolve login for user %s: %w", m.UserID, err)
		}
		views = append(views, MemberView{UserID: m.UserID, Login: login, RoleID: m.RoleID})
	}
	invites, err := s.invites.ListByWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list invites for workspace %s: %w", workspaceID, err)
	}
	if invites == nil {
		// A nil slice marshals as JSON null, which the SPA .map()s over.
		invites = []*Invite{}
	}
	return &MembersList{Members: views, Invites: invites}, nil
}

// RemoveMember refuses to remove the workspace's Owner.
func (s *Service) RemoveMember(ctx context.Context, actorID, workspaceID, userID string) error {
	workspaceID = strings.TrimSpace(workspaceID)
	userID = strings.TrimSpace(userID)
	if err := s.requireRemoveMembers(ctx, actorID, workspaceID); err != nil {
		return err
	}
	isOwner, err := s.holdsOwnerRole(ctx, workspaceID, userID)
	if err != nil {
		return err
	}
	if isOwner {
		return fmt.Errorf("%w: the workspace Owner cannot be removed", apperrs.ErrInvalid)
	}
	if err := s.members.RemoveMember(ctx, workspaceID, userID, memberEvent(TopicWorkspaceMemberRemoved, actorID, workspaceID, userID)); err != nil {
		return fmt.Errorf("remove member %s from workspace %s: %w", userID, workspaceID, err)
	}
	return nil
}

// SetMemberRoles replaces the roles a member holds with roleIDs, none included (ADR 0148), through UpdateMemberRoles.
func (s *Service) SetMemberRoles(ctx context.Context, actorID, workspaceID, userID string, roleIDs ...string) error {
	workspaceID = strings.TrimSpace(workspaceID)
	userID = strings.TrimSpace(userID)
	if err := s.requireManageWorkspaceMembers(ctx, actorID, workspaceID); err != nil {
		return err
	}
	m, err := s.members.Member(ctx, workspaceID, userID)
	if err != nil {
		return fmt.Errorf("resolve membership of %s in workspace %s: %w", userID, workspaceID, err)
	}
	want := trimmedIDs(roleIDs)
	remove := slices.DeleteFunc(slices.Clone(m.RoleIDs), func(id string) bool { return slices.Contains(want, id) })
	return s.UpdateMemberRoles(ctx, actorID, workspaceID, userID, want, remove)
}

// UpdateMemberRoles gives a member the roles in add and takes away those in remove; it refuses the Owner role either
// way, a role holding more than the actor holds, and taking away one the actor couldn't have given (ADR 0148).
func (s *Service) UpdateMemberRoles(ctx context.Context, actorID, workspaceID, userID string, add, remove []string) error {
	workspaceID = strings.TrimSpace(workspaceID)
	userID = strings.TrimSpace(userID)
	if err := s.requireManageWorkspaceMembers(ctx, actorID, workspaceID); err != nil {
		return err
	}
	m, err := s.members.Member(ctx, workspaceID, userID)
	if err != nil {
		return fmt.Errorf("resolve membership of %s in workspace %s: %w", userID, workspaceID, err)
	}
	add = slices.DeleteFunc(trimmedIDs(add), func(id string) bool { return slices.Contains(m.RoleIDs, id) })
	remove = slices.DeleteFunc(trimmedIDs(remove), func(id string) bool { return !slices.Contains(m.RoleIDs, id) })
	if err := s.RequireGivable(ctx, actorID, workspaceID, add); err != nil {
		return err
	}
	if err := s.requireMovable(ctx, actorID, workspaceID, remove, true); err != nil {
		if errors.Is(err, apperrs.ErrForbidden) {
			return fmt.Errorf("you can't take away a role you couldn't give: %w", err)
		}
		return err
	}
	if len(add)+len(remove) == 0 {
		return nil
	}
	evt, err := s.memberUpdated(ctx, actorID, workspaceID, userID, add)
	if err != nil {
		return err
	}
	if err := s.members.ChangeRoles(ctx, workspaceID, userID, add, remove, evt); err != nil {
		return fmt.Errorf("change roles of %s in workspace %s: %w", userID, workspaceID, err)
	}
	return nil
}

// LeavesWithoutOwner is the live workspaces userID is the one active Owner of, for whoever may disable or remove
// accounts, or move a sign-in, which disables the account it leaves.
// It names those actorID is in, every one for a holder of accounts:read, and counts the rest.
func (s *Service) LeavesWithoutOwner(ctx context.Context, actorID, userID string) (*WithoutOwner, error) {
	holds := func(action permissions.Action) (bool, error) {
		ok, err := s.perm.HoldsAnywhere(ctx, actorID, action)
		if err != nil {
			return false, fmt.Errorf("check %s: %w", action, err)
		}
		return ok, nil
	}
	shutsOut := false
	for _, action := range []permissions.Action{permissions.AccountsWrite, permissions.AccountsDelete, permissions.SignInsMove} {
		held, err := holds(action)
		if err != nil {
			return nil, err
		}
		shutsOut = shutsOut || held
	}
	if !shutsOut {
		return nil, fmt.Errorf("%w: accounts:write, accounts:delete or sign_ins:move required", apperrs.ErrForbidden)
	}
	everyone, err := holds(permissions.AccountsRead)
	if err != nil {
		return nil, err
	}
	owned, err := s.members.OnlyOwnerOf(ctx, userID, actorID)
	if err != nil {
		return nil, err
	}
	left := &WithoutOwner{Workspaces: []NamedWorkspace{}}
	for _, w := range owned {
		if !everyone && !w.ActorIn {
			left.Others++
			continue
		}
		left.Workspaces = append(left.Workspaces, w.NamedWorkspace)
	}
	return left, nil
}

// ListTeam is every account with its access for a holder of accounts:read; anyone else holding members:write
// somewhere sees only the workspaces they manage and the people in them.
func (s *Service) ListTeam(ctx context.Context, actorID string) (*Team, error) {
	everyone, err := s.perm.HoldsAnywhere(ctx, actorID, permissions.AccountsRead)
	if err != nil {
		return nil, fmt.Errorf("check %s: %w", permissions.AccountsRead, err)
	}
	manageAccounts, err := s.perm.HoldsAnywhere(ctx, actorID, permissions.AccountsWrite)
	if err != nil {
		return nil, fmt.Errorf("check %s: %w", permissions.AccountsWrite, err)
	}
	workspaces, err := s.repo.ListWithRoles(ctx)
	if err != nil {
		return nil, fmt.Errorf("list workspaces: %w", err)
	}
	visible, err := s.visibleWorkspaces(ctx, actorID, workspaces, everyone)
	if err != nil {
		return nil, err
	}
	if len(visible) == 0 && !everyone {
		return nil, fmt.Errorf("%w: accounts:read or members:write in a workspace required", apperrs.ErrForbidden)
	}
	accounts, err := s.accounts.ListAccounts(ctx)
	if err != nil {
		return nil, fmt.Errorf("list accounts: %w", err)
	}
	memberships, err := s.members.ListAllMemberships(ctx)
	if err != nil {
		return nil, fmt.Errorf("list memberships: %w", err)
	}
	online, seen, err := s.accounts.Presence(ctx)
	if err != nil {
		return nil, fmt.Errorf("read presence: %w", err)
	}
	people := teamPeople(accounts, memberships, visible, everyone)
	for _, p := range people {
		p.Online = online[p.ID]
		if at, ok := seen[p.ID]; ok {
			p.LastSeenAt = &at
		}
	}
	if err := s.addProgress(ctx, people); err != nil {
		return nil, err
	}
	slices.SortStableFunc(people, byPresence)
	return &Team{People: people, Workspaces: visible, CanManageAccounts: manageAccounts}, nil
}

// visibleWorkspaces is workspaces as actorID may see them, every one when everyone, each marked with whether they manage
// its members. Reading every account is not managing a workspace (ADR 0024): each one they are in answers for itself.
func (s *Service) visibleWorkspaces(ctx context.Context, actorID string, workspaces []*TeamWorkspace, everyone bool) ([]*TeamWorkspace, error) {
	mine, err := s.perm.WorkspacesOf(ctx, actorID)
	if err != nil {
		return nil, err
	}
	visible := make([]*TeamWorkspace, 0, len(workspaces))
	for _, w := range workspaces {
		w.CanManageMembers = slices.Contains(mine, w.ID) && s.requireManageWorkspaceMembers(ctx, actorID, w.ID) == nil
		if everyone || w.CanManageMembers {
			visible = append(visible, w)
		}
	}
	return visible, nil
}

// addProgress gives each person their Welcome wizard progress and how they joined, read once for the whole list.
func (s *Service) addProgress(ctx context.Context, people []*TeamPerson) error {
	if s.progress == nil || len(people) == 0 {
		return nil
	}
	userIDs := make([]string, 0, len(people))
	for _, p := range people {
		userIDs = append(userIDs, p.ID)
	}
	welcome, err := s.progress.WelcomeOf(ctx, userIDs)
	if err != nil {
		return fmt.Errorf("read welcome progress: %w", err)
	}
	joins, err := s.progress.Joins(ctx)
	if err != nil {
		return fmt.Errorf("read who joined by invitation: %w", err)
	}
	for _, p := range people {
		p.Welcome, p.Joined = welcome[p.ID], joins[p.ID]
	}
	return nil
}

// byPresence puts whoever is online first, then the most recently seen; online people keep login order, as their last-seen keeps moving.
func byPresence(a, b *TeamPerson) int {
	if a.Online != b.Online {
		if a.Online {
			return -1
		}
		return 1
	}
	if a.Online {
		return 0
	}
	return lastSeen(b).Compare(lastSeen(a))
}

func lastSeen(p *TeamPerson) time.Time {
	if p.LastSeenAt == nil {
		return time.Time{}
	}
	return *p.LastSeenAt
}

// teamPeople keeps only the visible workspaces' memberships; unless everyone is shown, a person with none of them is left out.
func teamPeople(accounts []*TeamAccount, memberships []*TeamMembership, visible []*TeamWorkspace, everyone bool) []*TeamPerson {
	shown := make(map[string]bool, len(visible))
	for _, w := range visible {
		shown[w.ID] = true
	}
	byUser := make(map[string][]*TeamMembership, len(accounts))
	for _, m := range memberships {
		if shown[m.WorkspaceID] {
			byUser[m.UserID] = append(byUser[m.UserID], m)
		}
	}
	people := make([]*TeamPerson, 0, len(accounts))
	for _, a := range accounts {
		held := byUser[a.ID]
		if held == nil && !everyone {
			continue
		}
		person := &TeamPerson{TeamAccount: *a, Workspaces: held}
		person.AvatarURL = effectiveAvatarURL(a)
		people = append(people, person)
	}
	return people
}

// AddMember puts an existing account into workspaceID with one or more non-Owner roles; requires members:write there.
func (s *Service) AddMember(ctx context.Context, actorID, workspaceID, userID string, roleIDs ...string) error {
	workspaceID = strings.TrimSpace(workspaceID)
	userID = strings.TrimSpace(userID)
	roleIDs = trimmedIDs(roleIDs)
	if userID == "" {
		return fmt.Errorf("%w: user id is required", apperrs.ErrInvalid)
	}
	if len(roleIDs) == 0 {
		return fmt.Errorf("%w: role id is required", apperrs.ErrInvalid)
	}
	if err := s.requireManageWorkspaceMembers(ctx, actorID, workspaceID); err != nil {
		return err
	}
	if err := s.RequireGivable(ctx, actorID, workspaceID, roleIDs); err != nil {
		return err
	}
	account, err := s.accounts.Account(ctx, userID)
	if err != nil {
		return fmt.Errorf("get account %s: %w", userID, err)
	}
	if account.Status == AccountStatusRemoved {
		return fmt.Errorf("%w: %s's account is removed; restore it before adding them to a workspace", apperrs.ErrInvalid, account.Login)
	}
	_, err = s.members.RoleIDFor(ctx, workspaceID, userID)
	if err == nil {
		return fmt.Errorf("%w: %s is already a member of this workspace; change their roles instead", apperrs.ErrConflict, account.Login)
	}
	if !errors.Is(err, apperrs.ErrNotFound) {
		return fmt.Errorf("check membership of %s in workspace %s: %w", userID, workspaceID, err)
	}
	if err := s.join(ctx, actorID, userID, workspaceID, roleIDs...); err != nil {
		return fmt.Errorf("add member %s to workspace %s: %w", userID, workspaceID, err)
	}
	return nil
}

// join stores the membership with the event every open page, and whoever a role puts on call, learns it from.
func (s *Service) join(ctx context.Context, actorID, userID, workspaceID string, roleIDs ...string) error {
	member := &Member{UserID: userID, WorkspaceID: workspaceID, RoleID: roleIDs[0], RoleIDs: roleIDs, CreatedAt: s.now().UTC()}
	return s.members.AddMember(ctx, member, eventbus.OutboxEvent{ID: ids.New(), Topic: TopicWorkspaceMemberAdded, Payload: MemberEvent{
		UserID: userID, WorkspaceID: workspaceID, ActorID: actorID, RoleIDsAdded: roleIDs,
	}})
}

// holdsOwnerRole reads userID's membership of workspaceID and whether the Owner role is among their roles.
func (s *Service) holdsOwnerRole(ctx context.Context, workspaceID, userID string) (bool, error) {
	m, err := s.members.Member(ctx, workspaceID, userID)
	if err != nil {
		return false, fmt.Errorf("resolve membership of %s in workspace %s: %w", userID, workspaceID, err)
	}
	return s.ownerRoleAmong(ctx, workspaceID, m.RoleIDs)
}

// ownerRoleAmong reports whether one of roleIDs is workspaceID's Owner role.
func (s *Service) ownerRoleAmong(ctx context.Context, workspaceID string, roleIDs []string) (bool, error) {
	for _, roleID := range roleIDs {
		owner, err := s.roleNames.IsOwnerRole(ctx, workspaceID, roleID)
		if err != nil {
			return false, fmt.Errorf("check owner role %s: %w", roleID, err)
		}
		if owner {
			return true, nil
		}
	}
	return false, nil
}

func memberEvent(topic, actorID, workspaceID, userID string) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: topic, Payload: MemberEvent{UserID: userID, WorkspaceID: workspaceID, ActorID: actorID}}
}

// memberUpdated names the workspace's projects, since a role change can open or close any of them, and the roles given.
func (s *Service) memberUpdated(ctx context.Context, actorID, workspaceID, userID string, given []string) (eventbus.OutboxEvent, error) {
	e := MemberEvent{UserID: userID, WorkspaceID: workspaceID, ActorID: actorID, RoleIDsAdded: given}
	if s.projects != nil {
		projectIDs, err := s.projects.WorkspaceProjects(ctx, workspaceID)
		if err != nil {
			return eventbus.OutboxEvent{}, fmt.Errorf("list projects of workspace %s: %w", workspaceID, err)
		}
		e.ProjectIDs = projectIDs
	}
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicWorkspaceMemberUpdated, Payload: e}, nil
}

// RoleHolderEvents returns a workspace.member.updated for each member of workspaceID holding roleID, for a change to
// the role that takes it from them.
func (s *Service) RoleHolderEvents(ctx context.Context, workspaceID, roleID, actorID string) ([]eventbus.OutboxEvent, error) {
	members, err := s.members.ListByWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list members of workspace %s: %w", workspaceID, err)
	}
	var events []eventbus.OutboxEvent
	for _, m := range members {
		if !slices.Contains(m.Held(), roleID) {
			continue
		}
		if len(events) > 0 {
			payload := events[0].Payload.(MemberEvent)
			payload.UserID = m.UserID
			events = append(events, eventbus.OutboxEvent{ID: ids.New(), Topic: TopicWorkspaceMemberUpdated, Payload: payload})
			continue
		}
		e, err := s.memberUpdated(ctx, actorID, workspaceID, m.UserID, nil)
		if err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	return events, nil
}

// stillInvites is what InviteMember asks of whoever sent inv, asked as they are now: they may have left, or the role may
// hold more since.
func (s *Service) stillInvites(ctx context.Context, inv *Invite) error {
	if err := s.requireManageWorkspaceMembers(ctx, inv.InvitedBy, inv.WorkspaceID); err != nil {
		return err
	}
	return s.RequireGivable(ctx, inv.InvitedBy, inv.WorkspaceID, []string{inv.RoleID})
}

// ResolvePendingInvites binds pending invites to userID so the caller's next request sees the membership. One its sender
// could no longer send stays pending, as their invitation link would, and works again if they hold it again.
func (s *Service) ResolvePendingInvites(ctx context.Context, login, userID string) error {
	login = strings.ToLower(strings.TrimSpace(login))
	pending, err := s.invites.ListByLogin(ctx, login)
	if err != nil {
		return fmt.Errorf("list pending invites for %s: %w", login, err)
	}
	for _, inv := range pending {
		err := s.stillInvites(ctx, inv)
		if errors.Is(err, apperrs.ErrForbidden) {
			logging.FromCtx(ctx).Info("invite not used: whoever sent it could no longer send it", "workspace_id", inv.WorkspaceID, "role_id", inv.RoleID)
			continue
		}
		if err != nil {
			return fmt.Errorf("check invite for %s to workspace %s: %w", login, inv.WorkspaceID, err)
		}
		if err := s.join(ctx, inv.InvitedBy, userID, inv.WorkspaceID, inv.RoleID); err != nil {
			return fmt.Errorf("resolve invite for %s to workspace %s: %w", login, inv.WorkspaceID, err)
		}
		if err := s.invites.Delete(ctx, inv.WorkspaceID, login); err != nil {
			return fmt.Errorf("delete resolved invite for %s in workspace %s: %w", login, inv.WorkspaceID, err)
		}
	}
	return nil
}

// Get returns a workspace by id.
func (s *Service) Get(ctx context.Context, id string) (*Workspace, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: workspace id is required", apperrs.ErrInvalid)
	}
	w, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get workspace %s: %w", id, err)
	}
	return w, s.withChips(ctx, w)
}

// ListForUser returns the workspaces userID is a member of.
func (s *Service) ListForUser(ctx context.Context, userID string) ([]*Workspace, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, fmt.Errorf("%w: user id is required", apperrs.ErrInvalid)
	}
	ws, err := s.repo.ListForUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list workspaces for user %s: %w", userID, err)
	}
	ws = heldToViewedWorkspace(ctx, ws)
	return ws, s.withChips(ctx, ws...)
}
