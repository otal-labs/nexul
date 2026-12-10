package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// DefaultStaleDays matches a monthly review: anything unused since the last one is flagged (ADR 0282).
const DefaultStaleDays = 30

// AccessReviewStore reads every account's grants and credentials in a fixed number of statements, stale first; an MCP
// client's grant whose access token expired after grantAfter still holds a refresh token that mints, so it is live.
type AccessReviewStore interface {
	AccessReview(ctx context.Context, now, cutoff, grantAfter time.Time, w paging.Window) ([]AccessReviewPerson, int, error)
}

// AccessReviewPerson is one account as a reviewer sees it: what it holds and when it was last used, never a secret.
type AccessReviewPerson struct {
	ID          string        `json:"id"`
	Login       string        `json:"login"`
	Name        string        `json:"name"`
	DisplayName string        `json:"display_name,omitempty"`
	AvatarURL   string        `json:"avatar_url"`
	Status      AccountStatus `json:"status"`
	CreatedAt   time.Time     `json:"created_at"`
	// SignedInAt is the latest session activity, to the hour; nil when signed out everywhere or never signed in.
	SignedInAt *time.Time          `json:"signed_in_at"`
	Stale      bool                `json:"stale"`
	Roles      []AccessReviewRole  `json:"roles"`
	Tokens     []AccessReviewToken `json:"tokens"`
}

// AccessReviewRole is one role held in one workspace.
type AccessReviewRole struct {
	WorkspaceName string `json:"workspace_name"`
	RoleName      string `json:"role_name"`
	IsOwner       bool   `json:"is_owner"`
}

// AccessReviewToken is one live token: its name, kind and scope, never its value or prefix.
type AccessReviewToken struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Kind is personal, computer or oauth: a token made by hand, for a paired computer, or by an MCP client's sign-in.
	Kind       string   `json:"kind"`
	ProjectIDs []string `json:"project_ids"`
	// ProjectKeys are the keys of ProjectIDs' projects that still exist, in the same order.
	ProjectKeys []string   `json:"project_keys"`
	CreatedAt   time.Time  `json:"created_at"`
	LastUsedAt  *time.Time `json:"last_used_at"`
	Stale       bool       `json:"stale"`
}

// AccessReview pages every account that is not removed, stale first, to a holder of accounts:read; removing
// anything stays with the existing disable, remove and revoke actions.
func (s *Service) AccessReview(ctx context.Context, actorID string, staleDays int, w paging.Window) ([]AccessReviewPerson, int, error) {
	if err := s.requireAnywhere(ctx, actorID, permissions.AccountsRead); err != nil {
		return nil, 0, err
	}
	if staleDays == 0 {
		staleDays = DefaultStaleDays
	}
	if staleDays < 1 || staleDays > 365 {
		return nil, 0, fmt.Errorf("%w: stale_days is a number of days from 1 to 365", apperrs.ErrInvalid)
	}
	if s.cfg.AccessReview == nil {
		return nil, 0, errors.New("no access review store wired")
	}
	now := s.cfg.Now()
	return s.cfg.AccessReview.AccessReview(ctx, now, now.AddDate(0, 0, -staleDays), now.Add(oauthAccessTTL-oauthRefreshIdle), w.Clamped())
}
