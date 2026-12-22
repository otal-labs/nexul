package main

import (
	"context"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/workspace"
)

// workspaceUserStore adapts auth users to workspace's UserStore seam (ADR 0017): workspace cannot import auth.
type workspaceUserStore struct {
	users *storage.UsersRepo
}

func (a workspaceUserStore) GetUserByLogin(ctx context.Context, login string) (*workspace.User, error) {
	u, err := a.users.GetUserByLogin(ctx, login)
	if err != nil {
		return nil, err
	}
	return &workspace.User{ID: u.ID, Login: u.Login}, nil
}

func (a workspaceUserStore) LoginForUserID(ctx context.Context, userID string) (string, error) {
	return fieldOf(ctx, userID, a.users.GetUserByID, func(u *auth.User) string { return u.Login })
}

func (a workspaceUserStore) NameForUserID(ctx context.Context, userID string) (string, error) {
	return fieldOf(ctx, userID, a.users.GetUserByID, personName)
}

// workspaceMembersStore adapts tenancy's raw membership store to workspace's WorkspaceMemberStore seam
// (ADR 0017); it bypasses tenancy.Service on purpose, since the memory.updated fan-out has no acting user to
// check MembersWrite with (a bus handler reacting to an event, not a request).
type workspaceMembersStore struct {
	members *storage.WorkspaceMembersRepo
}

func (a workspaceMembersStore) ListMemberUserIDs(ctx context.Context, workspaceID string) ([]string, error) {
	ms, err := a.members.ListByWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = m.UserID
	}
	return out, nil
}

// pushWorkspaceNamer adapts the tenancy store to push's WorkspaceNamer seam (ADR 0017): the body names the workspace.
type pushWorkspaceNamer struct {
	workspaces *storage.WorkspacesRepo
}

func (a pushWorkspaceNamer) WorkspaceName(ctx context.Context, workspaceID string) (string, error) {
	return fieldOf(ctx, workspaceID, a.workspaces.Get, func(w *tenancy.Workspace) string { return w.Name })
}

// docWatchersAdapter names a doc's watchers to the inbox, which may not import docs (ADR 0017).
type docWatchersAdapter struct {
	repo *storage.DocsRepo
}

func (a docWatchersAdapter) ListDocWatcherIDs(ctx context.Context, docID string) ([]string, error) {
	ws, err := a.repo.ListWatchers(ctx, docID)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(ws))
	for i, w := range ws {
		out[i] = w.UserID
	}
	return out, nil
}
