package composite

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/exports"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/toolrules"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/workspace"
)

// WorkspaceService is the slice of the tenancy use-cases workspace_list and workspace_update call.
type WorkspaceService interface {
	ListForUser(ctx context.Context, userID string) ([]*tenancy.Workspace, error)
	MemberRoles(ctx context.Context, workspaceID, userID string) ([]*tenancy.TeamRole, error)
	RolesEverywhere(ctx context.Context, userID string) (map[string][]*tenancy.TeamRole, error)
	ListPeople(ctx context.Context, actorID, workspaceID string) ([]tenancy.Person, error)
	Rename(ctx context.Context, userID, id string, name, slug *string) (*tenancy.Workspace, error)
	Archive(ctx context.Context, actorID, id string) (*tenancy.Workspace, error)
	Restore(ctx context.Context, actorID, id string) (*tenancy.Workspace, error)
	ListArchived(ctx context.Context, actorID string) ([]*tenancy.Workspace, error)
}

// GitHubAccounts is the slice of the repository use-cases that detaches an installation's account from a workspace;
// attaching a repository is what links one (ADR 0147).
type GitHubAccounts interface {
	UnassignInstallation(ctx context.Context, account, workspaceID string) error
}

// AccessSetup is the slice of the access use-cases that saves a workspace's Access page, here only to finish its
// one-time setup.
type AccessSetup interface {
	SaveGrid(ctx context.Context, actorID, workspaceID string, in access.GridSave) error
}

// Destinations is the slice of the notification use-cases that changes a workspace's notification destinations.
type Destinations interface {
	DeleteDestination(ctx context.Context, id string) error
	TestDestination(ctx context.Context, id string) (*workspace.Delivery, error)
}

// Exports is the slice of the export use-cases workspace_update starts and reads.
type Exports interface {
	Start(ctx context.Context, projectID string) (*exports.Export, error)
	Get(ctx context.Context, id string) (*exports.Export, error)
}

// RunCaps is the slice of the plays runner holding a workspace's caps on automatic runs (ADR 0242) and its rules for agents
// (ADR 0510).
type RunCaps interface {
	GetRunCaps(ctx context.Context, workspaceID string) (plays.RunCaps, error)
	SetRunCaps(ctx context.Context, workspaceID string, patch plays.RunCapsPatch) (plays.RunCaps, error)
	ListRunRules(ctx context.Context, workspaceID string) ([]plays.RunRule, error)
	TryRunRules(ctx context.Context, try plays.RuleTry) (plays.RuleTried, error)
	AddRunRule(ctx context.Context, workspaceID, projectID string, rule toolrules.Rule) (plays.RunRule, error)
}

// RoleReader is the slice of the roles use-cases workspace_list reads.
type RoleReader interface {
	ListForMember(ctx context.Context, workspaceID, actorUserID string) ([]*roles.Role, error)
}

type workspaceListIn struct {
	ID         string `json:"id,omitempty" jsonschema:"Only this workspace, with its people, roles, and the permission catalog."`
	Archived   bool   `json:"archived,omitempty" jsonschema:"true lists the archived workspaces instead of yours, each with archived_at, for the instance Owner who restores them with workspace_update."`
	TryCommand string `json:"try_command,omitempty" jsonschema:"With id: refused_by names the agent rule that would stop this command."`
	mcptool.PageArgs
}

// workspaceResult carries roles and the catalog only when one workspace is asked for by id.
type workspaceResult struct {
	ID                string              `json:"id"`
	Name              string              `json:"name"`
	Slug              string              `json:"slug"`
	YourRoles         []*tenancy.TeamRole `json:"your_roles"`
	People            []tenancy.Person    `json:"people,omitempty"`
	Roles             []roles.RoleResult  `json:"roles,omitempty"`
	PermissionCatalog []permissions.Info  `json:"permission_catalog,omitempty"`
	// AccessSetupFinished is false until an Owner finishes the one-time access setup.
	AccessSetupFinished bool       `json:"access_setup_finished"`
	ArchivedAt          *time.Time `json:"archived_at,omitempty"`
	// AutoRunCaps comes with one workspace, to a caller with autoplays:read.
	AutoRunCaps *plays.RunCaps `json:"auto_run_caps,omitempty"`
	// AgentRules comes with one workspace, to a caller with plays:read.
	AgentRules []plays.RunRule `json:"agent_rules,omitempty"`
	// RefusedBy answers try_command: the rule that would stop it, null when none would.
	RefusedBy *toolrules.Rule `json:"refused_by,omitempty"`
	// RefusedOnlyIfThere is that it takes a file of the name the command gives.
	RefusedOnlyIfThere bool `json:"refused_only_if_there,omitempty"`
}

type workspaceUpdateIn struct {
	ID                   string              `json:"id" jsonschema:"The workspace to change, from workspace_list."`
	Name                 *string             `json:"name,omitempty" jsonschema:"The new name."`
	Slug                 *string             `json:"slug,omitempty" jsonschema:"The new name in web links: lowercase letters and digits joined by single dashes, at most 48 characters, not taken and not a path such as settings."`
	RemoveGitHubAccounts []string            `json:"remove_github_accounts,omitempty" jsonschema:"GitHub logins, such as acme, to detach: background work stops reading their repositories until project_update attaches one again."`
	Archived             *bool               `json:"archived,omitempty" jsonschema:"true archives the workspace: it leaves every list and search until the instance Owner restores it with false. The instance's own can't be archived."`
	ExportProjectID      string              `json:"export_project_id,omitempty" jsonschema:"Alone: starts a zip of this project's tickets, comments, docs and files as you read them; workspaces:export, the Owner's."`
	ExportID             string              `json:"export_id,omitempty" jsonschema:"Alone: returns that export; once completed, its download_url, which opens in the web app, for 24 hours."`
	FinishAccessSetup    bool                `json:"finish_access_setup,omitempty" jsonschema:"true ends the workspace's one-time access setup, after an upgrade wiped who is in each project: the Owners' Set up access prompt goes and members waiting on their projects stop waiting. List roles and people on projects first with permission_overwrite_update (projects:open allow); a project left listing nobody is seen only by Owners."`
	AutoRunCaps          *capsIn             `json:"auto_run_caps,omitempty" jsonschema:"Caps on automatic runs, 0 for none."`
	AddAgentRule         *agentRuleIn        `json:"add_agent_rule,omitempty" jsonschema:"Refuses Nexul's runs a command or path; a person removes one."`
	AddDestination       *refusedDestination `json:"add_destination,omitempty" jsonschema:"Refused: a person adds one in the web app."`
	UpdateDestination    *destinationChange  `json:"update_destination,omitempty" jsonschema:"Refused: a person changes one in the web app."`
	TestDestination      string              `json:"test_destination,omitempty" jsonschema:"A destination's id to send a test message to."`
	RemoveDestination    string              `json:"remove_destination,omitempty" jsonschema:"A destination's id to delete."`
}

// refusedDestination is add_destination, which a released version took and every call is now refused (ADR 0309).
type refusedDestination struct {
	Name      string                 `json:"name,omitempty" jsonschema:"Refused."`
	Kind      string                 `json:"kind,omitempty" jsonschema:"Refused."`
	URL       string                 `json:"url,omitempty" jsonschema:"Refused."`
	Events    []workspace.AlertEvent `json:"events,omitempty" jsonschema:"Refused."`
	ProjectID string                 `json:"project_id,omitempty" jsonschema:"Refused."`
	Secret    string                 `json:"secret,omitempty" jsonschema:"Refused."`
}

// destinationChange is update_destination, refused like add_destination.
type destinationChange struct {
	ID           string                  `json:"id,omitempty" jsonschema:"Refused."`
	Name         *string                 `json:"name,omitempty" jsonschema:"Refused."`
	URL          *string                 `json:"url,omitempty" jsonschema:"Refused."`
	Events       *[]workspace.AlertEvent `json:"events,omitempty" jsonschema:"Refused."`
	ProjectID    *string                 `json:"project_id,omitempty" jsonschema:"Refused."`
	Enabled      *bool                   `json:"enabled,omitempty" jsonschema:"Refused."`
	RotateSecret bool                    `json:"rotate_secret,omitempty" jsonschema:"Refused."`
}

type capsIn struct {
	MonthlyRuns *int `json:"monthly_runs,omitempty" jsonschema:"Runs a month, UTC."`
	BreakerRuns *int `json:"breaker_runs,omitempty" jsonschema:"Runs one play may start on one target a day, 2 to 50, before its loop breaker stops it there."`
}

type agentRuleIn struct {
	Kind      toolrules.Kind `json:"kind" jsonschema:"command (by its first words) or path."`
	Pattern   string         `json:"pattern" jsonschema:"git push * master, or .env"`
	ProjectID string         `json:"project_id,omitempty" jsonschema:"In this project only."`
}

type workspaceUpdateResult struct {
	ID                    string                 `json:"id"`
	Name                  string                 `json:"name"`
	Slug                  string                 `json:"slug"`
	GitHubAccountsChanged []string               `json:"github_accounts_changed,omitempty"`
	AccessSetupFinished   bool                   `json:"access_setup_finished,omitempty"`
	Archived              *bool                  `json:"archived,omitempty"`
	Destination           *workspace.Destination `json:"destination,omitempty"`
	NewSecret             string                 `json:"new_secret,omitempty"`
	TestDelivery          *workspace.Delivery    `json:"test_delivery,omitempty"`
	RemovedDestination    string                 `json:"removed_destination,omitempty"`
	AutoRunCaps           *plays.RunCaps         `json:"auto_run_caps,omitempty"`
	AgentRule             *plays.RunRule         `json:"agent_rule,omitempty"`
}

// WorkspaceTools lists the caller's workspaces, the ids the project, play, memory, role, and invitation tools are
// scoped by, and renames one.
func WorkspaceTools(w WorkspaceService, r RoleReader, accounts GitHubAccounts, setup AccessSetup, dests Destinations, ex Exports, caps RunCaps) []mcptool.Tool {
	return []mcptool.Tool{workspaceListTool(w, r, caps), workspaceUpdateTool(w, accounts, setup, dests, ex, caps)}
}

func workspaceUpdateTool(w WorkspaceService, accounts GitHubAccounts, setup AccessSetup, dests Destinations, ex Exports, caps RunCaps) mcptool.Tool {
	return mcptool.New("workspace_update", "Rename workspace or change its settings",
		"Changes a workspace's name, slug, caps on automatic runs, adds a rule for agents, detaches GitHub accounts, finishes its one-time access setup, archives or restores it, or several. "+
			"Also tests and removes notification destinations. "+
			"Changing the slug breaks every web link that uses the old one. "+
			"A restore applies first and an archive last. "+
			"Returns the workspace's id, name, and slug as they now stand, with the GitHub accounts when they changed.",
		mcptool.Hints{},
		func(ctx context.Context, in workspaceUpdateIn) (any, error) {
			a, ok := identity.ActorFromCtx(ctx)
			if !ok || a.ID == "" {
				return nil, fmt.Errorf("%w: changing a workspace needs a signed-in user", apperrs.ErrUnauthorized)
			}
			if in.ExportProjectID != "" || in.ExportID != "" {
				return export(ctx, ex, in)
			}
			if in.changesDestinations() {
				return changeDestinations(ctx, w, dests, a.ID, in)
			}
			if !in.changesSettings() && in.Archived == nil {
				return nil, fmt.Errorf("%w: send name, slug, auto_run_caps, add_agent_rule, remove_github_accounts, finish_access_setup, archived, a destination field, or several", apperrs.ErrInvalid)
			}
			if in.Archived != nil && !*in.Archived {
				return restoreThenChange(ctx, w, accounts, setup, caps, a.ID, in)
			}
			res, err := changeSettings(ctx, w, accounts, setup, caps, a.ID, in)
			if err != nil {
				return nil, err
			}
			if in.Archived == nil {
				return res, nil
			}
			return archiveLast(ctx, w, a.ID, in, res, in.changesSettings())
		})
}

// export starts or reads a project export, which takes no other field so its result is the export alone.
func export(ctx context.Context, ex Exports, in workspaceUpdateIn) (*exports.Export, error) {
	if in.changesSettings() || in.changesDestinations() || in.Archived != nil || (in.ExportProjectID != "" && in.ExportID != "") {
		return nil, fmt.Errorf("%w: send export_project_id or export_id alone", apperrs.ErrInvalid)
	}
	if in.ExportID != "" {
		return ex.Get(ctx, in.ExportID)
	}
	return ex.Start(ctx, in.ExportProjectID)
}

func (in workspaceUpdateIn) changesSettings() bool {
	return in.Name != nil || in.Slug != nil || in.AutoRunCaps != nil || in.AddAgentRule != nil || len(in.RemoveGitHubAccounts) > 0 || in.FinishAccessSetup
}

// changeSettings applies every field but archived, in the order the tool's description gives: name and slug, then the
// caps, then the GitHub accounts, then the access setup, saying which earlier parts applied when a later one fails.
func changeSettings(ctx context.Context, w WorkspaceService, accounts GitHubAccounts, setup AccessSetup, caps RunCaps, userID string, in workspaceUpdateIn) (workspaceUpdateResult, error) {
	var out workspaceUpdateResult
	var applied []string
	if in.Name != nil || in.Slug != nil {
		updated, err := w.Rename(ctx, userID, in.ID, in.Name, in.Slug)
		if err != nil {
			return out, err
		}
		out = workspaceUpdateResult{ID: updated.ID, Name: updated.Name, Slug: updated.Slug}
		applied = append(applied, "name and slug")
	}
	if in.AutoRunCaps == nil && in.AddAgentRule == nil && len(in.RemoveGitHubAccounts) == 0 && !in.FinishAccessSetup {
		return out, nil
	}
	if out.ID == "" {
		ws, err := memberWorkspace(ctx, w, userID, in.ID)
		if err != nil {
			return out, err
		}
		out = workspaceUpdateResult{ID: ws.ID, Name: ws.Name, Slug: ws.Slug}
	}
	applied, err := applyCaps(ctx, caps, in, &out, applied)
	if err != nil {
		return out, err
	}
	err = changeAccess(ctx, accounts, setup, userID, in, &out, applied)
	return out, err
}

// changeAccess detaches the GitHub accounts, then finishes the access setup, saying what applied before a failure.
func changeAccess(ctx context.Context, accounts GitHubAccounts, setup AccessSetup, userID string, in workspaceUpdateIn, out *workspaceUpdateResult, applied []string) error {
	for _, account := range in.RemoveGitHubAccounts {
		if err := accounts.UnassignInstallation(ctx, account, in.ID); err != nil {
			return partial(applied, fmt.Errorf("remove_github_accounts %s: %w", account, err))
		}
		applied = append(applied, "remove "+account)
	}
	if len(in.RemoveGitHubAccounts) > 0 {
		out.GitHubAccountsChanged = in.RemoveGitHubAccounts
	}
	if !in.FinishAccessSetup {
		return nil
	}
	err := setup.SaveGrid(ctx, userID, in.ID, access.GridSave{Finish: true})
	if err != nil && len(applied) > 0 {
		return &mcptool.PartialError{Applied: []string{"everything but finish_access_setup"}, Err: fmt.Errorf("finish_access_setup: %w", err)}
	}
	if err != nil {
		return err
	}
	out.AccessSetupFinished = true
	return nil
}

// applyCaps adds the rule for agents and sets the workspace's caps on automatic runs when sent, saying what applied before it on a failure.
func applyCaps(ctx context.Context, caps RunCaps, in workspaceUpdateIn, out *workspaceUpdateResult, applied []string) ([]string, error) {
	if in := in.AddAgentRule; in != nil {
		added, err := caps.AddRunRule(ctx, out.ID, in.ProjectID, toolrules.Rule{Kind: in.Kind, Pattern: in.Pattern})
		if err != nil {
			return applied, partial(applied, fmt.Errorf("add_agent_rule: %w", err))
		}
		out.AgentRule = &added
		applied = append(applied, "add_agent_rule")
	}
	if in.AutoRunCaps == nil {
		return applied, nil
	}
	set, err := caps.SetRunCaps(ctx, in.ID, plays.RunCapsPatch{MonthlyRuns: in.AutoRunCaps.MonthlyRuns, BreakerRuns: in.AutoRunCaps.BreakerRuns})
	if err != nil {
		return applied, partial(applied, fmt.Errorf("auto_run_caps: %w", err))
	}
	out.AutoRunCaps = &set
	return append(applied, "auto_run_caps"), nil
}

// partial says which parts applied before err, when any did.
func partial(applied []string, err error) error {
	if len(applied) == 0 {
		return err
	}
	return &mcptool.PartialError{Applied: applied, Err: err}
}
func memberWorkspace(ctx context.Context, w WorkspaceService, userID, id string) (*tenancy.Workspace, error) {
	ws, err := w.ListForUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, one := range ws {
		if one.ID == id {
			return one, nil
		}
	}
	return nil, fmt.Errorf("%w: workspace %s is not one you belong to; workspace_list without an id lists yours", apperrs.ErrNotFound, id)
}

func workspaceListTool(w WorkspaceService, r RoleReader, caps RunCaps) mcptool.Tool {
	return mcptool.New("workspace_list", "List workspaces",
		"Lists your workspaces: id, name, slug (its name in web links, which tells apart keys two workspaces share), and your_roles "+
			"there. Start here when a tool needs a workspace_id. With an id it returns only that workspace, with its people (whose login "+
			"an @mention takes), its roles and their permissions, the permission_catalog role_update takes, auto_run_caps and "+
			"agent_rules, which hold the runs Nexul starts.",
		mcptool.Hints{ReadOnly: true, Local: true},
		func(ctx context.Context, in workspaceListIn) (any, error) {
			a, ok := identity.ActorFromCtx(ctx)
			if !ok || a.ID == "" {
				return nil, fmt.Errorf("%w: listing workspaces needs a signed-in user", apperrs.ErrUnauthorized)
			}
			if in.Archived {
				return archivedWorkspaces(ctx, w, a.ID, in.PageArgs)
			}
			ws, err := w.ListForUser(ctx, a.ID)
			if err != nil {
				return nil, err
			}
			if in.ID != "" {
				return workspaceWithRoles(ctx, w, r, caps, ws, in, a.ID)
			}
			held, err := w.RolesEverywhere(ctx, a.ID)
			if err != nil {
				return nil, err
			}
			out := make([]workspaceResult, 0, len(ws))
			for _, one := range ws {
				roles, still := held[one.ID]
				if !still {
					continue // left between the two reads
				}
				out = append(out, workspaceResult{ID: one.ID, Name: one.Name, Slug: one.Slug, YourRoles: roles, AccessSetupFinished: one.AccessSetupFinished})
			}
			return mcptool.Paginate(out, in.PageArgs), nil
		}).With(mcptool.Only("id", "try_command"), mcptool.Needs("try_command", "id"), mcptool.Only("archived"))
}

func workspaceWithRoles(ctx context.Context, w WorkspaceService, r RoleReader, caps RunCaps, ws []*tenancy.Workspace, in workspaceListIn, userID string) (any, error) {
	at := slices.IndexFunc(ws, func(one *tenancy.Workspace) bool { return one.ID == in.ID })
	if at < 0 {
		return nil, fmt.Errorf("%w: workspace %s is not one you belong to; workspace_list without an id lists yours", apperrs.ErrNotFound, in.ID)
	}
	one := ws[at]
	held, err := w.MemberRoles(ctx, one.ID, userID)
	if err != nil {
		return nil, err
	}
	people, err := w.ListPeople(ctx, userID, one.ID)
	if err != nil {
		return nil, err
	}
	rs, err := r.ListForMember(ctx, one.ID, userID)
	if err != nil {
		return nil, err
	}
	shaped := make([]roles.RoleResult, 0, len(rs))
	for _, x := range rs {
		shaped = append(shaped, roles.ToRoleResult(x))
	}
	res := workspaceResult{ID: one.ID, Name: one.Name, Slug: one.Slug, YourRoles: held, People: people, Roles: shaped, PermissionCatalog: permissions.Catalog(), AccessSetupFinished: one.AccessSetupFinished}
	got, err := caps.GetRunCaps(ctx, one.ID)
	if err != nil && !errors.Is(err, apperrs.ErrForbidden) {
		return nil, err
	}
	if err == nil {
		res.AutoRunCaps = &got
	}
	rules, err := caps.ListRunRules(ctx, one.ID)
	if err != nil && !errors.Is(err, apperrs.ErrForbidden) && !errors.Is(err, apperrs.ErrNotFound) {
		return nil, err
	}
	res.AgentRules = rules
	if in.TryCommand != "" {
		tried, err := caps.TryRunRules(ctx, plays.RuleTry{WorkspaceID: one.ID, Command: in.TryCommand})
		if err != nil {
			return nil, err
		}
		res.RefusedBy, res.RefusedOnlyIfThere = tried.RefusedBy, tried.OnlyIfThere
	}
	return mcptool.Paginate([]workspaceResult{res}, in.PageArgs), nil
}
