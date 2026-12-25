package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/githosts"
	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ githosts.Repo = (*GitHostsRepo)(nil)

// GitHostsRepo stores a workspace's git hosts, their tokens sealed with the instance key.
type GitHostsRepo struct {
	db     *sql.DB
	w      *Serializer
	q      *sqlcgen.Queries
	encKey []byte
}

// seal keeps "" as it is: no clone token.
func (r *GitHostsRepo) seal(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	sealed, err := crypto.Encrypt(r.encKey, []byte(plain))
	if err != nil {
		return "", fmt.Errorf("seal git host token: %w", err)
	}
	return sealed, nil
}

func (r *GitHostsRepo) open(sealed string) (string, error) {
	if sealed == "" {
		return "", nil
	}
	plain, err := crypto.Decrypt(r.encKey, sealed)
	if err != nil {
		return "", fmt.Errorf("open git host token: %w", err)
	}
	return string(plain), nil
}

func (r *GitHostsRepo) sealBoth(h *githosts.Host) (token, clone string, err error) {
	if token, err = r.seal(h.Token); err != nil {
		return "", "", err
	}
	clone, err = r.seal(h.CloneToken)
	return token, clone, err
}

// Create inserts h with evts in the same transaction.
func (r *GitHostsRepo) Create(ctx context.Context, h *githosts.Host, evts ...eventbus.OutboxEvent) error {
	token, clone, err := r.sealBoth(h)
	if err != nil {
		return err
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).CreateGitHost(ctx, sqlcgen.CreateGitHostParams{
			ID: h.ID, WorkspaceID: h.WorkspaceID, Key: h.Key, Kind: string(h.Kind), Address: h.Address, Version: h.Version, Account: h.Account,
			Token: token, CloneToken: clone, CaCert: h.CACert, ConnectedBy: h.ConnectedBy, CreatedAt: h.CreatedAt.Unix(), UpdatedAt: h.UpdatedAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("connect git host %s: %w", h.Key, classifyWriteErr(err))
		}
		return enqueueWorkspaceOutbox(ctx, tx, evts)
	})
}

// Update applies change to the stored row in the transaction that saves it, so two people's changes both stay.
func (r *GitHostsRepo) Update(ctx context.Context, id string, change func(*githosts.Host), evts ...eventbus.OutboxEvent) (*githosts.Host, error) {
	var h *githosts.Host
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		row, err := q.GetGitHost(ctx, id)
		if err != nil {
			return fmt.Errorf("get git host %s: %w", id, notFoundIfNoRows(err))
		}
		if h, err = r.toHost(row); err != nil {
			return err
		}
		change(h)
		if h.Token == "" {
			return fmt.Errorf("%w: %s needs its access token entered again", apperrs.ErrInvalid, h.Key)
		}
		token, clone, err := r.sealBoth(h)
		if err != nil {
			return err
		}
		if _, err := q.UpdateGitHost(ctx, sqlcgen.UpdateGitHostParams{
			Kind: string(h.Kind), Version: h.Version, Account: h.Account, Token: token, CloneToken: clone, CaCert: h.CACert,
			ConnectedBy: h.ConnectedBy, UpdatedAt: h.UpdatedAt.Unix(), ID: id,
		}); err != nil {
			return fmt.Errorf("update git host %s: %w", id, err)
		}
		return enqueueWorkspaceOutbox(ctx, tx, evts)
	})
	if err != nil {
		return nil, err
	}
	return h, nil
}

// Delete forgets the host; the repositories attached from it keep their rows.
func (r *GitHostsRepo) Delete(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).DeleteGitHost(ctx, id)
		if err := affectedOne(n, err, "disconnect git host %s", id); err != nil {
			return err
		}
		return enqueueWorkspaceOutbox(ctx, tx, evts)
	})
}

// Get reads one host with its tokens opened; both are empty when they were sealed under another auth secret, as after a
// restore without the old one, so it can be given new ones or disconnected.
func (r *GitHostsRepo) Get(ctx context.Context, id string) (*githosts.Host, error) {
	row, err := r.q.GetGitHost(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get git host %s: %w", id, notFoundIfNoRows(err))
	}
	return r.toHost(row)
}

// GetByKey reads a workspace's host by the name its repositories' owners carry, to call it: one whose tokens cannot be
// opened is an error, never called without one.
func (r *GitHostsRepo) GetByKey(ctx context.Context, workspaceID, key string) (*githosts.Host, error) {
	row, err := r.q.GetGitHostByKey(ctx, sqlcgen.GetGitHostByKeyParams{WorkspaceID: workspaceID, Key: key})
	if err != nil {
		return nil, fmt.Errorf("get git host %s: %w", key, notFoundIfNoRows(err))
	}
	h, err := r.toHost(row)
	if err == nil && h.Token == "" {
		return nil, fmt.Errorf("%w: the token of %s was sealed with another auth secret and can't be read; enter it again in Configuration → Git hosts", apperrs.ErrInvalid, key)
	}
	return h, err
}

// List reads a workspace's hosts in the order they were connected.
func (r *GitHostsRepo) List(ctx context.Context, workspaceID string) ([]*githosts.Host, error) {
	rows, err := r.q.ListGitHosts(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list git hosts of workspace %s: %w", workspaceID, err)
	}
	out := make([]*githosts.Host, 0, len(rows))
	for _, row := range rows {
		h, err := r.toHost(row)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, nil
}

// RepoCounts is how many repositories the workspace's projects attach from each host.
func (r *GitHostsRepo) RepoCounts(ctx context.Context, workspaceID string) (map[string]int, error) {
	rows, err := r.q.CountGitHostRepos(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("count git host repositories of workspace %s: %w", workspaceID, err)
	}
	out := make(map[string]int, len(rows))
	for _, row := range rows {
		out[row.GitHost] = int(row.Repositories)
	}
	return out, nil
}

func (r *GitHostsRepo) toHost(row sqlcgen.GitHost) (*githosts.Host, error) {
	token, err := r.open(row.Token)
	lost := errors.Is(err, crypto.ErrDecrypt)
	if err != nil && !lost {
		return nil, err
	}
	if lost {
		warnLost(context.Background(), row.Token, "the token of git host "+row.ID)
	}
	clone, err := r.open(row.CloneToken)
	if err != nil && !lost {
		return nil, err
	}
	return &githosts.Host{
		ID: row.ID, WorkspaceID: row.WorkspaceID, Key: row.Key, Kind: githosts.Kind(row.Kind), Address: row.Address, Token: token, CloneToken: clone,
		CACert: row.CaCert, Identity: githosts.Identity{Kind: githosts.Kind(row.Kind), Version: row.Version, Account: row.Account},
		ConnectedBy: row.ConnectedBy, CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC(),
	}, nil
}
