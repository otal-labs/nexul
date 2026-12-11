package auth

import (
	"context"
	"fmt"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
)

// MCPTools reads and removes accounts; account_list and account_update carry workspace access, so they are composite tools.
func MCPTools(s *Service) []mcptool.Tool {
	return []mcptool.Tool{accountGetTool(s), accountDeleteTool(s)}
}

type accountGetIn struct {
	ID string `json:"id,omitempty" jsonschema:"The account's id, from account_list. Omit for the account this connection acts as."`
}

type accountDeleteIn struct {
	ID string `json:"id" jsonschema:"The account's id, from account_list."`
}

// accountResult is an account without its sign-in identities and onboarding bookkeeping.
type accountResult struct {
	ID          string        `json:"id"`
	Login       string        `json:"login"`
	Name        string        `json:"name"`
	DisplayName string        `json:"display_name,omitempty"`
	AvatarURL   string        `json:"avatar_url,omitempty"`
	Status      AccountStatus `json:"status"`
	CreatedAt   time.Time     `json:"created_at"`
	Welcome     any           `json:"welcome,omitempty"`
}

func toAccountResult(u *User) accountResult {
	status := u.AccountStatus
	if status == "" {
		status = AccountActive
	}
	r := accountResult{
		ID: u.ID, Login: u.Login, Name: u.Name, AvatarURL: u.AvatarURL,
		Status: status, CreatedAt: u.CreatedAt,
	}
	if u.DisplayName != nil {
		r.DisplayName = *u.DisplayName
	}
	return r
}

func accountGetTool(s *Service) mcptool.Tool {
	return mcptool.New("account_get", "Get account",
		"Returns one account: without id, the one this connection acts as, which also confirms Nexul is "+
			"reachable; call it first in a session. With another account's id it needs accounts:read in any "+
			"workspace, as account_list does, which lists every account with its workspace access. "+
			"status is active, disabled, or removed; welcome is their Welcome wizard progress: each step their "+
			"roles give them as done, skipped or left, and dot, whether one still waits on them.",
		mcptool.Hints{ReadOnly: true, Local: true},
		func(ctx context.Context, in accountGetIn) (any, error) {
			if err := ownAccountOnly(ctx, in.ID); err != nil {
				return nil, err
			}
			u, err := s.GetAccount(ctx, actorID(ctx), in.ID)
			if err != nil {
				return nil, err
			}
			r := toAccountResult(u)
			if s.welcome == nil {
				return r, nil
			}
			if r.Welcome, err = s.welcome.Progress(ctx, u.ID); err != nil {
				return nil, err
			}
			return r, nil
		})
}

func accountDeleteTool(s *Service) mcptool.Tool {
	return mcptool.New("account_delete", "Remove account",
		"Removes an account: it can no longer sign in, its credentials and workspace memberships are deleted, "+
			"and its computers are disconnected, while everything it authored stays. The account remains listed as "+
			"removed; account_update with status active restores it, without the deleted access. Needs accounts:delete "+
			"in any workspace, and the last active Owner cannot be removed.",
		mcptool.Hints{Idempotent: true, Local: true},
		func(ctx context.Context, in accountDeleteIn) (any, error) {
			if err := s.RemoveAccount(ctx, actorID(ctx), in.ID); err != nil {
				return nil, err
			}
			return mcptool.Gone(in.ID), nil
		})
}

// ownAccountOnly refuses another account's id to a run held to Tickets and docs: that toolset serves account_get
// only as the check every prompt opens with, never as a way to read people (ADR 0228).
func ownAccountOnly(ctx context.Context, id string) error {
	actor, _ := identity.ActorFromCtx(ctx)
	if mcptool.Toolset(actor.Toolset) != mcptool.ToolsetTicketsDocs || id == "" || id == actor.ID {
		return nil
	}
	return fmt.Errorf("%w: this run's Nexul tools read only its own account; call account_get with no id", apperrs.ErrForbidden)
}

func actorID(ctx context.Context) string {
	if actor, ok := identity.ActorFromCtx(ctx); ok {
		return actor.ID
	}
	return ""
}
