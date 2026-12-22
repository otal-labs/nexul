package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ deploy.PreviewSessionRepo = (*PreviewSessionsRepo)(nil)

// PreviewSessionsRepo backs deploy.PreviewSessionRepo: the preview_sessions table.
type PreviewSessionsRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *PreviewSessionsRepo) SavePreviewSession(ctx context.Context, s deploy.PreviewSession, now time.Time) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if err := q.PruneExpiredPreviewSessions(ctx, now.Unix()); err != nil {
			return fmt.Errorf("drop expired preview sessions: %w", err)
		}
		err := q.CreatePreviewSession(ctx, sqlcgen.CreatePreviewSessionParams{
			TokenHash: s.TokenHash, SessionID: s.SessionID, UserID: s.UserID, StackID: s.StackID, Host: s.Host, ExpiresAt: s.ExpiresAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("save preview session for stack %s: %w", s.StackID, classifyWriteErr(err))
		}
		return nil
	})
}

func (r *PreviewSessionsRepo) PreviewVisitor(ctx context.Context, tokenHash, host string, now time.Time) (userID, stackID string, err error) {
	row, err := r.q.GetPreviewVisitor(ctx, sqlcgen.GetPreviewVisitorParams{TokenHash: tokenHash, Host: host, Now: now.Unix()})
	if err != nil {
		return "", "", fmt.Errorf("find preview visitor: %w", notFoundIfNoRows(err))
	}
	return row.UserID, row.StackID, nil
}
