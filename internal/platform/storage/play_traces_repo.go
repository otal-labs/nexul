package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

// PlayTracesRepo stores whether finished play runs are sent to the log store as traces.
type PlayTracesRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

// Enabled reports whether an owner turned trace export on; it is off until then.
func (r *PlayTracesRepo) Enabled(ctx context.Context) (bool, error) {
	on, err := r.q.GetPlayTracesEnabled(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("get play traces setting: %w", err)
	}
	return on != 0, nil
}

// SetEnabled saves the choice and who made it.
func (r *PlayTracesRepo) SetEnabled(ctx context.Context, on bool, setBy string, at time.Time, ev eventbus.OutboxEvent) error {
	var v int64
	if on {
		v = 1
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).SetPlayTracesEnabled(ctx, sqlcgen.SetPlayTracesEnabledParams{Enabled: v, UpdatedBy: setBy, UpdatedAt: at.Unix()})
		if err != nil {
			return fmt.Errorf("set play traces setting: %w", err)
		}
		return insertOutboxRow(ctx, tx, ev.ID, ev.Topic, ev.Payload)
	})
}
