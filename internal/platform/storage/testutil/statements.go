package testutil

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"sync"
	"sync/atomic"

	"modernc.org/sqlite"
)

// Statements counts what reaches the driver, so a guard can pin a query count, how many values a query binds, or how
// many rows the queries handed back.
type Statements struct {
	only    atomic.Bool
	n       atomic.Int64
	rows    atomic.Int64
	bytes   atomic.Int64
	maxArgs atomic.Int64
	failAt  atomic.Int64
	mu      sync.Mutex
	last    string
	texts   []string
	args    []any
	calls   []Call
}

// Call is one statement with the values it bound.
type Call struct {
	Text string
	Args []any
}

// Calls is every statement since the last Reset with its arguments, ready to run again under EXPLAIN QUERY PLAN.
func (s *Statements) Calls() []Call {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Call(nil), s.calls...)
}

// Count is how many statements ran since the last Reset.
func (s *Statements) Count() int64 { return s.n.Load() }

// Rows is how many rows the driver handed back since the last Reset, across every statement.
func (s *Statements) Rows() int64 { return s.rows.Load() }

// Bytes is how many bytes of text and blobs those rows carried.
func (s *Statements) Bytes() int64 { return s.bytes.Load() }

// MaxArgs is the most values one statement bound since the last Reset.
func (s *Statements) MaxArgs() int64 { return s.maxArgs.Load() }

// Last is the newest statement's text and arguments, ready to run again, such as under EXPLAIN QUERY PLAN.
func (s *Statements) Last() (string, []any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last, s.args
}

// Texts is every statement's text since the last Reset, in the order they ran.
func (s *Statements) Texts() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.texts...)
}

// ErrStatement is what a statement picked by FailAt answers.
var ErrStatement = errors.New("disk I/O error")

// FailAt starts the count over and makes the nth statement from here fail; 0 lets every one through again.
func (s *Statements) FailAt(n int64) {
	s.Reset()
	s.failAt.Store(n)
}

// Reset starts the count over.
func (s *Statements) Reset() {
	s.mu.Lock()
	s.texts, s.calls = nil, nil
	s.mu.Unlock()
	s.n.Store(0)
	s.rows.Store(0)
	s.bytes.Store(0)
	s.maxArgs.Store(0)
}

func (s *Statements) record(query string, args []driver.NamedValue) error {
	nth := s.n.Add(1)
	s.mu.Lock()
	s.texts = append(s.texts, query)
	s.last, s.args = query, make([]any, len(args))
	for i, a := range args {
		s.args[i] = a.Value
	}
	s.calls = append(s.calls, Call{Text: query, Args: s.args})
	s.mu.Unlock()
	for {
		cur := s.maxArgs.Load()
		if int64(len(args)) <= cur || s.maxArgs.CompareAndSwap(cur, int64(len(args))) {
			break
		}
	}
	if nth == s.failAt.Load() {
		return ErrStatement
	}
	return nil
}

type countedKey struct{}

// Counted marks ctx for a Statements told CountOnly.
func Counted(ctx context.Context) context.Context { return context.WithValue(ctx, countedKey{}, true) }

// CountOnly counts nothing but statements run under a Counted context, so a server's background loops add none.
func (s *Statements) CountOnly() { s.only.Store(true) }

// of is where a statement run under ctx is counted: s, or nowhere anyone reads.
func (s *Statements) of(ctx context.Context) *Statements {
	if s.only.Load() && ctx.Value(countedKey{}) == nil {
		return &Statements{}
	}
	return s
}

// OpenCounted opens a database through inner, recording every statement it runs.
func OpenCounted(inner driver.Connector) (*sql.DB, *Statements) {
	st := &Statements{}
	return sql.OpenDB(countingConnector{inner, st}), st
}

type countingConnector struct {
	inner driver.Connector
	st    *Statements
}

func (c countingConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.inner.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return countingConn{conn, c.st}, nil
}

func (c countingConnector) Driver() driver.Driver { return c.inner.Driver() }

type countingConn struct {
	driver.Conn
	st *Statements
}

func (c countingConn) QueryContext(ctx context.Context, q string, a []driver.NamedValue) (driver.Rows, error) {
	st := c.st.of(ctx)
	if err := st.record(q, a); err != nil {
		return nil, err
	}
	rows, err := c.Conn.(driver.QueryerContext).QueryContext(ctx, q, a)
	if err != nil {
		return nil, err
	}
	return countingRows{rows, st}, nil
}

func (c countingConn) ExecContext(ctx context.Context, q string, a []driver.NamedValue) (driver.Result, error) {
	if err := c.st.of(ctx).record(q, a); err != nil {
		return nil, err
	}
	return c.Conn.(driver.ExecerContext).ExecContext(ctx, q, a)
}

// RegisterPreUpdateHook passes the storage serializer's write tracking through to the driver connection.
func (c countingConn) RegisterPreUpdateHook(fn sqlite.PreUpdateHookFn) {
	c.Conn.(sqlite.HookRegisterer).RegisterPreUpdateHook(fn)
}

func (c countingConn) BeginTx(ctx context.Context, o driver.TxOptions) (driver.Tx, error) {
	return c.Conn.(driver.ConnBeginTx).BeginTx(ctx, o)
}

func (c countingConn) PrepareContext(ctx context.Context, q string) (driver.Stmt, error) {
	stmt, err := c.Conn.(driver.ConnPrepareContext).PrepareContext(ctx, q)
	if err != nil {
		return nil, err
	}
	return countingStmt{stmt, q, c.st}, nil
}

// countingStmt records a prepared statement each time it runs, as a statement run directly is.
type countingStmt struct {
	driver.Stmt
	q  string
	st *Statements
}

func (s countingStmt) QueryContext(ctx context.Context, a []driver.NamedValue) (driver.Rows, error) {
	st := s.st.of(ctx)
	if err := st.record(s.q, a); err != nil {
		return nil, err
	}
	rows, err := s.Stmt.(driver.StmtQueryContext).QueryContext(ctx, a)
	if err != nil {
		return nil, err
	}
	return countingRows{rows, st}, nil
}

func (s countingStmt) ExecContext(ctx context.Context, a []driver.NamedValue) (driver.Result, error) {
	if err := s.st.of(ctx).record(s.q, a); err != nil {
		return nil, err
	}
	return s.Stmt.(driver.StmtExecContext).ExecContext(ctx, a)
}

type countingRows struct {
	driver.Rows
	st *Statements
}

func (r countingRows) Next(dest []driver.Value) error {
	err := r.Rows.Next(dest)
	if err != nil {
		return err
	}
	r.st.rows.Add(1)
	for _, v := range dest {
		switch v := v.(type) {
		case string:
			r.st.bytes.Add(int64(len(v)))
		case []byte:
			r.st.bytes.Add(int64(len(v)))
		}
	}
	return nil
}
