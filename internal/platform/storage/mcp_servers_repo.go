package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/redact"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/toolservers"
)

var _ toolservers.Repo = (*MCPServersRepo)(nil)

// maxCallsPerRun bounds what one run's page keeps and shows; the audit log has every call.
const maxCallsPerRun = 500

// MCPServersRepo stores outside MCP servers, their address and key sealed, and which play lists which (ADR 0530).
type MCPServersRepo struct {
	db     *sql.DB
	w      *Serializer
	q      *sqlcgen.Queries
	encKey []byte
}

func (r *MCPServersRepo) seal(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	sealed, err := crypto.Encrypt(r.encKey, []byte(plain))
	if err != nil {
		return "", fmt.Errorf("seal an MCP server's secret: %w", err)
	}
	return sealed, nil
}

func (r *MCPServersRepo) open(sealed string) (string, error) {
	if sealed == "" {
		return "", nil
	}
	plain, err := crypto.Decrypt(r.encKey, sealed)
	if err != nil {
		return "", fmt.Errorf("open an MCP server's secret: %w", err)
	}
	return string(plain), nil
}

// sealAddress and openAddress teach the masker only the parts of an address that can be a key: the rest, such as /api/v1/mcp,
// stands in ordinary links too.
func (r *MCPServersRepo) sealAddress(address string) (string, error) {
	sealed, err := crypto.Seal(r.encKey, []byte(address))
	if err != nil {
		return "", fmt.Errorf("seal an MCP server's address: %w", err)
	}
	redact.LearnAddress(address)
	return sealed, nil
}

func (r *MCPServersRepo) openAddress(sealed string) (string, error) {
	if sealed == "" {
		return "", nil
	}
	address, err := crypto.Open(r.encKey, sealed)
	if err != nil {
		return "", fmt.Errorf("open an MCP server's address: %w", err)
	}
	redact.LearnAddress(string(address))
	return string(address), nil
}

func (r *MCPServersRepo) sealSignIn(s *toolservers.Server) (string, error) {
	if s.SignIn == nil {
		return "", nil
	}
	raw, err := json.Marshal(s.SignIn)
	if err != nil {
		return "", fmt.Errorf("encode the sign-in of MCP server %s: %w", s.ID, err)
	}
	return r.seal(string(raw))
}

func (r *MCPServersRepo) openSignIn(row sqlcgen.McpServer) (*toolservers.SignIn, error) {
	raw, err := r.open(row.SignInSecret)
	if err != nil || raw == "" {
		return nil, err
	}
	in := &toolservers.SignIn{}
	if err := json.Unmarshal([]byte(raw), in); err != nil {
		return nil, fmt.Errorf("decode the sign-in of MCP server %s: %w", row.ID, err)
	}
	return in, nil
}

// Create implements toolservers.Repo.
func (r *MCPServersRepo) Create(ctx context.Context, s *toolservers.Server, evts ...eventbus.OutboxEvent) error {
	sealedURL, err := r.sealAddress(s.URL)
	if err != nil {
		return err
	}
	key, err := r.seal(s.Key)
	if err != nil {
		return err
	}
	signIn, err := r.sealSignIn(s)
	if err != nil {
		return err
	}
	tools, err := json.Marshal(s.Tools)
	if err != nil {
		return fmt.Errorf("encode the tools of %s: %w", s.Name, err)
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		n, err := q.CountMCPServers(ctx, s.WorkspaceID)
		if err != nil {
			return fmt.Errorf("count MCP servers: %w", err)
		}
		if n >= toolservers.MaxServers {
			return fmt.Errorf("%w: a workspace keeps at most %d MCP servers", apperrs.ErrConflict, toolservers.MaxServers)
		}
		err = classifyWriteErr(q.CreateMCPServer(ctx, sqlcgen.CreateMCPServerParams{
			ID: s.ID, WorkspaceID: s.WorkspaceID, Name: s.Name, Url: sealedURL, Header: s.Header, Secret: key, Enabled: boolToInt(s.Enabled),
			Tools: string(tools), LeftOut: int64(s.LeftOut), LastError: s.LastError, CheckedAt: s.CheckedAt.Unix(), AddedBy: s.AddedBy,
			CreatedAt: s.CreatedAt.Unix(), UpdatedAt: s.UpdatedAt.Unix(), SignInSecret: signIn,
		}))
		if errors.Is(err, apperrs.ErrConflict) {
			return fmt.Errorf("%w: this workspace already has an MCP server named %s", apperrs.ErrConflict, s.Name)
		}
		if err != nil {
			return fmt.Errorf("create MCP server: %w", err)
		}
		return enqueueWorkspaceOutbox(ctx, tx, evts)
	})
}

// Update implements toolservers.Repo.
func (r *MCPServersRepo) Update(ctx context.Context, id string, change func(*toolservers.Server) error, evts ...eventbus.OutboxEvent) (*toolservers.Server, error) {
	var s *toolservers.Server
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		row, err := q.GetMCPServer(ctx, id)
		if err != nil {
			return fmt.Errorf("get MCP server %s: %w", id, notFoundIfNoRows(err))
		}
		if s, err = r.toServer(row); err != nil {
			return err
		}
		if s.Lost {
			return fmt.Errorf("%w: %s can't be changed, since its address or key can no longer be read; remove it and add it again", apperrs.ErrConflict, s.Name)
		}
		if err := change(s); err != nil {
			return err
		}
		key, err := r.seal(s.Key)
		if err != nil {
			return err
		}
		signIn, err := r.sealSignIn(s)
		if err != nil {
			return err
		}
		tools, err := json.Marshal(s.Tools)
		if err != nil {
			return fmt.Errorf("encode the tools of %s: %w", s.Name, err)
		}
		if _, err := q.UpdateMCPServer(ctx, sqlcgen.UpdateMCPServerParams{
			Secret: key, Enabled: boolToInt(s.Enabled), Tools: string(tools), LeftOut: int64(s.LeftOut), LastError: s.LastError,
			CheckedAt: s.CheckedAt.Unix(), UpdatedAt: s.UpdatedAt.Unix(), SignInSecret: signIn, SignedInBy: s.SignedInBy, SignedInAt: s.SignedInAt.Unix(), ID: s.ID,
		}); err != nil {
			return fmt.Errorf("update MCP server %s: %w", id, err)
		}
		return enqueueWorkspaceOutbox(ctx, tx, evts)
	})
	if err != nil {
		return nil, err
	}
	return s, r.withPeople(ctx, s)
}

// Delete implements toolservers.Repo; the plays that listed it keep its name.
func (r *MCPServersRepo) Delete(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).DeleteMCPServer(ctx, id)
		if err != nil {
			return fmt.Errorf("delete MCP server %s: %w", id, err)
		}
		if n == 0 {
			return fmt.Errorf("MCP server %s: %w", id, apperrs.ErrNotFound)
		}
		return enqueueWorkspaceOutbox(ctx, tx, evts)
	})
}

// Get implements toolservers.Repo.
func (r *MCPServersRepo) Get(ctx context.Context, id string) (*toolservers.Server, error) {
	row, err := r.q.GetMCPServer(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get MCP server %s: %w", id, notFoundIfNoRows(err))
	}
	s, err := r.toServer(row)
	if err != nil {
		return nil, err
	}
	return s, r.withPeople(ctx, s)
}

// List implements toolservers.Repo.
func (r *MCPServersRepo) List(ctx context.Context, workspaceID string) ([]*toolservers.Server, error) {
	rows, err := r.q.ListMCPServers(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list the MCP servers of %s: %w", workspaceID, err)
	}
	return r.toServers(ctx, rows)
}

// ListOfRun implements toolservers.Repo.
func (r *MCPServersRepo) ListOfRun(ctx context.Context, trailID string) ([]*toolservers.Server, error) {
	rows, err := r.q.ListMCPServersOfRun(ctx, trailID)
	if err != nil {
		return nil, fmt.Errorf("list the MCP servers of run %s: %w", trailID, err)
	}
	return r.toServers(ctx, rows)
}

// ListOfPlay implements toolservers.Repo.
func (r *MCPServersRepo) ListOfPlay(ctx context.Context, playID string) ([]*toolservers.Server, error) {
	rows, err := r.q.ListMCPServersByPlay(ctx, playID)
	if err != nil {
		return nil, fmt.Errorf("list the MCP servers play %s uses: %w", playID, err)
	}
	return r.toServers(ctx, rows)
}

// Ticks implements toolservers.Repo.
func (r *MCPServersRepo) Ticks(ctx context.Context, workspaceID string) ([]toolservers.Tick, error) {
	rows, err := r.q.ListPlayMCPServers(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list the plays using MCP servers in %s: %w", workspaceID, err)
	}
	return toTicks(rows), nil
}

// TicksOfPlay implements toolservers.Repo.
func (r *MCPServersRepo) TicksOfPlay(ctx context.Context, playID string) ([]toolservers.Tick, error) {
	rows, err := r.q.ListMCPServersOfPlay(ctx, playID)
	if err != nil {
		return nil, fmt.Errorf("list the MCP servers of play %s: %w", playID, err)
	}
	return toTicks(rows), nil
}

// SetTicks implements toolservers.Repo.
func (r *MCPServersRepo) SetTicks(ctx context.Context, playID string, ticks []toolservers.Tick, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if err := q.ClearPlayMCPServers(ctx, playID); err != nil {
			return fmt.Errorf("clear the MCP servers of play %s: %w", playID, err)
		}
		for _, t := range ticks {
			if err := q.AddPlayMCPServer(ctx, sqlcgen.AddPlayMCPServerParams{PlayID: playID, ServerID: t.ServerID, ServerName: t.Name}); err != nil {
				return fmt.Errorf("add MCP server %s to play %s: %w", t.ServerID, playID, classifyWriteErr(err))
			}
		}
		return enqueueWorkspaceOutbox(ctx, tx, evts)
	})
}

// RecordCall implements toolservers.Repo.
func (r *MCPServersRepo) RecordCall(ctx context.Context, trailID string, c toolservers.Call) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		return r.q.WithTx(tx).RecordMCPCall(ctx, sqlcgen.RecordMCPCallParams{
			TrailID: trailID, ServerName: c.Server, Tool: c.Tool, Outcome: string(c.Outcome), DurationMs: c.DurationMS, CalledAt: c.At.Unix(), Most: maxCallsPerRun,
		})
	})
}

// Calls implements toolservers.Repo.
func (r *MCPServersRepo) Calls(ctx context.Context, trailID string) ([]toolservers.Call, error) {
	rows, err := r.q.ListMCPCalls(ctx, sqlcgen.ListMCPCallsParams{TrailID: trailID, Limit: maxCallsPerRun})
	if err != nil {
		return nil, fmt.Errorf("list the outside calls of run %s: %w", trailID, err)
	}
	out := make([]toolservers.Call, 0, len(rows))
	for _, c := range rows {
		out = append(out, toolservers.Call{Server: c.ServerName, Tool: c.Tool, Outcome: toolservers.Outcome(c.Outcome), DurationMS: c.DurationMs, At: time.Unix(c.CalledAt, 0).UTC()})
	}
	return out, nil
}

func toTicks(rows []sqlcgen.PlayMcpServer) []toolservers.Tick {
	out := make([]toolservers.Tick, 0, len(rows))
	for _, t := range rows {
		out = append(out, toolservers.Tick{PlayID: t.PlayID, ServerID: t.ServerID, Name: t.ServerName})
	}
	return out
}

func (r *MCPServersRepo) toServers(ctx context.Context, rows []sqlcgen.McpServer) ([]*toolservers.Server, error) {
	out := make([]*toolservers.Server, 0, len(rows))
	for _, row := range rows {
		s, err := r.toServer(row)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, r.withPeople(ctx, out...)
}

// withPeople fills in who each server's sign-in acts as and whether they still may use the workspace, in one read.
func (r *MCPServersRepo) withPeople(ctx context.Context, servers ...*toolservers.Server) error {
	var ids []string
	for _, s := range servers {
		if s.SignIn != nil && s.SignIn.Grant != nil {
			ids = append(ids, s.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := r.q.ListMCPServerPeople(ctx, ids)
	if err != nil {
		return fmt.Errorf("read who signed in to MCP servers: %w", err)
	}
	people := make(map[string]sqlcgen.ListMCPServerPeopleRow, len(rows))
	for _, p := range rows {
		people[p.ID] = p
	}
	for _, s := range servers {
		if s.SignIn != nil && s.SignIn.Grant != nil {
			s.SignedInName, s.SignedInGone = people[s.ID].Name, people[s.ID].Here == 0
		}
	}
	return nil
}

func (r *MCPServersRepo) toServer(row sqlcgen.McpServer) (*toolservers.Server, error) {
	address, addressErr := r.openAddress(row.Url)
	key, keyErr := r.open(row.Secret)
	signIn, signInErr := r.openSignIn(row)
	err := errors.Join(addressErr, keyErr, signInErr)
	lost := errors.Is(err, crypto.ErrDecrypt)
	if err != nil && !lost {
		return nil, err
	}
	if lost {
		warnLost(context.Background(), row.Url+row.Secret+row.SignInSecret, "what is stored for MCP server "+row.ID)
	}
	var tools []toolservers.Tool
	if err := json.Unmarshal([]byte(row.Tools), &tools); err != nil {
		return nil, fmt.Errorf("decode the tools of MCP server %s: %w", row.ID, err)
	}
	return &toolservers.Server{
		ID: row.ID, WorkspaceID: row.WorkspaceID, Name: row.Name, URL: address, Header: row.Header, Key: key, Enabled: row.Enabled != 0, Tools: tools, Lost: lost,
		LeftOut: int(row.LeftOut), LastError: row.LastError, CheckedAt: time.Unix(row.CheckedAt, 0).UTC(), AddedBy: row.AddedBy,
		CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC(),
		SignIn: signIn, SignedInBy: row.SignedInBy, SignedInAt: time.Unix(row.SignedInAt, 0).UTC(),
	}, nil
}
