package storage

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/otal-labs/nexul/internal/access"
)

func (r *AccessRepo) FolderScopes(ctx context.Context, ids []string) (map[string]access.DocScope, error) {
	rows, err := r.q.ListFolderChains(ctx, idsJSON(ids))
	if err != nil {
		return nil, fmt.Errorf("scopes of folders: %w", err)
	}
	out := make(map[string]access.DocScope, len(ids))
	for _, row := range rows {
		scope, ok := out[row.Leaf]
		if !ok {
			scope = access.DocScope{WorkspaceID: row.WorkspaceID, ProjectID: row.ProjectID, FolderID: row.Leaf, Folders: []string{}}
		}
		if row.Depth > 0 {
			scope.Folders = append(scope.Folders, row.ID)
		}
		out[row.Leaf] = scope
	}
	return out, nil
}

func (r *AccessRepo) StackScopes(ctx context.Context, ids []string) (map[string]access.StackScope, error) {
	rows, err := r.q.ListStackRuleScopes(ctx, idsJSON(ids))
	if err != nil {
		return nil, fmt.Errorf("scopes of stacks: %w", err)
	}
	out := make(map[string]access.StackScope, len(rows))
	for _, row := range rows {
		out[row.ID] = access.StackScope{WorkspaceID: row.WorkspaceID, ProjectID: row.ProjectID, BaseID: row.DerivedFrom, Machine: row.Machine}
	}
	return out, nil
}

func (r *AccessRepo) ChannelScopes(ctx context.Context, ids []string) (map[string]access.ChannelScope, error) {
	rows, err := r.q.ListChannelRuleScopes(ctx, idsJSON(ids))
	if err != nil {
		return nil, fmt.Errorf("scopes of channels: %w", err)
	}
	out := make(map[string]access.ChannelScope, len(rows))
	for _, row := range rows {
		scope := access.ChannelScope{WorkspaceID: row.WorkspaceID, Private: row.Private != 0}
		if err := json.Unmarshal([]byte(row.MemberIds), &scope.MemberIDs); err != nil {
			return nil, fmt.Errorf("members of channel %s: %w", row.ID, err)
		}
		out[row.ID] = scope
	}
	return out, nil
}

func (r *AccessRepo) PlayWorkspaces(ctx context.Context, ids []string) (map[string]string, error) {
	rows, err := r.q.ListPlayWorkspaces(ctx, idsJSON(ids))
	if err != nil {
		return nil, fmt.Errorf("workspaces of plays: %w", err)
	}
	out := make(map[string]string, len(rows))
	for _, row := range rows {
		out[row.ID] = row.WorkspaceID
	}
	return out, nil
}
