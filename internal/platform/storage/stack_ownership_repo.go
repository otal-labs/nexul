package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ deploy.OwnershipRepo = (*StackOwnershipRepo)(nil)

// StackOwnershipRepo backs deploy.OwnershipRepo, one stack_ownership row per stack that has one, and reads the people
// an ownership names.
type StackOwnershipRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

// storedRule is a rule as the row keeps it: the person by id, never by a login that may change.
type storedRule struct {
	Service string `json:"service,omitempty"`
	Path    string `json:"path,omitempty"`
	Team    string `json:"team,omitempty"`
	OwnerID string `json:"owner_id"`
	RoleID  string `json:"role_id,omitempty"`
}

func (r *StackOwnershipRepo) Ownership(ctx context.Context, stackID string) (deploy.Ownership, error) {
	row, err := r.q.GetStackOwnership(ctx, stackID)
	if errors.Is(err, sql.ErrNoRows) {
		return deploy.Ownership{}, nil
	}
	if err != nil {
		return deploy.Ownership{}, fmt.Errorf("read ownership of stack %s: %w", stackID, err)
	}
	var stored []storedRule
	if err := json.Unmarshal([]byte(row.Rules), &stored); err != nil {
		return deploy.Ownership{}, fmt.Errorf("read owner rules of stack %s: %w", stackID, err)
	}
	o := deploy.Ownership{OwnerID: row.OwnerID, OwnerRole: row.OwnerRoleID, CodeOwners: row.Codeowners != 0, Rules: make([]deploy.OwnerRule, 0, len(stored))}
	for _, s := range stored {
		o.Rules = append(o.Rules, deploy.OwnerRule{Service: s.Service, Path: s.Path, Team: s.Team, OwnerID: s.OwnerID, Role: s.RoleID})
	}
	return o, nil
}

func (r *StackOwnershipRepo) SetOwnership(ctx context.Context, stackID string, o deploy.Ownership, at time.Time, evts ...eventbus.OutboxEvent) error {
	stored := make([]storedRule, 0, len(o.Rules))
	for _, rule := range o.Rules {
		stored = append(stored, storedRule{Service: rule.Service, Path: rule.Path, Team: rule.Team, OwnerID: rule.OwnerID, RoleID: rule.Role})
	}
	rules, err := json.Marshal(stored)
	if err != nil {
		return fmt.Errorf("encode owner rules: %w", err)
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).UpsertStackOwnership(ctx, sqlcgen.UpsertStackOwnershipParams{
			StackID: stackID, OwnerID: o.OwnerID, OwnerRoleID: o.OwnerRole, Rules: string(rules), Codeowners: int64(boolInt(o.CodeOwners)), UpdatedAt: at.Unix(),
		})
		if err != nil {
			return fmt.Errorf("set ownership of stack %s: %w", stackID, classifyWriteErr(err))
		}
		return enqueueServicesOutbox(ctx, tx, evts)
	})
}

// Logins names userIDs by login, leaving out a removed account.
func (r *StackOwnershipRepo) Logins(ctx context.Context, userIDs []string) (map[string]string, error) {
	out := map[string]string{}
	if len(userIDs) == 0 {
		return out, nil
	}
	rows, err := r.q.ListLoginsByUserIDs(ctx, idsJSON(userIDs))
	if err != nil {
		return nil, fmt.Errorf("read logins: %w", err)
	}
	for _, row := range rows {
		out[row.ID] = row.Login
	}
	return out, nil
}

// GitHubUsers maps GitHub logins, lower-cased, to the user who linked that GitHub account to sign in.
func (r *StackOwnershipRepo) GitHubUsers(ctx context.Context, logins []string) (map[string]string, error) {
	out := map[string]string{}
	if len(logins) == 0 {
		return out, nil
	}
	rows, err := r.q.ListUsersByGitHubLogins(ctx, idsJSON(logins))
	if err != nil {
		return nil, fmt.Errorf("read GitHub accounts: %w", err)
	}
	for _, row := range rows {
		out[strings.ToLower(row.GithubLogin)] = row.UserID
	}
	return out, nil
}
