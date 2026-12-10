package storage

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"modernc.org/sqlite"

	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

// TestStore_AWriteOnItsOwnQueriesIsRefusedOutsideATransaction: a generated write that reaches the pool directly would
// commit past the serializer, so no memo would hear of it; the store's own Queries refuse it and change nothing.
func TestStore_AWriteOnItsOwnQueriesIsRefusedOutsideATransaction(t *testing.T) {
	s := newTestStore(t)
	ctx := t.Context()
	for name, q := range map[string]*sqlcgen.Queries{"the plain reads": s.Access.q, "the prepared reads": s.Access.hot} {
		_, err := q.DeleteOverwrite(ctx, sqlcgen.DeleteOverwriteParams{ResourceType: "project", ResourceID: "project-general", UserID: nullString("u-alice")})
		require.ErrorIs(t, err, errWriteOutsideTx, name)
	}
}

// writesSeen records the tables a statement compiled on the connection may write, triggers' writes included.
type writesSeen struct {
	mu sync.Mutex
	m  map[string]writeOps
}

func (w *writesSeen) authorize(action sqlite.AuthorizerActionCode, table, _, _, _ string) sqlite.AuthorizerReturnCode {
	op := map[sqlite.AuthorizerActionCode]writeOps{sqlite.AuthInsert: opInsert, sqlite.AuthUpdate: opUpdate, sqlite.AuthDelete: opDelete}[action]
	if op != 0 {
		w.mu.Lock()
		w.m[table] |= op
		w.mu.Unlock()
	}
	return sqlite.AuthorizerOK
}

type writeAuthorizingConnector struct {
	driver.Connector
	seen *writesSeen
}

func (c writeAuthorizingConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return conn, conn.(sqlite.AuthorizerRegisterer).RegisterAuthorizer(c.seen.authorize)
}

// generatedQueries is every statement sqlc generated, by name, with how its method runs it: exec, one or many.
func generatedQueries(t *testing.T) map[string][2]string {
	t.Helper()
	files, err := filepath.Glob("sqlcgen/*.sql.go")
	require.NoError(t, err)
	header := regexp.MustCompile(`^-- name: (\w+) :(\w+)`)
	out := map[string][2]string{}
	for _, file := range files {
		parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		require.NoError(t, err)
		ast.Inspect(parsed, func(n ast.Node) bool {
			spec, ok := n.(*ast.ValueSpec)
			if !ok || len(spec.Values) != 1 {
				return true
			}
			lit, ok := spec.Values[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			text, err := strconv.Unquote(lit.Value)
			require.NoError(t, err)
			if m := header.FindStringSubmatch(text); m != nil {
				out[m[1]] = [2]string{m[2], text}
			}
			return true
		})
	}
	require.Greater(t, len(out), 1000, "the generated statements were not found")
	return out
}

// peopleWriters is every write that changes a table of AccessPeopleWrites: a row written in one, and a row deleted
// from or updated in a table whose foreign key carries the change into one.
func peopleWriters(t *testing.T, db *sql.DB) map[string]writeOps {
	t.Helper()
	out := map[string]writeOps{}
	for _, w := range AccessPeopleWrites {
		out[w.table] = w.ops
	}
	for grew := true; grew; {
		grew = false
		for child := range out {
			rows, err := db.QueryContext(t.Context(), `SELECT "table", on_update, on_delete FROM pragma_foreign_key_list(?)`, child)
			require.NoError(t, err)
			for rows.Next() {
				var parent, onUpdate, onDelete string
				require.NoError(t, rows.Scan(&parent, &onUpdate, &onDelete))
				var ops writeOps
				if !slices.Contains([]string{"NO ACTION", "RESTRICT"}, onDelete) {
					ops |= opDelete
				}
				if !slices.Contains([]string{"NO ACTION", "RESTRICT"}, onUpdate) {
					ops |= opUpdate
				}
				if out[parent]|ops != out[parent] {
					out[parent] |= ops
					grew = true
				}
			}
			require.NoError(t, rows.Err())
			require.NoError(t, rows.Close())
		}
	}
	return out
}

// TestGeneratedQueries_AWriteToWhatAPersonHoldsNeverRunsAsAQuery: a generated statement run with ExecContext is
// refused outside a transaction, but one that returns rows runs as a query, which the store's own Queries let through.
// So no generated statement that returns rows may write a membership, a role or a rule, by itself, by a trigger or by
// a foreign key's cascade; SQLite's own authorizer names what each one writes.
func TestGeneratedQueries_AWriteToWhatAPersonHoldsNeverRunsAsAQuery(t *testing.T) {
	data, err := os.ReadFile(migratedTemplate(t))
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "test.db")
	require.NoError(t, os.WriteFile(path, data, 0o600))
	inner, err := sqlite.NewConnector(path + "?" + pragmas)
	require.NoError(t, err)
	seen := &writesSeen{m: map[string]writeOps{}}
	db := sql.OpenDB(writeAuthorizingConnector{inner, seen})
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	people := peopleWriters(t, db)
	require.Contains(t, people, "users", "an account deleted takes its memberships with it")

	writers := 0
	for name, q := range generatedQueries(t) {
		clear(seen.m)
		stmt, err := db.PrepareContext(t.Context(), q[1])
		require.NoError(t, err, name)
		require.NoError(t, stmt.Close())
		if len(seen.m) > 0 {
			writers++
		}
		if strings.HasPrefix(q[0], "exec") {
			continue
		}
		for table, ops := range seen.m {
			assert.Zero(t, people[table]&ops, "%s returns rows and writes %s, which changes what a person holds: make it :exec, so it only runs in a transaction", name, table)
		}
	}
	require.Greater(t, writers, 500, "the authorizer saw too few writes to have been asked")
}

// TestStorage_NoHandWrittenStatementChangesRowsOutsideATransaction: outside the generated code, a statement run with
// Exec is a transaction's, a migration's before the server serves, or one of the file copies named here.
func TestStorage_NoHandWrittenStatementChangesRowsOutsideATransaction(t *testing.T) {
	allowed := map[string]string{
		"backup.go":       "VACUUM INTO",
		"backups_repo.go": "VACUUM INTO",
		"restore.go":      "PRAGMA wal_checkpoint",
		"migrate.go":      "", // migrations run before the server serves, when no memo exists
	}
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	exec := regexp.MustCompile(`\b(\w+)\.(?:Exec|ExecContext)\(([^\n]*)`)
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		src, err := os.ReadFile(file)
		require.NoError(t, err)
		for _, m := range exec.FindAllStringSubmatch(string(src), -1) {
			if m[1] == "tx" {
				continue
			}
			want, ok := allowed[file]
			assert.True(t, ok && strings.Contains(m[2], want), "%s runs %s.Exec(%s outside a transaction", file, m[1], m[2])
		}
	}
}
