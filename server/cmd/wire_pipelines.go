package main

import (
	"context"
	"errors"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/plays"
)

var _ plays.RoleReader = gateRoles{}

// gateRoles reads who a pipeline's gate names (ADR 0017); a role of another workspace, or one deleted, reads as none.
type gateRoles struct {
	roles *storage.RolesRepo
}

func (g gateRoles) RoleOf(ctx context.Context, workspaceID, roleID string) (string, []string, error) {
	role, err := g.roles.Get(ctx, roleID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return "", nil, nil
	}
	if err != nil || role.WorkspaceID != workspaceID {
		return "", nil, err
	}
	holders, err := g.roles.Holders(ctx, roleID)
	return role.Name, holders, err
}

func (g gateRoles) RoleNames(ctx context.Context, workspaceID string, roleIDs []string) (map[string]string, error) {
	return g.roles.Names(ctx, workspaceID, roleIDs)
}
