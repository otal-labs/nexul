package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/auth"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/tenancy"
)

var _ auth.PasskeyStore = (*PasskeysRepo)(nil)

type PasskeysRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *PasskeysRepo) InsertPasskey(ctx context.Context, p *auth.Passkey, events ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).InsertPasskey(ctx, sqlcgen.InsertPasskeyParams{
			ID: p.ID, UserID: p.UserID, Name: p.Name, RpID: p.RPID, Credential: string(p.Credential), CreatedAt: p.CreatedAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("insert passkey: %w", classifyWriteErr(err))
		}
		return insertOutboxRows(ctx, tx, events)
	})
}

func (r *PasskeysRepo) GetPasskey(ctx context.Context, id string) (*auth.Passkey, error) {
	row, err := r.q.GetPasskey(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get passkey: %w", notFoundIfNoRows(err))
	}
	p := toPasskey(row)
	return &p, nil
}

func (r *PasskeysRepo) ListPasskeys(ctx context.Context, userID string) ([]auth.Passkey, error) {
	rows, err := r.q.ListPasskeysByUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list passkeys: %w", err)
	}
	out := make([]auth.Passkey, 0, len(rows))
	for _, row := range rows {
		out = append(out, toPasskey(row))
	}
	return out, nil
}

func (r *PasskeysRepo) UpdatePasskeyUse(ctx context.Context, id string, credential []byte, usedAt time.Time) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).UpdatePasskeyUse(ctx, sqlcgen.UpdatePasskeyUseParams{
			Credential: string(credential), LastUsedAt: sql.NullInt64{Int64: usedAt.Unix(), Valid: true}, ID: id,
		})
		return affectedOne(n, err, "update passkey "+id)
	})
}

func (r *PasskeysRepo) RenamePasskey(ctx context.Context, userID, id, name string) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).RenamePasskey(ctx, sqlcgen.RenamePasskeyParams{Name: name, ID: id, UserID: userID})
		return affectedOne(n, err, "rename passkey "+id)
	})
}

func (r *PasskeysRepo) DeletePasskey(ctx context.Context, userID, id string, events ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		return keepOwnerPasskey(ctx, q, addAnotherPasskey, func() error {
			n, err := q.DeletePasskey(ctx, sqlcgen.DeletePasskeyParams{ID: id, UserID: userID})
			if err := affectedOne(n, err, "delete passkey "+id); err != nil {
				return err
			}
			return insertOutboxRows(ctx, tx, events)
		})
	})
}

// What lets a refused change through. A new passkey only ever works on the domain the instance is on, so it never helps
// a move to another one.
const (
	addAnotherPasskey  = "add another one, or turn off Only single sign-on first"
	anotherOwnersNeeds = "another instance Owner needs one, or turn off Only single sign-on first"
	turnSwitchOffFirst = "turn off Only single sign-on first"
)

// keepOwnerPasskey runs change, and refuses it when it takes away the last passkey an instance Owner could sign in with
// while single sign-on is the only way in (ADR 0186): a provider that then breaks would lock everyone out. The stored
// switch counts even while a lapsed license has it off, since a renewed one turns it back on. wayOut ends the refusal.
func keepOwnerPasskey(ctx context.Context, q *sqlcgen.Queries, wayOut string, change func() error) error {
	only, err := q.CountSingleSignOnOnly(ctx)
	if err != nil {
		return fmt.Errorf("read the single sign-on switch: %w", err)
	}
	if only == 0 {
		return change()
	}
	before, err := workingOwnerPasskeys(ctx, q)
	if err != nil {
		return err
	}
	if err := change(); err != nil {
		return err
	}
	after, err := workingOwnerPasskeys(ctx, q)
	if err != nil {
		return err
	}
	if before > 0 && after == 0 {
		return fmt.Errorf("%w: single sign-on is the only way in, and this would leave no instance Owner with a passkey that works; %s", apperrs.ErrConflict, wayOut)
	}
	return nil
}

// needOwnerPasskey runs save, which stores the single sign-on settings, and refuses it when it turns the switch on with
// no passkey an instance Owner could sign in with: the use-case asked before the write, and a save made from an older
// read of the settings can turn it back on.
func needOwnerPasskey(ctx context.Context, q *sqlcgen.Queries, save func() error) error {
	before, err := q.CountSingleSignOnOnly(ctx)
	if err != nil {
		return fmt.Errorf("read the single sign-on switch: %w", err)
	}
	if err := save(); err != nil {
		return err
	}
	after, err := q.CountSingleSignOnOnly(ctx)
	if err != nil {
		return fmt.Errorf("read the single sign-on switch: %w", err)
	}
	if before > 0 || after == 0 {
		return nil
	}
	working, err := workingOwnerPasskeys(ctx, q)
	if err != nil {
		return err
	}
	if working == 0 {
		return fmt.Errorf("%w: this would make single sign-on the only way in while no instance Owner has a passkey that works; add one under Profile, Passkeys first", apperrs.ErrConflict)
	}
	return nil
}

// workingOwnerPasskeys counts the instance Owners' passkeys made for the domain the instance is on now.
func workingOwnerPasskeys(ctx context.Context, q *sqlcgen.Queries) (int64, error) {
	settings, err := q.GetSettings(ctx)
	if err != nil {
		return 0, fmt.Errorf("get settings: %w", err)
	}
	n, err := q.CountInstanceOwnerPasskeys(ctx, sqlcgen.CountInstanceOwnerPasskeysParams{
		WorkspaceID: tenancy.DefaultWorkspaceID, RpID: auth.PasskeyHost(settings.InstanceUrl),
	})
	if err != nil {
		return 0, fmt.Errorf("count instance owner passkeys: %w", err)
	}
	return n, nil
}

func affectedOne(n int64, err error, what string) error {
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	if n == 0 {
		return fmt.Errorf("%s: %w", what, apperrs.ErrNotFound)
	}
	return nil
}

func toPasskey(row sqlcgen.UserPasskey) auth.Passkey {
	p := auth.Passkey{
		ID: row.ID, UserID: row.UserID, Name: row.Name, RPID: row.RpID, Credential: []byte(row.Credential),
		CreatedAt: time.Unix(row.CreatedAt, 0).UTC(),
	}
	if row.LastUsedAt.Valid {
		p.LastUsedAt = optionalTime(row.LastUsedAt.Int64)
	}
	return p
}
