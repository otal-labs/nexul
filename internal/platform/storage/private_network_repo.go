package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

// PrivateNetworkRepo stores whether outbound posts a person aims may reach a private network or this host (ADR 0306).
type PrivateNetworkRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

// PrivateTargets reports the Owner's choice; a database without the row allows none.
func (r *PrivateNetworkRepo) PrivateTargets(ctx context.Context) (bool, error) {
	on, err := r.q.GetPrivateNetworkTargets(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("get private network setting: %w", err)
	}
	return on != 0, nil
}

// SetPrivateTargets saves the choice and who made it.
func (r *PrivateNetworkRepo) SetPrivateTargets(ctx context.Context, on bool, by string, at time.Time) error {
	var v int64
	if on {
		v = 1
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).SetPrivateNetworkTargets(ctx, sqlcgen.SetPrivateNetworkTargetsParams{Enabled: v, UpdatedBy: by, UpdatedAt: at.Unix()}); err != nil {
			return fmt.Errorf("set private network setting: %w", err)
		}
		return nil
	})
}
