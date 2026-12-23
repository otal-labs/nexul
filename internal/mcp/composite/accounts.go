package composite

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/ee/sso"
	"github.com/otal-labs/nexul/internal/auth"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/workspace"
)

// AccountStatusSetter is the slice of the auth use-cases the account tools call.
type AccountStatusSetter interface {
	UpdateAccountStatus(ctx context.Context, actorID, targetID string, status auth.AccountStatus) error
	RemoveAccount(ctx context.Context, actorID, targetID string) error
	AccessReviewSignOffs(ctx context.Context, actorID string, w paging.Window) ([]auth.AccessReviewSignOff, int, error)
	AccessReviewReminderOn(ctx context.Context, actorID string) (bool, error)
}

// Team is the slice of the tenancy use-cases the account tools read and change workspace access through.
type Team interface {
	ListTeam(ctx context.Context, actorID string) (*tenancy.Team, error)
	LeavesWithoutOwner(ctx context.Context, actorID, userID string) (*tenancy.WithoutOwner, error)
	MemberRoleID(ctx context.Context, workspaceID, userID string) (string, error)
	AddMember(ctx context.Context, actorID, workspaceID, userID string, roleIDs ...string) error
	UpdateMemberRoles(ctx context.Context, actorID, workspaceID, userID string, add, remove []string) error
	RemoveMember(ctx context.Context, actorID, workspaceID, userID string) error
}

// SignInReader lists who still signs in through the other protocol; moving a sign-in is a person's act, not a tool's.
type SignInReader interface {
	PageOldSignIns(ctx context.Context, w paging.Window) ([]sso.OldSignIn, int, error)
}

// AccountDestinations is the notification use-case that says which destinations stop with an account.
type AccountDestinations interface {
	StoppingWith(ctx context.Context, userID string) (*workspace.StoppingDestinations, error)
}

// AccountTools are the account tools that carry workspace access, which the tenancy domain owns.
func AccountTools(a AccountStatusSetter, t Team, m SignInReader, d AccountDestinations) []mcptool.Tool {
	return []mcptool.Tool{accountListTool(a, t, m), accountUpdateTool(a, t, d), accountDeleteTool(a, t, d)}
}

// accountResult is one person on the Team: the account with the providers it signs in through but none of their identities, plus its workspace access.
type accountResult struct {
	ID          string             `json:"id"`
	Login       string             `json:"login"`
	Name        string             `json:"name"`
	DisplayName string             `json:"display_name,omitempty"`
	AvatarURL   string             `json:"avatar_url,omitempty"`
	Status      string             `json:"status"`
	CreatedAt   time.Time          `json:"created_at"`
	Online      bool               `json:"online"`
	LastSeenAt  *time.Time         `json:"last_seen_at"`
	Providers   []string           `json:"providers"`
	Workspaces  []membershipResult `json:"workspaces"`
	Welcome     any                `json:"welcome,omitempty"`
	Joined      *tenancy.Joined    `json:"joined,omitempty"`
}

type membershipResult struct {
	WorkspaceID      string              `json:"workspace_id"`
	WorkspaceName    string              `json:"workspace_name"`
	Roles            []*tenancy.TeamRole `json:"roles"`
	IsOwner          bool                `json:"is_owner"`
	CanManageMembers bool                `json:"can_manage_members"`
}

type accountListIn struct {
	OldSignIn bool `json:"old_sign_in,omitempty" jsonschema:"True lists instead the accounts still on the other single sign-on protocol, with email, match (their duplicate) and expected_sign_in."`
	SignOffs  bool `json:"sign_offs,omitempty" jsonschema:"True lists the access review sign-offs instead, for the instance Owner."`
	mcptool.PageArgs
}

// oldSignInResult is one person still on the other single sign-on protocol, as account_list's old_sign_in lists them.
type oldSignInResult struct {
	ID             string           `json:"id"`
	Login          string           `json:"login"`
	Name           string           `json:"name"`
	Email          string           `json:"email"`
	Match          *sso.MoveAccount `json:"match"`
	ExpectedSignIn string           `json:"expected_sign_in"`
}

type accountWorkspaceIn struct {
	WorkspaceID string   `json:"workspace_id" jsonschema:"The workspace id, from workspace_list."`
	AddRoles    []string `json:"add_roles,omitempty" jsonschema:"Role ids to give the account there, never the Owner role; workspace_list with the workspace's id lists them. At least one when the account is not a member yet."`
	RemoveRoles []string `json:"remove_roles,omitempty" jsonschema:"Role ids to take away there, never the Owner role; taking away every role leaves a member who sees no project."`
}

type accountUpdateIn struct {
	ID                 string               `json:"id" jsonschema:"The account's id, from account_list."`
	Status             auth.AccountStatus   `json:"status,omitempty" jsonschema:"active or disabled."`
	Workspaces         []accountWorkspaceIn `json:"workspaces,omitempty" jsonschema:"Roles to change per workspace."`
	RemoveWorkspaceIDs []string             `json:"remove_workspace_ids,omitempty" jsonschema:"Workspaces to take the account out of; its account and authored content stay."`
	SSOFrom            string               `json:"sso_from,omitempty" jsonschema:"Refused: a person moves a sign-in in the web app."`
	ExpectSignIn       *string              `json:"expect_sign_in,omitempty" jsonschema:"Refused, as sso_from is."`
}

type accountUpdateResult struct {
	Applied []string       `json:"applied"`
	Account *accountResult `json:"account,omitempty"`
	ownersLeft
	destinationsOff
}

// destinationsOff is the notification destinations the change stopped, or that they could not be read.
type destinationsOff struct {
	DestinationsOff          *workspace.StoppingDestinations `json:"destinations_off,omitempty"`
	DestinationsOffUnchecked bool                            `json:"destinations_off_unchecked,omitempty"`
}

// ownersLeft is the workspaces the change left without an active Owner, or that they could not be read.
type ownersLeft struct {
	WithoutOwner          *tenancy.WithoutOwner `json:"without_owner,omitempty"`
	WithoutOwnerUnchecked bool                  `json:"without_owner_unchecked,omitempty"`
}

type accountDeleteIn struct {
	ID string `json:"id" jsonschema:"The account's id, from account_list."`
}

type accountDeleteResult struct {
	mcptool.Deleted
	ownersLeft
	destinationsOff
}

func accountListTool(a AccountStatusSetter, t Team, m SignInReader) mcptool.Tool {
	return mcptool.New("account_list", "List accounts",
		"Lists the Team: accounts with their status (active, disabled, or removed), whether they are online now, "+
			"when they were last seen, providers (the sign-in accounts linked), and their access per workspace: roles, "+
			"is_owner, and can_manage_members, whether you may change their roles there; "+
			"welcome is their Welcome wizard progress and joined the first invitation they accepted. "+
			"Which projects someone is in is set on each project, through permission_overwrite_list and permission_overwrite_update. "+
			"With accounts:read in any workspace you see every account, otherwise only the people in workspaces where you hold members:write. "+
			"account_get reads your own account, account_update changes one, and account_delete removes it.",
		mcptool.Hints{ReadOnly: true, Local: true},
		func(ctx context.Context, in accountListIn) (any, error) {
			if in.OldSignIn {
				return listOldSignIns(ctx, m, in.PageArgs)
			}
			if in.SignOffs {
				return listSignOffs(ctx, a, in.PageArgs)
			}
			team, err := t.ListTeam(ctx, accountActor(ctx))
			if err != nil {
				return nil, err
			}
			out := make([]accountResult, 0, len(team.People))
			for _, p := range team.People {
				out = append(out, toAccountResult(p, manageable(team)))
			}
			return mcptool.Paginate(out, in.PageArgs), nil
		}).With(mcptool.Only("old_sign_in"), mcptool.Only("sign_offs"))
}

func accountUpdateTool(a AccountStatusSetter, t Team, d AccountDestinations) mcptool.Tool {
	return mcptool.New("account_update", "Update account",
		"Changes an account's status and the roles it holds in each workspace. status disabled blocks sign-in, disconnects "+
			"their computers, ends their yes to goal pieces and switches off notification destinations they set up, keeping "+
			"memberships and credentials; active reactivates it, or restores a removed one without "+
			"the access account_delete took away. A workspaces entry adds the "+
			"account to a workspace it is not in with add_roles, or gives it add_roles and takes away remove_roles where "+
			"it is a member; remove_workspace_ids takes it out of one. You may "+
			"give or take away only a role whose permissions you hold there yourself, and the Owner role is never "+
			"given or taken. Someone left with no role stays a member and sees no project; projects are given "+
			"with permission_overwrite_update. Changes apply in order and stop at the "+
			"first failure, naming the field and those applied. "+
			"Returns applied, the account, without_owner (workspaces left with no active Owner) and destinations_off.",
		mcptool.Hints{Idempotent: true, Local: true},
		func(ctx context.Context, in accountUpdateIn) (any, error) {
			if in.Status == "" && len(in.Workspaces) == 0 && len(in.RemoveWorkspaceIDs) == 0 && in.SSOFrom == "" && in.ExpectSignIn == nil {
				return nil, fmt.Errorf("%w: send status, workspaces, remove_workspace_ids, sso_from, or expect_sign_in", apperrs.ErrInvalid)
			}
			actor := accountActor(ctx)
			var shutOut []string
			if in.Status == auth.AccountDisabled {
				shutOut = append(shutOut, in.ID)
			}
			left, off := leavesWithoutOwner(ctx, t, actor, shutOut...), stopsDestinations(ctx, d, shutOut...)
			applied, err := runSteps(ctx, accountUpdateSteps(a, t, actor, in))
			if err != nil {
				return nil, err
			}
			return accountUpdateResult{Applied: applied, Account: readAccount(ctx, t, actor, in.ID), ownersLeft: left, destinationsOff: off}, nil
		})
}

func accountDeleteTool(a AccountStatusSetter, t Team, d AccountDestinations) mcptool.Tool {
	return mcptool.New("account_delete", "Remove account",
		"Removes an account: it can't sign in, its credentials and workspace memberships are deleted, "+
			"and its computers are disconnected, while what it wrote stays. It stays listed as "+
			"removed; account_update with status active restores it, without the deleted access. Needs accounts:delete "+
			"in any workspace; the last active Owner cannot be removed. Returns without_owner and destinations_off.",
		mcptool.Hints{Idempotent: true, Local: true},
		func(ctx context.Context, in accountDeleteIn) (any, error) {
			actor := accountActor(ctx)
			left, off := leavesWithoutOwner(ctx, t, actor, in.ID), stopsDestinations(ctx, d, in.ID)
			if err := a.RemoveAccount(ctx, actor, in.ID); err != nil {
				return nil, err
			}
			return accountDeleteResult{Deleted: mcptool.Gone(in.ID), ownersLeft: left, destinationsOff: off}, nil
		})
}

// leavesWithoutOwner is read before the change takes the ownership; a failed read never stops shutting an account out.
func leavesWithoutOwner(ctx context.Context, t Team, actor string, accountIDs ...string) ownersLeft {
	var out ownersLeft
	all := tenancy.WithoutOwner{Workspaces: []tenancy.NamedWorkspace{}}
	for _, id := range accountIDs {
		left, err := t.LeavesWithoutOwner(ctx, actor, id)
		if err != nil {
			out.WithoutOwnerUnchecked = true
			continue
		}
		all.Workspaces, all.Others = append(all.Workspaces, left.Workspaces...), all.Others+left.Others
	}
	if len(all.Workspaces)+all.Others > 0 {
		out.WithoutOwner = &all
	}
	return out
}

// stopsDestinations is read before the change switches them off; a failed read never stops shutting an account out.
func stopsDestinations(ctx context.Context, d AccountDestinations, accountIDs ...string) destinationsOff {
	var out destinationsOff
	all := workspace.StoppingDestinations{Destinations: []workspace.OwnedDestination{}}
	for _, id := range accountIDs {
		off, err := d.StoppingWith(ctx, id)
		if err != nil {
			out.DestinationsOffUnchecked = true
			continue
		}
		all.Destinations, all.Others = append(all.Destinations, off.Destinations...), all.Others+off.Others
	}
	if len(all.Destinations)+all.Others > 0 {
		out.DestinationsOff = &all
	}
	return out
}

func accountUpdateSteps(a AccountStatusSetter, t Team, actor string, in accountUpdateIn) []step {
	var steps []step
	if in.SSOFrom != "" {
		steps = append(steps, step{field: "sso_from", run: notOverMCP(sso.ErrMoveOnOwnDevice)})
	}
	if in.ExpectSignIn != nil {
		steps = append(steps, step{field: "expect_sign_in", run: notOverMCP(sso.ErrExpectOnOwnDevice)})
	}
	if in.Status != "" {
		steps = append(steps, step{field: "status", run: func(ctx context.Context) error {
			return a.UpdateAccountStatus(ctx, actor, in.ID, in.Status)
		}})
	}
	for _, w := range in.Workspaces {
		steps = append(steps, workspaceSteps(t, actor, in.ID, w)...)
	}
	for _, id := range in.RemoveWorkspaceIDs {
		steps = append(steps, step{field: "remove_workspace_ids[" + id + "]", run: func(ctx context.Context) error {
			return t.RemoveMember(ctx, actor, id, in.ID)
		}})
	}
	return steps
}

// signOffPage is the access review sign-offs with whether Owners are reminded each month.
type signOffPage struct {
	mcptool.Page[auth.AccessReviewSignOff]
	ReminderOn bool `json:"reminder_on"`
}

func listSignOffs(ctx context.Context, a AccountStatusSetter, page mcptool.PageArgs) (any, error) {
	w := page.Window()
	signOffs, total, err := a.AccessReviewSignOffs(ctx, accountActor(ctx), w)
	if err != nil {
		return nil, err
	}
	on, err := a.AccessReviewReminderOn(ctx, accountActor(ctx))
	if err != nil {
		return nil, err
	}
	return signOffPage{Page: mcptool.PageOf(signOffs, total, w), ReminderOn: on}, nil
}

func listOldSignIns(ctx context.Context, m SignInReader, page mcptool.PageArgs) (any, error) {
	w := page.Window()
	people, total, err := m.PageOldSignIns(ctx, w)
	if err != nil {
		return nil, err
	}
	out := make([]oldSignInResult, 0, len(people))
	for _, p := range people {
		out = append(out, oldSignInResult{ID: p.ID, Login: p.Login, Name: p.Name, Email: p.Email, Match: p.Match, ExpectedSignIn: p.ExpectedEmail})
	}
	return mcptool.PageOf(out, total, w), nil
}

// workspaceSteps sets one workspace entry's membership and roles.
func workspaceSteps(t Team, actor, userID string, w accountWorkspaceIn) []step {
	field := "workspaces[" + w.WorkspaceID + "]"
	return []step{{field: field, hint: "workspace_list with the workspace's id lists its roles", run: func(ctx context.Context) error {
		return setWorkspaceRoles(ctx, t, actor, userID, w)
	}}}
}

// setWorkspaceRoles adds the account where it is not a member yet, else gives and takes away the roles named.
func setWorkspaceRoles(ctx context.Context, t Team, actor, userID string, w accountWorkspaceIn) error {
	_, err := t.MemberRoleID(ctx, w.WorkspaceID, userID)
	member := err == nil
	if !member && !errors.Is(err, apperrs.ErrNotFound) {
		return err
	}
	if member {
		return t.UpdateMemberRoles(ctx, actor, w.WorkspaceID, userID, w.AddRoles, w.RemoveRoles)
	}
	if len(w.RemoveRoles) > 0 {
		return fmt.Errorf("%w: the account is not a member of workspace %s, so it holds no role to take away", apperrs.ErrInvalid, w.WorkspaceID)
	}
	return t.AddMember(ctx, actor, w.WorkspaceID, userID, w.AddRoles...)
}

// readAccount is nil when the account falls outside the caller's view of the Team.
func readAccount(ctx context.Context, t Team, actor, id string) *accountResult {
	team, err := t.ListTeam(ctx, actor)
	if err != nil {
		return nil
	}
	for _, p := range team.People {
		if p.ID == id {
			r := toAccountResult(p, manageable(team))
			return &r
		}
	}
	return nil
}

func manageable(team *tenancy.Team) map[string]bool {
	out := make(map[string]bool, len(team.Workspaces))
	for _, w := range team.Workspaces {
		out[w.ID] = w.CanManageMembers
	}
	return out
}

func toAccountResult(p *tenancy.TeamPerson, canManage map[string]bool) accountResult {
	r := accountResult{
		ID: p.ID, Login: p.Login, Name: p.Name, DisplayName: p.DisplayName, AvatarURL: p.AvatarURL,
		Status: p.Status, CreatedAt: p.CreatedAt,
		Online: p.Online, LastSeenAt: p.LastSeenAt, Providers: p.Providers,
		Workspaces: make([]membershipResult, 0, len(p.Workspaces)), Welcome: p.Welcome, Joined: p.Joined,
	}
	for _, m := range p.Workspaces {
		r.Workspaces = append(r.Workspaces, membershipResult{
			WorkspaceID: m.WorkspaceID, WorkspaceName: m.WorkspaceName, Roles: m.Roles,
			IsOwner: m.IsOwner, CanManageMembers: canManage[m.WorkspaceID],
		})
	}
	return r
}

func accountActor(ctx context.Context) string {
	if a, ok := identity.ActorFromCtx(ctx); ok {
		return a.ID
	}
	return ""
}
