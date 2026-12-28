package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/auth"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ auth.OAuthHandoffStore = (*OAuthHandoffsRepo)(nil)

type OAuthHandoffsRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *OAuthHandoffsRepo) StartOAuthHandoff(ctx context.Context, handoff *auth.OAuthHandoff) error {
	if handoff == nil || handoff.ID == "" || handoff.InvitationID == "" || handoff.Provider == "" || !validTokenHash(handoff.OAuthStateHash) {
		return fmt.Errorf("%w: OAuth handoff fields are required", apperrs.ErrInvalid)
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).CreateOAuthHandoff(ctx, sqlcgen.CreateOAuthHandoffParams{
			ID: handoff.ID, InvitationID: handoff.InvitationID,
			OauthStateHash: sql.NullString{String: handoff.OAuthStateHash, Valid: true},
			Provider:       string(handoff.Provider), CreatedAt: handoff.CreatedAt.Unix(), ExpiresAt: handoff.ExpiresAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("create OAuth handoff %s: %w", handoff.ID, classifyWriteErr(err))
		}
		return nil
	})
}

func (r *OAuthHandoffsRepo) CompleteOAuthCallback(ctx context.Context, oauthStateHash, acceptanceHash string, identity auth.OAuthHandoffIdentity, expiresAt, now time.Time) (*auth.OAuthHandoff, error) {
	if !validTokenHash(oauthStateHash) || !validTokenHash(acceptanceHash) || identity.Provider == "" || identity.ProviderUserID == "" {
		return nil, fmt.Errorf("%w: OAuth handoff completion is invalid", apperrs.ErrInvalid)
	}
	var handoff *auth.OAuthHandoff
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		row, err := q.GetOAuthHandoffByState(ctx, sql.NullString{String: oauthStateHash, Valid: true})
		if errors.Is(err, sql.ErrNoRows) {
			return apperrs.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get OAuth handoff by state: %w", err)
		}
		if row.Provider != string(identity.Provider) || row.ExpiresAt <= now.Unix() {
			return apperrs.ErrNotFound
		}
		changed, err := q.CompleteOAuthHandoffTransition(ctx, sqlcgen.CompleteOAuthHandoffTransitionParams{
			AcceptanceHash: sql.NullString{String: acceptanceHash, Valid: true},
			ProviderUserID: sql.NullString{String: identity.ProviderUserID, Valid: true},
			Login:          sql.NullString{String: identity.Login, Valid: identity.Login != ""},
			Name:           sql.NullString{String: identity.Name, Valid: identity.Name != ""},
			AvatarUrl:      sql.NullString{String: identity.AvatarURL, Valid: identity.AvatarURL != ""},
			ExpiresAt:      expiresAt.Unix(),
			OauthStateHash: sql.NullString{String: oauthStateHash, Valid: true},
			ExpiresAt_2:    now.Unix(),
		})
		if err != nil {
			return fmt.Errorf("complete OAuth handoff: %w", err)
		}
		if changed != 1 {
			return apperrs.ErrNotFound
		}
		row.OauthStateHash = sql.NullString{}
		row.ProviderUserID = sql.NullString{String: identity.ProviderUserID, Valid: true}
		row.Login = sql.NullString{String: identity.Login, Valid: identity.Login != ""}
		row.Name = sql.NullString{String: identity.Name, Valid: identity.Name != ""}
		row.AvatarUrl = sql.NullString{String: identity.AvatarURL, Valid: identity.AvatarURL != ""}
		row.ExpiresAt = expiresAt.Unix()
		handoff = toOAuthHandoff(row)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return handoff, nil
}

func (r *OAuthHandoffsRepo) GetOAuthHandoffByAcceptanceHash(ctx context.Context, acceptanceHash string, now time.Time) (*auth.OAuthHandoff, error) {
	if !validTokenHash(acceptanceHash) {
		return nil, apperrs.ErrNotFound
	}
	row, err := r.q.GetOAuthHandoffByAcceptanceHash(ctx, sql.NullString{String: acceptanceHash, Valid: true})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperrs.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get OAuth handoff by acceptance hash: %w", err)
	}
	if row.ExpiresAt <= now.Unix() {
		return nil, apperrs.ErrNotFound
	}
	return toOAuthHandoff(row), nil
}

func toOAuthHandoff(row sqlcgen.InvitationOauthHandoff) *auth.OAuthHandoff {
	return &auth.OAuthHandoff{
		ID: row.ID, InvitationID: row.InvitationID, OAuthStateHash: row.OauthStateHash.String, Provider: auth.Provider(row.Provider),
		ProviderUserID: row.ProviderUserID.String, Login: row.Login.String, Name: row.Name.String, AvatarURL: row.AvatarUrl.String,
		CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), ExpiresAt: time.Unix(row.ExpiresAt, 0).UTC(),
	}
}
