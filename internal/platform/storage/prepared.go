package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
)

// errWriteOutsideTx refuses a statement that changes rows on the store's own Queries.
var errWriteOutsideTx = errors.New("storage: a write must run in one of the serializer's transactions")

// reads is the pool as the store's own Queries see it: reads run on it, and a statement that changes rows is refused,
// so every write commits through the serializer, whose commit is what drops the access memo (ADR 0304).
type reads struct {
	*sql.DB
}

func (reads) ExecContext(context.Context, string, ...any) (sql.Result, error) {
	return nil, errWriteOutsideTx
}

// preparedReads runs each query through a statement prepared once per text and kept, so SQLite parses a hot read once
// per connection instead of on every call. Only static statements go through it, since every text it sees is kept.
type preparedReads struct {
	reads
	mu    sync.Mutex
	stmts map[string]*sql.Stmt
}

func newPreparedReads(db *sql.DB) *preparedReads {
	return &preparedReads{reads: reads{db}, stmts: map[string]*sql.Stmt{}}
}

func (p *preparedReads) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	stmt, err := p.stmt(ctx, query)
	if err != nil {
		return nil, err
	}
	return stmt.QueryContext(ctx, args...)
}

func (p *preparedReads) stmt(ctx context.Context, query string) (*sql.Stmt, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if stmt, ok := p.stmts[query]; ok {
		return stmt, nil
	}
	stmt, err := p.PrepareContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("prepare a read: %w", err)
	}
	p.stmts[query] = stmt
	return stmt, nil
}
