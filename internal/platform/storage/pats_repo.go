package storage

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ auth.PATStore = (*PATsRepo)(nil)

// PATsRepo persists only the SHA-256 hash of a token, never the raw value, so a leaked DB dump cannot be replayed.
type PATsRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *PATsRepo) Create(ctx context.Context, p *auth.PersonalAccessToken, evts ...eventbus.OutboxEvent) error {
	ask, err := askToolsJSON(p.AskTools)
	if err != nil {
		return err
	}
	projects, err := askToolsJSON(p.ProjectIDs)
	if err != nil {
		return err
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).CreatePAT(ctx, sqlcgen.CreatePATParams{
			ID:             p.ID,
			UserID:         p.UserID,
			Name:           p.Name,
			TokenHash:      p.TokenHash,
			Prefix:         p.Prefix,
			CreatedAt:      p.CreatedAt.Unix(),
			ComputerID:     p.ComputerID,
			OauthClientID:  p.OAuthClientID,
			RefreshHash:    sql.NullString{String: p.RefreshHash, Valid: p.RefreshHash != ""},
			ExpiresAt:      nullUnixPtr(p.ExpiresAt),
			Toolset:        cmp.Or(string(p.Toolset), string(mcptool.ToolsetFull)),
			AskTools:       ask,
			ProjectIds:     projects,
			RunComputerID:  p.RunComputerID,
			RunTrailID:     p.RunTrailID,
			WritesMemories: boolToInt(p.WritesMemories),
		})
		if err != nil {
			return fmt.Errorf("insert pat %s: %w", p.ID, classifyWriteErr(err))
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *PATsRepo) GetActiveForComputer(ctx context.Context, userID, computerID string) (*auth.PersonalAccessToken, error) {
	row, err := r.q.GetActiveComputerPAT(ctx, sqlcgen.GetActiveComputerPATParams{UserID: userID, ComputerID: computerID})
	if err != nil {
		return nil, fmt.Errorf("get active pat for computer %s: %w", computerID, notFoundIfNoRows(err))
	}
	return toPAT(row)
}

func (r *PATsRepo) GetNewestForComputer(ctx context.Context, userID, computerID string) (*auth.PersonalAccessToken, error) {
	row, err := r.q.GetNewestComputerPAT(ctx, sqlcgen.GetNewestComputerPATParams{UserID: userID, ComputerID: computerID})
	if err != nil {
		return nil, fmt.Errorf("get newest pat for computer %s: %w", computerID, notFoundIfNoRows(err))
	}
	return toPAT(row)
}

func (r *PATsRepo) GetByHash(ctx context.Context, hash string) (*auth.PersonalAccessToken, error) {
	row, err := r.q.GetPATByHash(ctx, hash)
	if err != nil {
		return nil, fmt.Errorf("get pat: %w", notFoundIfNoRows(err))
	}
	return toPAT(row)
}

func (r *PATsRepo) ListActiveRun(ctx context.Context) ([]auth.PersonalAccessToken, error) {
	rows, err := r.q.ListActiveRunPATs(ctx)
	if err != nil {
		return nil, fmt.Errorf("list run pats: %w", err)
	}
	out := make([]auth.PersonalAccessToken, 0, len(rows))
	for _, row := range rows {
		p, err := toPAT(row)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, nil
}

func (r *PATsRepo) RunOnThread(ctx context.Context, computerID, thread string) (bool, error) {
	on, err := r.q.RunTokenOnThread(ctx, sqlcgen.RunTokenOnThreadParams{Thread: thread, ComputerID: computerID})
	if err != nil {
		return false, fmt.Errorf("look for a run on a thread of computer %s: %w", computerID, err)
	}
	return on, nil
}

func (r *PATsRepo) ListByUser(ctx context.Context, userID string) ([]auth.PersonalAccessToken, error) {
	rows, err := r.q.ListPATsByUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list pats: %w", err)
	}
	out := make([]auth.PersonalAccessToken, 0, len(rows))
	for _, row := range rows {
		p, err := toPAT(row)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, nil
}

func (r *PATsRepo) Revoke(ctx context.Context, id, userID string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).RevokePAT(ctx, sqlcgen.RevokePATParams{
			RevokedAt: nullUnixNow(), ID: id, UserID: userID,
		})
		if err := affectedOne(n, err, "revoke pat %s", id); err != nil {
			return err
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *PATsRepo) TouchLastUsed(ctx context.Context, id string) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).TouchPATLastUsed(ctx, sqlcgen.TouchPATLastUsedParams{
			LastUsedAt: nullUnixNow(), ID: id,
		})
		if err != nil {
			return fmt.Errorf("touch pat %s: %w", id, err)
		}
		return nil
	})
}

func (r *PATsRepo) RotateByRefresh(ctx context.Context, oldRefreshHash, clientID string, expiresAfter time.Time, next auth.PersonalAccessToken) (*auth.PersonalAccessToken, error) {
	var out *auth.PersonalAccessToken
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		row, err := r.q.WithTx(tx).RotatePATByRefresh(ctx, sqlcgen.RotatePATByRefreshParams{
			TokenHash:      next.TokenHash,
			RefreshHash:    sql.NullString{String: next.RefreshHash, Valid: next.RefreshHash != ""},
			ExpiresAt:      nullUnixPtr(next.ExpiresAt),
			Prefix:         next.Prefix,
			OldRefreshHash: sql.NullString{String: oldRefreshHash, Valid: true},
			OauthClientID:  clientID,
			ExpiresAfter:   sql.NullInt64{Int64: expiresAfter.Unix(), Valid: true},
		})
		if err != nil {
			return fmt.Errorf("rotate grant: %w", notFoundIfNoRows(err))
		}
		out, err = toPAT(row)
		return err
	})
	return out, err
}

func (r *PATsRepo) GetByPreviousRefresh(ctx context.Context, hash string) (*auth.PersonalAccessToken, error) {
	row, err := r.q.GetPATByPreviousRefresh(ctx, sql.NullString{String: hash, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("get grant by previous refresh: %w", notFoundIfNoRows(err))
	}
	return toPAT(row)
}

func (r *PATsRepo) SetAskTools(ctx context.Context, id, userID string, tools []string, evts ...eventbus.OutboxEvent) error {
	ask, err := askToolsJSON(tools)
	if err != nil {
		return err
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).SetPATAskTools(ctx, sqlcgen.SetPATAskToolsParams{AskTools: ask, ID: id, UserID: userID})
		if err := affectedOne(n, err, "set ask tools of pat %s", id); err != nil {
			return err
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *PATsRepo) SetProjects(ctx context.Context, id, userID string, projectIDs []string, evts ...eventbus.OutboxEvent) error {
	projects, err := askToolsJSON(projectIDs)
	if err != nil {
		return err
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).SetPATProjects(ctx, sqlcgen.SetPATProjectsParams{ProjectIds: projects, ID: id, UserID: userID})
		if err := affectedOne(n, err, "set projects of pat %s", id); err != nil {
			return err
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *PATsRepo) RunAskTools(ctx context.Context, userID string) ([]string, error) {
	lists, err := r.q.ListRunAskTools(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list ask tools of %s: %w", userID, err)
	}
	var out []string
	for _, l := range lists {
		var tools []string
		if err := json.Unmarshal([]byte(l), &tools); err != nil {
			return nil, fmt.Errorf("decode ask tools of %s: %w", userID, err)
		}
		out = append(out, tools...)
	}
	return out, nil
}

func askToolsJSON(tools []string) (string, error) {
	if tools == nil {
		tools = []string{}
	}
	b, err := json.Marshal(tools)
	if err != nil {
		return "", fmt.Errorf("encode ask tools: %w", err)
	}
	return string(b), nil
}

func toPAT(row sqlcgen.PersonalAccessToken) (*auth.PersonalAccessToken, error) {
	p := &auth.PersonalAccessToken{
		ID:             row.ID,
		UserID:         row.UserID,
		Name:           row.Name,
		TokenHash:      row.TokenHash,
		Prefix:         row.Prefix,
		CreatedAt:      time.Unix(row.CreatedAt, 0).UTC(),
		ComputerID:     row.ComputerID,
		OAuthClientID:  row.OauthClientID,
		RefreshHash:    row.RefreshHash.String,
		Toolset:        mcptool.Toolset(row.Toolset),
		RunComputerID:  row.RunComputerID,
		RunTrailID:     row.RunTrailID,
		WritesMemories: row.WritesMemories != 0,
	}
	// An unreadable list refuses the token rather than letting it skip its gate.
	if err := json.Unmarshal([]byte(row.AskTools), &p.AskTools); err != nil {
		return nil, fmt.Errorf("decode ask tools of pat %s: %w", row.ID, err)
	}
	// Likewise an unreadable scope refuses the token rather than letting it reach every project.
	if err := json.Unmarshal([]byte(row.ProjectIds), &p.ProjectIDs); err != nil {
		return nil, fmt.Errorf("decode projects of pat %s: %w", row.ID, err)
	}
	if row.ExpiresAt.Valid {
		t := time.Unix(row.ExpiresAt.Int64, 0).UTC()
		p.ExpiresAt = &t
	}
	if row.LastUsedAt.Valid {
		t := time.Unix(row.LastUsedAt.Int64, 0).UTC()
		p.LastUsedAt = &t
	}
	if row.RevokedAt.Valid {
		t := time.Unix(row.RevokedAt.Int64, 0).UTC()
		p.RevokedAt = &t
	}
	return p, nil
}
