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

// watchedWriters is every write that changes what watched names: a row written in one of its tables, and a row deleted
// from or updated in a table whose foreign key carries the change into one.
func watchedWriters(t *testing.T, db *sql.DB, watched []TableWrite) map[string]writeOps {
	t.Helper()
	out := map[string]writeOps{}
	for _, w := range watched {
		out[w.table] |= w.ops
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

// TestGeneratedQueries_AWatchedWriteNeverRunsAsAQuery: a generated statement run with ExecContext is refused outside a
// transaction, but one that returns rows runs as a query, which the store's own Queries let through. So no generated
// statement that returns rows may make a write a commit watch must hear of (what a person holds, which the access memo
// keeps; an account, session or token ending, which closes live sockets), by itself, by a trigger or by a foreign
// key's cascade, unless every call to it runs in a transaction. SQLite's own authorizer names what each one writes.
func TestGeneratedQueries_AWatchedWriteNeverRunsAsAQuery(t *testing.T) {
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
	watches := map[string][]TableWrite{"what a person holds": AccessPeopleWrites, "a live socket's sign-in": SocketHolderWrites}
	watched := map[string]map[string]writeOps{}
	for name, writes := range watches {
		watched[name] = watchedWriters(t, db, writes)
	}
	require.Contains(t, watched["what a person holds"], "users", "an account deleted takes its memberships with it")
	require.Contains(t, watched["a live socket's sign-in"], "users")
	inTx := callsOnlyInATransaction(t)

	writers := 0
	for name, q := range generatedQueries(t) {
		clear(seen.m)
		stmt, err := db.PrepareContext(t.Context(), q[1])
		require.NoError(t, err, name)
		require.NoError(t, stmt.Close())
		if len(seen.m) > 0 {
			writers++
		}
		if strings.HasPrefix(q[0], "exec") || inTx[name] {
			continue
		}
		for what, tables := range watched {
			for table, ops := range seen.m {
				assert.Zero(t, tables[table]&ops, "%s returns rows and writes %s, which changes %s: make it :exec, or call it only through WithTx", name, table, what)
			}
		}
	}
	require.Greater(t, writers, 500, "the authorizer saw too few writes to have been asked")
}

// callsOnlyInATransaction is every generated query the storage code calls, each one only on a Queries bound to a
// transaction (r.q.WithTx(tx).Name or q.Name inside a WithTx callback); a call on the store's own Queries is not one.
func callsOnlyInATransaction(t *testing.T) map[string]bool {
	t.Helper()
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	call := regexp.MustCompile(`\b(r\.q|r\.hot|s\.q|q)(\.WithTx\(tx\))?\.([A-Z]\w+)\(`)
	direct, viaTx := map[string]bool{}, map[string]bool{}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		src, err := os.ReadFile(file)
		require.NoError(t, err)
		for _, m := range call.FindAllStringSubmatch(string(src), -1) {
			if m[1] == "q" || m[2] != "" {
				viaTx[m[3]] = true
				continue
			}
			direct[m[3]] = true
		}
	}
	out := map[string]bool{}
	for name := range viaTx {
		out[name] = !direct[name]
	}
	return out
}

// TestStorage_NoHandWrittenStatementChangesRowsOutsideATransaction: outside the generated code, a statement run with
// Exec is a transaction's, a migration's before the server serves, or one of the file copies named here.
func TestStorage_NoHandWrittenStatementChangesRowsOutsideATransaction(t *testing.T) {
	allowed := map[string]string{
		"backup.go":       "VACUUM INTO",
		"backups_repo.go": "VACUUM INTO",
		"restore.go":      "PRAGMA wal_checkpoint",
		"rehearse.go":     "", // copies, VACUUM and checkpoints, none of which runs inside a transaction
		"compact.go":      "", // VACUUM and its checkpoint at start, before the server serves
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

// TestGeneratedQueries_AStoredEventIsReadOnlyWhereItsAudienceComesOff: an outbox payload may hold the people its live
// frame reaches, for the server alone, so a new query that hands payloads out goes through eventbus.SplitAudience first.
func TestGeneratedQueries_AStoredEventIsReadOnlyWhereItsAudienceComesOff(t *testing.T) {
	readers := map[string]string{
		"ListUnpublishedOutbox": "the relay hands it to the bus, whose buildEvent takes the audience off for every subscriber",
		"ListOutboxAfterCursor": "AutomationEventLogRepo.After takes it off for the automations",
		"ListNewestOutbox":      "AutomationEventLogRepo.Newest takes it off for a dry run's list of events",
		"GetLoggedEvent":        "AutomationEventLogRepo.Event takes it off before a dry run hears it",
		"GetOutboxEvent":        "OutboxRepo.Event takes it off before an integration's delivery is checked against it",
	}
	selects := regexp.MustCompile(`(?is)select\s+([^;]*?)\s+from\s+outbox\b`)
	found := map[string]bool{}
	for name, q := range generatedQueries(t) {
		for _, m := range selects.FindAllStringSubmatch(q[1], -1) {
			if !strings.Contains(m[1], "payload") && !strings.Contains(m[1], "*") {
				continue
			}
			found[name] = true
			assert.Contains(t, readers, name, "%s reads events' payloads: take the audience off with eventbus.SplitAudience, then list it here", name)
		}
	}
	assert.Len(t, found, len(readers), "a query listed here reads no payload any more")
}
