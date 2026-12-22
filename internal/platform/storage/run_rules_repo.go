package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/pairing"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/platform/toolrules"
	"github.com/otal-labs/nexul/internal/plays"
)

var _ plays.RuleRepo = (*RunRulesRepo)(nil)

// RunRulesRepo stores the rules for agents.
type RunRulesRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func toRunRule(row sqlcgen.RunRule) plays.RunRule {
	return plays.RunRule{
		Rule:        toolrules.Rule{ID: row.ID, Kind: toolrules.Kind(row.Kind), Pattern: row.Pattern},
		WorkspaceID: row.WorkspaceID, ProjectID: row.ProjectID.String, CreatedBy: row.CreatedBy, CreatedAt: time.Unix(row.CreatedAt, 0).UTC(),
	}
}

func (r *RunRulesRepo) ListRunRules(ctx context.Context, workspaceID string) ([]plays.RunRule, error) {
	rows, err := r.q.ListRunRules(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list run rules of workspace %s: %w", workspaceID, err)
	}
	out := make([]plays.RunRule, 0, len(rows))
	for _, row := range rows {
		out = append(out, toRunRule(row))
	}
	return out, nil
}

func (r *RunRulesRepo) GetRunRule(ctx context.Context, id string) (plays.RunRule, error) {
	row, err := r.q.GetRunRule(ctx, id)
	if err != nil {
		return plays.RunRule{}, fmt.Errorf("get run rule %s: %w", id, notFoundIfNoRows(err))
	}
	return toRunRule(row), nil
}

func (r *RunRulesRepo) AddRunRule(ctx context.Context, rule plays.RunRule, evt eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).InsertRunRule(ctx, sqlcgen.InsertRunRuleParams{
			ID: rule.ID, WorkspaceID: rule.WorkspaceID, ProjectID: sql.NullString{String: rule.ProjectID, Valid: rule.ProjectID != ""},
			Kind: string(rule.Kind), Pattern: rule.Pattern, CreatedBy: rule.CreatedBy, CreatedAt: rule.CreatedAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("add run rule %s: %w", rule.ID, classifyWriteErr(err))
		}
		return insertOutboxRow(ctx, tx, evt.ID, evt.Topic, evt.Payload)
	})
}

func (r *RunRulesRepo) RemoveRunRule(ctx context.Context, id string, evt eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).DeleteRunRule(ctx, id)
		if err != nil {
			return fmt.Errorf("remove run rule %s: %w", id, classifyWriteErr(err))
		}
		if n == 0 {
			return fmt.Errorf("remove run rule %s: %w", id, apperrs.ErrNotFound)
		}
		return insertOutboxRow(ctx, tx, evt.ID, evt.Topic, evt.Payload)
	})
}

// AddRunHold records that a session on computerID is held to rules (ADR 0510).
func (r *PairingRepo) AddRunHold(ctx context.Context, computerID, session string, at time.Time) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).PutRunHold(ctx, sqlcgen.PutRunHoldParams{ComputerID: computerID, SessionID: session, HeldAt: at.Unix()}); err != nil {
			return fmt.Errorf("hold session %s: %w", session, classifyWriteErr(err))
		}
		return nil
	})
}

func (r *PairingRepo) DeleteRunHold(ctx context.Context, computerID, session string) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).DeleteRunHold(ctx, sqlcgen.DeleteRunHoldParams{ComputerID: computerID, SessionID: session}); err != nil {
			return fmt.Errorf("forget the hold on session %s: %w", session, classifyWriteErr(err))
		}
		return nil
	})
}

func (r *PairingRepo) HasRunHold(ctx context.Context, computerID, session string) (bool, error) {
	n, err := r.q.CountRunHold(ctx, sqlcgen.CountRunHoldParams{ComputerID: computerID, SessionID: session})
	if err != nil {
		return false, fmt.Errorf("read the hold on session %s: %w", session, err)
	}
	return n > 0, nil
}

func (r *PairingRepo) EndRunHold(ctx context.Context, computerID, session string) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).EndRunHold(ctx, sqlcgen.EndRunHoldParams{ComputerID: computerID, SessionID: session}); err != nil {
			return fmt.Errorf("end the hold on session %s: %w", session, classifyWriteErr(err))
		}
		return nil
	})
}

func (r *PairingRepo) ListRunHolds(ctx context.Context, computerID string) ([]pairing.RunHold, error) {
	rows, err := r.q.ListRunHolds(ctx, computerID)
	if err != nil {
		return nil, fmt.Errorf("list the held sessions of computer %s: %w", computerID, err)
	}
	out := make([]pairing.RunHold, 0, len(rows))
	for _, row := range rows {
		out = append(out, pairing.RunHold{Session: row.SessionID, HeldAt: time.Unix(row.HeldAt, 0).UTC(), Ended: row.Ended != 0})
	}
	return out, nil
}
