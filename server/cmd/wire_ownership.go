package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
)

var (
	_ deploy.People           = ownershipPeople{}
	_ deploy.CodeOwnersReader = codeOwnersReader{}
)

// ownershipPeople adapts auth and access to deploy's People seam (ADR 0017): a login must be an account that may open
// the project, and a GitHub owner maps only through an account someone linked to sign in.
type ownershipPeople struct {
	users    userLookupGate
	access   *access.Service
	repo     *storage.StackOwnershipRepo
	projects *storage.ProjectsRepo
	members  *storage.WorkspaceMembersRepo
	roles    *storage.RolesRepo
}

func (p ownershipPeople) Member(ctx context.Context, projectID, login string) (string, string, bool, error) {
	userID, found, err := p.users.UserIDForLogin(ctx, login)
	if err != nil || !found {
		return "", "", false, err
	}
	own, err := p.users.LoginForUserID(ctx, userID)
	if err != nil {
		return "", "", false, fmt.Errorf("read the login of %s: %w", userID, err)
	}
	return userID, own, p.access.CanInProject(ctx, userID, projectID, permissions.Member), nil
}

func (p ownershipPeople) Logins(ctx context.Context, userIDs []string) (map[string]string, error) {
	return p.repo.Logins(ctx, userIDs)
}

func (p ownershipPeople) GitHubUsers(ctx context.Context, logins []string) (map[string]string, error) {
	return p.repo.GitHubUsers(ctx, logins)
}

// ProjectMembers reads the people a project's picker lists, the same set Member checks one at a time.
func (p ownershipPeople) ProjectMembers(ctx context.Context, projectID string) (map[string]bool, error) {
	project, err := p.projects.Get(ctx, projectID)
	if err != nil {
		return nil, err
	}
	ids, err := p.members.ProjectMemberIDs(ctx, project.WorkspaceID, projectID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// Rota reads a role's holders who may open the project; a role of another workspace reads as none.
func (p ownershipPeople) Rota(ctx context.Context, projectID, roleID string) (string, []string, error) {
	role, err := p.roles.Get(ctx, roleID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return "", nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	project, err := p.projects.Get(ctx, projectID)
	if err != nil || project.WorkspaceID != role.WorkspaceID {
		return "", nil, err
	}
	holders, err := p.roles.Holders(ctx, roleID)
	if err != nil {
		return "", nil, err
	}
	members, err := p.ProjectMembers(ctx, projectID)
	if err != nil {
		return "", nil, err
	}
	logins, err := p.repo.Logins(ctx, holders)
	if err != nil {
		return "", nil, err
	}
	var people []string
	for _, id := range holders {
		if login := logins[id]; members[id] && login != "" {
			people = append(people, login)
		}
	}
	return role.Name, people, nil
}

// Rotas reads the rotations' people in one read, and what each may open in one per person, however many projects.
func (p ownershipPeople) Rotas(ctx context.Context, workspaceID string, rotations []deploy.Rotation) (map[string][]deploy.RotaPerson, error) {
	roleIDs := make([]string, 0, len(rotations))
	for _, r := range rotations {
		roleIDs = append(roleIDs, r.RoleID)
	}
	holders, err := p.roles.HoldersOf(ctx, workspaceID, roleIDs)
	if err != nil {
		return nil, err
	}
	ctx = access.WithMemo(ctx, p.access.NewMemo())
	opens, reads := map[string][]string{}, map[string][]string{}
	for _, h := range slices.Concat(slices.Collect(maps.Values(holders))...) {
		if _, known := opens[h.UserID]; known {
			continue
		}
		if opens[h.UserID], err = p.access.ProjectsWith(ctx, h.UserID, workspaceID, permissions.Member); err != nil {
			return nil, err
		}
		if reads[h.UserID], err = p.access.ProjectsWith(ctx, h.UserID, workspaceID, permissions.StacksRead); err != nil {
			return nil, err
		}
	}
	out := make(map[string][]deploy.RotaPerson, len(rotations))
	for _, r := range rotations {
		for _, h := range holders[r.RoleID] {
			if slices.Contains(opens[h.UserID], r.ProjectID) {
				out[r.ProjectID] = append(out[r.ProjectID], deploy.RotaPerson{Login: h.Login, Reads: slices.Contains(reads[h.UserID], r.ProjectID)})
			}
		}
	}
	return out, nil
}

func (p ownershipPeople) ReadsStack(ctx context.Context, userID, projectID, stackID string) bool {
	if stackID == "" {
		return p.access.CanInProject(ctx, userID, projectID, permissions.StacksRead)
	}
	return p.access.CanStack(ctx, userID, stackID, permissions.StacksRead)
}

// codeOwnersReader reads CODEOWNERS where GitHub looks for it, through the repository's own git provider connection.
type codeOwnersReader struct {
	git gitProviderRouter
}

func (r codeOwnersReader) ReadCodeOwners(ctx context.Context, owner, repo, branch string) ([]byte, bool, error) {
	provider, err := r.git.resolve(ctx, owner, repo)
	if err != nil {
		return nil, false, err
	}
	for _, path := range deploy.CodeOwnersPaths {
		text, err := provider.GetFile(ctx, owner, repo, branch, path)
		if errors.Is(err, apperrs.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, false, err
		}
		return text, true, nil
	}
	return nil, false, nil
}

// Assignee asks deploy's ownership as the server: error tracking files the ticket for no person.
func (e errorStacks) Assignee(ctx context.Context, stackID, file string) (string, string, error) {
	a, err := e.deploy.AssigneeFor(ctx, stackID, "", file)
	return a.Login, a.Reason, err
}
