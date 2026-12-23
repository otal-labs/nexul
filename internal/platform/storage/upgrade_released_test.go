package storage

import (
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// upgradeRewrites are the columns a migration since the oldest supported release rewrites on purpose, and why;
// every other column must hold the same bytes after an upgrade as before it.
var upgradeRewrites = map[string]string{
	"tickets.position":                   "0288 renumbers a board cell where two cards share a slot",
	"automation_cursors.last_created_at": "0288 stores Go's zero time as 0",
	"pairing_computers.token_expires_at": "0288 stores Go's zero time as 0",
	"connector_credentials.expires_at":   "0288 stores Go's zero time as 0",
	"connector_credentials.connected_at": "0288 stores Go's zero time as 0",
	"tickets.priority":                   "0537 sets it from a priority:* label where there is none",
	"tickets.revision":                   "0537 counts the priority it set as a change",
	"conversations.workspace_id":         "0290 moves a ticket's thread to the workspace its ticket is in",
	"users.avatar_override_url":          "0553 moves every picture to user_pictures",
}

// upgradeShrinks are the tables a migration since the oldest supported release empties or drops on purpose, and why.
var upgradeShrinks = map[string]string{
	"collab_updates":            "0267 drops what each doc's newest snapshot already holds",
	"permission_overwrites":     "0542 deletes the rules naming someone on what a workspace they left holds",
	"conversation_participants": "0542 deletes the private channel seats of someone who left the workspace",
}

// TestUpgrade_ReleasedDatabase upgrades a copy of a database a released server wrote (NEXUL_UPGRADE_DB, `make
// upgrade-check`): the embedded migrations only ever meet tiny snapshots otherwise, never a release's own rows at volume.
func TestUpgrade_ReleasedDatabase(t *testing.T) {
	src := os.Getenv("NEXUL_UPGRADE_DB")
	if src == "" {
		t.Skip("NEXUL_UPGRADE_DB names no database written by a released server")
	}
	db := openUpgradeCopy(t, src)
	before := upgradeFingerprint(t, db)

	pending, err := Pending(db)
	require.NoError(t, err)
	slowAfter := upgradeSlowLimit(t)
	var report, slow []string
	for _, version := range pending {
		script, err := migrationFS.ReadFile("migrations/" + version + ".sql")
		require.NoError(t, err)
		start := time.Now()
		require.NoError(t, applyMigration(db, version, string(script)), "migration %s on a released database", version)
		took := time.Since(start)
		report = append(report, fmt.Sprintf("%s\t%d", version, took.Milliseconds()))
		if took > slowAfter {
			slow = append(slow, fmt.Sprintf("%s took %s", version, took.Round(time.Millisecond)))
		}
	}
	writeUpgradeReport(t, report)
	assert.Empty(t, slow, "a migration holds the write lock for as long as it runs; over %s the instance is down for its people", slowAfter)

	assert.Equal(t, []string{"ok"}, upgradeColumn(t, db, `PRAGMA integrity_check`))
	assert.Empty(t, upgradeColumn(t, db, `SELECT "table" FROM pragma_foreign_key_check`), "rows left pointing at nothing")

	after := upgradeFingerprint(t, db)
	assert.Empty(t, upgradeLosses(before, after), "an upgrade lost or rewrote rows no migration is listed as changing")

	again, err := Pending(db)
	require.NoError(t, err)
	assert.Empty(t, again, "a second start has nothing left to apply")
	require.NoError(t, Migrate(db))
	assert.Equal(t, after, upgradeFingerprint(t, db), "a second start changes nothing")
}

// openUpgradeCopy copies src and its write-ahead log into the test's own folder, so the original is never opened.
func openUpgradeCopy(t *testing.T, src string) *sql.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "upgrade.db")
	for _, suffix := range []string{"", "-wal"} {
		in, err := os.Open(src + suffix)
		if suffix != "" && os.IsNotExist(err) {
			continue
		}
		require.NoError(t, err)
		out, err := os.Create(path + suffix)
		require.NoError(t, err)
		_, err = io.Copy(out, in)
		require.NoError(t, err)
		require.NoError(t, in.Close())
		require.NoError(t, out.Close())
	}
	db, err := OpenDB(path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	return db
}

func upgradeSlowLimit(t *testing.T) time.Duration {
	t.Helper()
	raw := os.Getenv("NEXUL_UPGRADE_SLOW")
	if raw == "" {
		return 5 * time.Second
	}
	limit, err := time.ParseDuration(raw)
	require.NoError(t, err, "NEXUL_UPGRADE_SLOW")
	return limit
}

// writeUpgradeReport keeps the time each migration took (NEXUL_UPGRADE_REPORT), one "version<TAB>milliseconds" a line.
func writeUpgradeReport(t *testing.T, lines []string) {
	t.Helper()
	t.Logf("applied %d migrations:\n%s", len(lines), strings.Join(lines, "\n"))
	path := os.Getenv("NEXUL_UPGRADE_REPORT")
	if path == "" {
		return
	}
	require.NoError(t, os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600))
}

// upgradeFingerprint is every table's row count and every column's total stored length and NULL count: a lost row
// moves the first, a truncated, blanked or rewritten value the others.
func upgradeFingerprint(t *testing.T, db *sql.DB) map[string]string {
	t.Helper()
	out := map[string]string{}
	tables := upgradeColumn(t, db, `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name NOT LIKE '%_fts%' AND name <> 'schema_migrations'`)
	for _, table := range tables {
		columns := upgradeColumn(t, db, `SELECT name FROM pragma_table_info('`+table+`')`)
		exprs := []string{"COUNT(*)"}
		for _, c := range columns {
			exprs = append(exprs, fmt.Sprintf(`total(length("%s")) || '/' || SUM("%s" IS NULL)`, c, c))
		}
		// hand-written: the tables and columns are whatever the database under test holds
		row := db.QueryRow(`SELECT ` + strings.Join(exprs, ", ") + ` FROM "` + table + `"`) //nolint:gosec // identifiers read from the schema itself
		values := make([]sql.NullString, len(exprs))
		dest := make([]any, len(exprs))
		for i := range values {
			dest[i] = &values[i]
		}
		require.NoError(t, row.Scan(dest...), "fingerprint %s", table)
		out[table] = values[0].String
		for i, c := range columns {
			out[table+"."+c] = values[i+1].String
		}
	}
	return out
}

// upgradeLosses names what before held that after no longer does: a table with fewer rows, or a column a row count
// cannot explain. A table or column that is gone counts unless it is listed.
func upgradeLosses(before, after map[string]string) []string {
	var losses []string
	for key, was := range before {
		table, column, isColumn := strings.Cut(key, ".")
		if upgradeShrinks[table] != "" || upgradeRewrites[key] != "" {
			continue
		}
		now, kept := after[key]
		if !kept {
			losses = append(losses, key+" is gone")
			continue
		}
		if isColumn && now != was && after[table] == before[table] {
			losses = append(losses, fmt.Sprintf("%s.%s changed (length/NULLs %s -> %s)", table, column, was, now))
		}
		if !isColumn && upgradeRows(now) < upgradeRows(was) {
			losses = append(losses, fmt.Sprintf("%s went from %s to %s rows", table, was, now))
		}
	}
	sort.Strings(losses)
	return losses
}

func upgradeRows(count string) int {
	var n int
	_, _ = fmt.Sscan(count, &n) //nolint:errcheck // sqlite3 prints only a number here
	return n
}

func upgradeColumn(t *testing.T, db *sql.DB, query string) []string {
	t.Helper()
	rows, err := db.Query(query)
	require.NoError(t, err)
	defer func() { require.NoError(t, rows.Close()) }()
	var out []string
	for rows.Next() {
		var v string
		require.NoError(t, rows.Scan(&v))
		out = append(out, v)
	}
	require.NoError(t, rows.Err())
	return out
}
