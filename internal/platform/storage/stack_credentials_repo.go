package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ deploy.CredentialRepo = (*StackCredentialsRepo)(nil)

// StackCredentialsRepo backs deploy.CredentialRepo: stack_credentials and the hashes in stack_tokens (ADR 0520).
type StackCredentialsRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *StackCredentialsRepo) Get(ctx context.Context, stackID string) (*deploy.Credential, error) {
	row, err := r.q.GetStackCredential(ctx, stackID)
	if err != nil {
		return nil, fmt.Errorf("get credential of stack %s: %w", stackID, notFoundIfNoRows(err))
	}
	c := row.StackCredential
	rights, err := decodeRights(c.Rights)
	if err != nil {
		return nil, fmt.Errorf("read rights of stack %s: %w", stackID, err)
	}
	return &deploy.Credential{StackID: c.StackID, ProjectID: c.ProjectID, GrantedBy: c.GrantedBy, GrantedByLogin: row.GranterLogin, GiverClosed: row.GranterClosed != 0,
		Rights: rights, ConversationID: c.ConversationID, UpdatedAt: time.Unix(c.UpdatedAt, 0).UTC()}, nil
}

func (r *StackCredentialsRepo) Tokens(ctx context.Context, stackID string) ([]deploy.CredentialToken, error) {
	rows, err := r.q.ListStackTokens(ctx, stackID)
	if err != nil {
		return nil, fmt.Errorf("list tokens of stack %s: %w", stackID, err)
	}
	out := make([]deploy.CredentialToken, 0, len(rows))
	for _, row := range rows {
		out = append(out, deploy.CredentialToken{ID: row.ID, DeployID: row.DeployID, CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), LastUsedAt: unixPtrFromNull(row.LastUsedAt)})
	}
	return out, nil
}

func (r *StackCredentialsRepo) Save(ctx context.Context, c *deploy.Credential, evts ...eventbus.OutboxEvent) error {
	rights, err := json.Marshal(c.Rights)
	if err != nil {
		return fmt.Errorf("encode rights: %w", err)
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).SaveStackCredential(ctx, sqlcgen.SaveStackCredentialParams{
			StackID: c.StackID, ProjectID: nullString(c.ProjectID), GrantedBy: c.GrantedBy, Rights: string(rights),
			ConversationID: c.ConversationID, At: c.UpdatedAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("save credential of stack %s: %w", c.StackID, classifyWriteErr(err))
		}
		if n == 0 {
			return fmt.Errorf("%w: stack %s has just moved to another project", apperrs.ErrConflict, c.StackID)
		}
		return enqueueServicesOutbox(ctx, tx, evts)
	})
}

func (r *StackCredentialsRepo) Delete(ctx context.Context, stackID string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).DeleteStackCredential(ctx, stackID); err != nil {
			return fmt.Errorf("delete credential of stack %s: %w", stackID, err)
		}
		return enqueueServicesOutbox(ctx, tx, evts)
	})
}

func (r *StackCredentialsRepo) Mint(ctx context.Context, deployID, tokenID, hash string, at time.Time) (bool, error) {
	minted := false
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if err := q.DeleteStackTokenOfDeploy(ctx, deployID); err != nil {
			return fmt.Errorf("replace the token of deploy %s: %w", deployID, err)
		}
		n, err := q.CreateStackToken(ctx, sqlcgen.CreateStackTokenParams{ID: tokenID, DeployID: deployID, TokenHash: hash, CreatedAt: at.Unix()})
		if err != nil {
			return fmt.Errorf("store the token of deploy %s: %w", deployID, classifyWriteErr(err))
		}
		minted = n > 0
		return nil
	})
	return minted, err
}

func (r *StackCredentialsRepo) ByHash(ctx context.Context, hash string) (*deploy.CredentialUse, error) {
	row, err := r.q.StackTokenByHash(ctx, hash)
	if err != nil {
		return nil, fmt.Errorf("find a stack's token: %w", notFoundIfNoRows(err))
	}
	rights, err := decodeRights(row.Rights)
	if err != nil {
		return nil, fmt.Errorf("read rights of stack %s: %w", row.StackID, err)
	}
	return &deploy.CredentialUse{
		Credential: deploy.Credential{StackID: row.StackID, ProjectID: row.ProjectID, GrantedBy: row.GrantedBy, Rights: rights, ConversationID: row.ConversationID},
		TokenID:    row.ID, StackName: row.StackName, WorkspaceID: row.WorkspaceID, LastUsedAt: unixPtrFromNull(row.LastUsedAt),
	}, nil
}

func (r *StackCredentialsRepo) Touch(ctx context.Context, tokenID string, at time.Time) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		return r.q.WithTx(tx).TouchStackToken(ctx, sqlcgen.TouchStackTokenParams{LastUsedAt: sql.NullInt64{Int64: at.Unix(), Valid: true}, ID: tokenID})
	})
}

func (r *StackCredentialsRepo) CountWrite(ctx context.Context, stackID string, at time.Time, most int) (bool, error) {
	under := false
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).CountStackWrite(ctx, sqlcgen.CountStackWriteParams{Day: at.Unix() / 86400, StackID: stackID, Cap: int64(most)})
		if err != nil {
			return fmt.Errorf("count a write of stack %s: %w", stackID, err)
		}
		under = n > 0
		return nil
	})
	return under, err
}

func decodeRights(raw string) ([]permissions.Action, error) {
	var out []permissions.Action
	err := json.Unmarshal([]byte(raw), &out)
	return out, err
}

// settleStackTokens ends what a deploy's end makes useless, in the write that ends it: a healthy deploy's containers have
// replaced every earlier one's, and a failed one's token goes while the serving deploy keeps its own.
func settleStackTokens(ctx context.Context, q *sqlcgen.Queries, deployID string, status deploy.Status) error {
	if status == deploy.StatusHealthy {
		return q.DeleteOtherStackTokens(ctx, deployID)
	}
	if status == deploy.StatusFailed {
		return q.DeleteStackTokenOfDeploy(ctx, deployID)
	}
	return nil
}
