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
	// AccessReviewCredentials pages every live credential no person signs in with, stale first, in one statement.
	AccessReviewCredentials(ctx context.Context, now, cutoff time.Time, w paging.Window) ([]AccessReviewCredential, int, error)
}

// AccessReviewCredential is one live credential no person signs in with: a token, link, feed, address or public page.
// It names what it is, where it lives, who made it and its last use where one is recorded, never a secret.
type AccessReviewCredential struct {
	// Kind is integration_token, automation_token, doc_share_link, published_folder, calendar_feed,
	// notification_destination, ci_report_token, email_bot or status_page.
	Kind string `json:"kind"`
	ID   string `json:"id"`
	Name string `json:"name"`
	// Place is the workspace, project or channel it belongs to; empty for an instance-wide one.
	Place         string `json:"place"`
	WorkspaceSlug string `json:"workspace_slug"`
	ProjectID     string `json:"project_id"`
	// TargetID is the record its removal opens: the automation, doc, folder, destination, project or channel.
	TargetID string `json:"target_id"`
	// MadeBy is who made it (a status page's last editor); nil when no account is recorded.
	MadeBy    *AccessReviewMaker `json:"made_by"`
	CreatedAt time.Time          `json:"created_at"`
	// TracksUse says whether the instance records its use; LastUsedAt is nil when unrecorded or never used.
	TracksUse  bool       `json:"tracks_use"`
	LastUsedAt *time.Time `json:"last_used_at"`
	Stale      bool       `json:"stale"`
}

// AccessReviewMaker is the account that made a credential.
type AccessReviewMaker struct {
	ID    string `json:"id"`
	Login string `json:"login"`
	Name  string `json:"name"`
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
	// SignedInAt is the latest session activity, to the hour, kept past sign-out; nil when never signed in, or signed out
	// everywhere before it was kept.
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

// AccessReviewCredentials pages every live credential no person signs in with, stale first, to the instance Owner
// alone: it names docs, folders, projects and channels across every workspace.
func (s *Service) AccessReviewCredentials(ctx context.Context, actorID string, staleDays int, w paging.Window) ([]AccessReviewCredential, int, error) {
	owner, err := s.isInstanceOwner(ctx, actorID)
	if err != nil {
		return nil, 0, err
	}
	if !owner {
		return nil, 0, fmt.Errorf("%w: only the instance Owner reviews every credential", apperrs.ErrForbidden)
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
	return s.cfg.AccessReview.AccessReviewCredentials(ctx, now, now.AddDate(0, 0, -staleDays), w.Clamped())
}
