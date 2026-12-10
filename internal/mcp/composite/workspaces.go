package composite

import (
	"context"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/exports"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/workspace"
)

// WorkspaceService is the slice of the tenancy use-cases workspace_list and workspace_update call.
type WorkspaceService interface {
	ListForUser(ctx context.Context, userID string) ([]*tenancy.Workspace, error)
	MemberRoles(ctx context.Context, workspaceID, userID string) ([]*tenancy.TeamRole, error)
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
	CreateDestination(ctx context.Context, workspaceID string, in workspace.DestinationInput) (workspace.SavedDestination, error)
	UpdateDestination(ctx context.Context, id string, p workspace.DestinationPatch) (workspace.SavedDestination, error)
	DeleteDestination(ctx context.Context, id string) error
	TestDestination(ctx context.Context, id string) (*workspace.Delivery, error)
}

// Exports is the slice of the export use-cases workspace_update starts and reads.
type Exports interface {
	Start(ctx context.Context, projectID string) (*exports.Export, error)
	Get(ctx context.Context, id string) (*exports.Export, error)
}

// RoleReader is the slice of the roles use-cases workspace_list reads.
type RoleReader interface {
	List(ctx context.Context, workspaceID string) ([]*roles.Role, error)
}

type workspaceListIn struct {
	ID       string `json:"id,omitempty" jsonschema:"Only this workspace, with its people, roles, and the permission catalog."`
	Archived bool   `json:"archived,omitempty" jsonschema:"true lists the archived workspaces instead of yours, each with archived_at, for the instance Owner who restores them with workspace_update."`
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
}

type workspaceUpdateIn struct {
	ID                   string                      `json:"id" jsonschema:"The workspace to change, from workspace_list."`
	Name                 *string                     `json:"name,omitempty" jsonschema:"The new display name."`
	Slug                 *string                     `json:"slug,omitempty" jsonschema:"The new name in web links: lowercase letters and digits joined by single dashes, at most 48 characters, not a reserved path such as settings, and not taken by another workspace."`
	RemoveGitHubAccounts []string                    `json:"remove_github_accounts,omitempty" jsonschema:"GitHub accounts or organisations, by login such as acme, to detach: background work there stops reading their repositories as the GitHub App until someone attaches one again with project_update."`
	Archived             *bool                       `json:"archived,omitempty" jsonschema:"true archives the workspace: it leaves every list, search and live update for its members until the instance Owner restores it; false restores it, which is the instance Owner's to do. The instance's own workspace can't be archived."`
	ExportProjectID      string                      `json:"export_project_id,omitempty" jsonschema:"Alone: starts a zip of this project's tickets, comments, docs and files as you read them; workspaces:export, the Owner's."`
	ExportID             string                      `json:"export_id,omitempty" jsonschema:"Alone: returns that export; once completed, its download_url, which opens in the web app, for 24 hours."`
	FinishAccessSetup    bool                        `json:"finish_access_setup,omitempty" jsonschema:"true ends the workspace's one-time access setup, after an upgrade wiped who is in each project: the Owners' Set up access prompt goes and members waiting on their projects stop waiting. List roles and people on projects first with permission_overwrite_update (projects:open allow); a project left listing nobody is seen only by Owners."`
	AddDestination       *workspace.DestinationInput `json:"add_destination,omitempty" jsonschema:"A new destination."`
	UpdateDestination    *destinationChange          `json:"update_destination,omitempty" jsonschema:"Changes to one."`
	TestDestination      string                      `json:"test_destination,omitempty" jsonschema:"A destination's id to send a test message to."`
	RemoveDestination    string                      `json:"remove_destination,omitempty" jsonschema:"A destination's id to delete."`
}

// destinationChange is update_destination: the destination's id and its patch.
type destinationChange struct {
	ID           string                  `json:"id" jsonschema:"The destination's id."`
	Name         *string                 `json:"name,omitempty" jsonschema:"New name."`
	URL          *string                 `json:"url,omitempty" jsonschema:"New URL."`
	Events       *[]workspace.AlertEvent `json:"events,omitempty" jsonschema:"Events it gets; its sends then check your access."`
	ProjectID    *string                 `json:"project_id,omitempty" jsonschema:"Only this project's events; empty for all."`
	Enabled      *bool                   `json:"enabled,omitempty" jsonschema:"false stops its sends."`
	RotateSecret bool                    `json:"rotate_secret,omitempty" jsonschema:"true gives a webhook a new signing secret, returned once as new_secret."`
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
}

// WorkspaceTools lists the caller's workspaces, the ids the project, play, memory, role, and invitation tools are
// scoped by, and renames one.
func WorkspaceTools(w WorkspaceService, r RoleReader, accounts GitHubAccounts, setup AccessSetup, dests Destinations, ex Exports) []mcptool.Tool {
	return []mcptool.Tool{workspaceListTool(w, r), workspaceUpdateTool(w, accounts, setup, dests, ex)}
}

func workspaceUpdateTool(w WorkspaceService, accounts GitHubAccounts, setup AccessSetup, dests Destinations, ex Exports) mcptool.Tool {
	return mcptool.New("workspace_update", "Rename workspace or change its settings",
		"Changes a workspace's display name, slug, detaches GitHub accounts, finishes its one-time access setup, archives or restores it, or several. "+
			"Also adds, changes, tests and removes notification destinations. "+
			"Changing the slug moves every web link into the workspace, so links using the old slug stop working and are not redirected; a rename that keeps the slug leaves every link working. "+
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
				return nil, fmt.Errorf("%w: send name, slug, remove_github_accounts, finish_access_setup, archived, a destination field, or several", apperrs.ErrInvalid)
			}
			if in.Archived != nil && !*in.Archived {
				return restoreThenChange(ctx, w, accounts, setup, a.ID, in)
			}
			res, err := changeSettings(ctx, w, accounts, setup, a.ID, in)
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
	return in.Name != nil || in.Slug != nil || len(in.RemoveGitHubAccounts) > 0 || in.FinishAccessSetup
}

// changeSettings applies every field but archived, in the order the tool's description gives: name and slug, then the
// GitHub accounts, then the access setup, saying which earlier parts applied when a later one fails.
func changeSettings(ctx context.Context, w WorkspaceService, accounts GitHubAccounts, setup AccessSetup, userID string, in workspaceUpdateIn) (workspaceUpdateResult, error) {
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
	if len(in.RemoveGitHubAccounts) == 0 && !in.FinishAccessSetup {
		return out, nil
	}
	if out.ID == "" {
		ws, err := memberWorkspace(ctx, w, userID, in.ID)
		if err != nil {
			return out, err
		}
		out = workspaceUpdateResult{ID: ws.ID, Name: ws.Name, Slug: ws.Slug}
	}
	for _, account := range in.RemoveGitHubAccounts {
		if err := accounts.UnassignInstallation(ctx, account, in.ID); err != nil {
			return out, partial(applied, fmt.Errorf("remove_github_accounts %s: %w", account, err))
		}
		applied = append(applied, "remove "+account)
	}
	if len(in.RemoveGitHubAccounts) > 0 {
		out.GitHubAccountsChanged = in.RemoveGitHubAccounts
	}
	if !in.FinishAccessSetup {
		return out, nil
	}
	err := setup.SaveGrid(ctx, userID, in.ID, access.GridSave{Finish: true})
	if err != nil && len(applied) > 0 {
		return out, &mcptool.PartialError{Applied: []string{"everything but finish_access_setup"}, Err: fmt.Errorf("finish_access_setup: %w", err)}
	}
	if err != nil {
		return out, err
	}
	out.AccessSetupFinished = true
	return out, nil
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

func workspaceListTool(w WorkspaceService, r RoleReader) mcptool.Tool {
	return mcptool.New("workspace_list", "List workspaces",
		"Lists the workspaces you belong to, with each one's id, name, slug (its name in web links, and the workspace "+
			"a ticket tool takes to tell apart keys two workspaces share), and your_roles, every role you hold there "+
			"(id, name, whether it is the Owner role). Start here when a tool "+
			"needs a workspace_id. With an id it returns only that workspace, with its people (user_id, login, display_name, avatar_url: "+
			"how to name a chat message's author_id, and the login an @mention takes), its roles (id, name, whether it is "+
			"the Owner role, and permissions), and the permission_catalog of every valid permission, which role_update takes.",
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
				return workspaceWithRoles(ctx, w, r, ws, in, a.ID)
			}
			out := make([]workspaceResult, 0, len(ws))
			for _, one := range ws {
				held, err := w.MemberRoles(ctx, one.ID, a.ID)
				if err != nil {
					return nil, err
				}
				out = append(out, workspaceResult{ID: one.ID, Name: one.Name, Slug: one.Slug, YourRoles: held, AccessSetupFinished: one.AccessSetupFinished})
			}
			return mcptool.Paginate(out, in.PageArgs), nil
		})
}

func workspaceWithRoles(ctx context.Context, w WorkspaceService, r RoleReader, ws []*tenancy.Workspace, in workspaceListIn, userID string) (any, error) {
	for _, one := range ws {
		if one.ID != in.ID {
			continue
		}
		held, err := w.MemberRoles(ctx, one.ID, userID)
		if err != nil {
			return nil, err
		}
		people, err := w.ListPeople(ctx, userID, one.ID)
		if err != nil {
			return nil, err
		}
		rs, err := r.List(ctx, one.ID)
		if err != nil {
			return nil, err
		}
		shaped := make([]roles.RoleResult, 0, len(rs))
		for _, x := range rs {
			shaped = append(shaped, roles.ToRoleResult(x))
		}
		res := workspaceResult{ID: one.ID, Name: one.Name, Slug: one.Slug, YourRoles: held, People: people, Roles: shaped, PermissionCatalog: permissions.Catalog(), AccessSetupFinished: one.AccessSetupFinished}
		return mcptool.Paginate([]workspaceResult{res}, in.PageArgs), nil
	}
	return nil, fmt.Errorf("%w: workspace %s is not one you belong to; workspace_list without an id lists yours", apperrs.ErrNotFound, in.ID)
}
