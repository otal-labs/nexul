package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/platform/crypto"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ auth.GitHubLinkStore = (*GitHubUserLinksRepo)(nil)

// GitHubUserLinksRepo stores each person's GitHub user token (ADR 0147), its tokens encrypted at rest.
type GitHubUserLinksRepo struct {
	db     *sql.DB
	w      *Serializer
	encKey []byte
	q      *sqlcgen.Queries
}

// GetGitHubLink returns userID's link with its tokens decrypted, ErrNotFound when they never connected GitHub or the
// link is lost.
func (r *GitHubUserLinksRepo) GetGitHubLink(ctx context.Context, userID string) (auth.GitHubLink, error) {
	row, err := r.q.GetGitHubUserLink(ctx, userID)
	if err != nil {
		return auth.GitHubLink{}, fmt.Errorf("get github link of %s: %w", userID, notFoundIfNoRows(err))
	}
	opened, err := openAllOrNone(ctx, r.encKey, "the GitHub link of "+userID, row.AccessToken, row.RefreshToken)
	if err != nil {
		return auth.GitHubLink{}, err
	}
	return auth.GitHubLink{
		UserID: row.UserID, AccessToken: opened[0], RefreshToken: opened[1],
		ExpiresAt: timeOrZero(row.ExpiresAt), RefreshExpiresAt: timeOrZero(row.RefreshExpiresAt),
		NeedsReconnect: row.NeedsReconnect != 0, ConnectedAt: time.Unix(row.ConnectedAt, 0).UTC(),
	}, nil
}

// SaveGitHubLink upserts l, encrypting its tokens before they reach SQL.
func (r *GitHubUserLinksRepo) SaveGitHubLink(ctx context.Context, l auth.GitHubLink, events ...eventbus.OutboxEvent) error {
	access, err := r.encrypt(l.AccessToken)
	if err != nil {
		return fmt.Errorf("encrypt github token of %s: %w", l.UserID, err)
	}
	refresh, err := r.encrypt(l.RefreshToken)
	if err != nil {
		return fmt.Errorf("encrypt github refresh token of %s: %w", l.UserID, err)
	}
	reconnect := int64(0)
	if l.NeedsReconnect {
		reconnect = 1
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).SaveGitHubUserLink(ctx, sqlcgen.SaveGitHubUserLinkParams{
			UserID: l.UserID, AccessToken: access, RefreshToken: refresh,
			ExpiresAt: secondsOrZero(l.ExpiresAt), RefreshExpiresAt: secondsOrZero(l.RefreshExpiresAt),
			NeedsReconnect: reconnect, ConnectedAt: l.ConnectedAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("save github link of %s: %w", l.UserID, classifyWriteErr(err))
		}
		return insertOutboxRows(ctx, tx, events)
	})
}

// DeleteGitHubLink forgets userID's link; one never made is a no-op.
func (r *GitHubUserLinksRepo) DeleteGitHubLink(ctx context.Context, userID string, events ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).DeleteGitHubUserLink(ctx, userID); err != nil {
			return fmt.Errorf("delete github link of %s: %w", userID, err)
		}
		return insertOutboxRows(ctx, tx, events)
	})
}

func (r *GitHubUserLinksRepo) encrypt(v string) (string, error) {
	if v == "" {
		return "", nil
	}
	return crypto.Encrypt(r.encKey, []byte(v))
}

func timeOrZero(sec int64) time.Time {
	if sec == 0 {
		return time.Time{}
	}
	return time.Unix(sec, 0).UTC()
}

func secondsOrZero(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}
