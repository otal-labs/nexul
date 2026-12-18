package storage

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

var updateMigrationsLedger = flag.Bool("update-migrations-ledger", false, "append new migrations to testdata/migrations.ledger")

const migrationsLedger = "testdata/migrations.ledger"

// headerFrom is the first migration held to the header rule; the ones before it shipped without one.
const headerFrom = 289

var (
	rowRewrite = regexp.MustCompile(`(?i)\bUPDATE\b(\s+OR\s+\w+)?\s+["\w.]+\s+SET\b|\bDELETE\s+FROM\b|\bDROP\s+(TABLE|COLUMN|INDEX|VIEW|TRIGGER)\b|\bRENAME\s+(TO|COLUMN)\b`)
	header     = regexp.MustCompile(`^-- (rewrites rows|destructive): \S`)
)

type ledgerEntry struct {
	name, sum string
	historic  bool
}

// TestMigrationsLedger_ShippedMigrationsStayAndNumbersOnlyGrow guards what an upgrade relies on: a server applies each
// migration once, by name, so a shipped one edited or renumbered never reaches a database that already ran it.
func TestMigrationsLedger_ShippedMigrationsStayAndNumbersOnlyGrow(t *testing.T) {
	sums := embeddedMigrationSums(t)
	entries := readMigrationsLedger(t)
	if *updateMigrationsLedger {
		entries = appendNewMigrations(t, entries, sums)
	}

	listed := map[string]bool{}
	prev, prevHistoric, top := -1, false, -1
	for _, e := range entries {
		listed[e.name] = true
		n := migrationNumber(t, e.name)
		sum, ok := sums[e.name]
		switch {
		case !ok:
			t.Errorf("%s is in %s but not in migrations/: a shipped migration is never deleted or renamed, since databases that ran it record its name; restore it", e.name, migrationsLedger)
		case sum != e.sum:
			t.Errorf("%s changed after it shipped, and databases that ran it never see the change: restore it (git checkout origin/master -- internal/platform/storage/migrations/%s) and put the change in a new migration", e.name, e.name)
		}
		if n < prev || (n == prev && (!e.historic || !prevHistoric)) {
			t.Errorf("%s: number %04d is not above %04d; renumber it to %04d in its file name and every reference, then run make migrations-ledger", e.name, n, prev, top+1)
		}
		prev, prevHistoric, top = n, e.historic, max(top, n)
	}
	for name := range sums {
		if !listed[name] {
			t.Errorf("%s is not in %s: run make migrations-ledger (a new migration is numbered above %04d)", name, migrationsLedger, top)
		}
	}
	for name := range sums {
		if migrationNumber(t, name) < headerFrom {
			continue
		}
		body, err := fs.ReadFile(migrationFS, "migrations/"+name)
		require.NoError(t, err)
		if rewritesRows(string(body)) && !header.Match(body) {
			t.Errorf("%s changes or drops existing rows: open it with \"-- rewrites rows: <which and why>\" or \"-- destructive: <what is lost and why>\", so a reviewer reads it as a data change", name)
		}
	}
}

func rewritesRows(sql string) bool {
	for line := range strings.Lines(sql) {
		if !strings.HasPrefix(strings.TrimSpace(line), "--") && rowRewrite.MatchString(line) {
			return true
		}
	}
	return false
}

func embeddedMigrationSums(t *testing.T) map[string]string {
	t.Helper()
	files, err := fs.Glob(migrationFS, "migrations/*.sql")
	require.NoError(t, err)
	sums := map[string]string{}
	for _, path := range files {
		body, err := fs.ReadFile(migrationFS, path)
		require.NoError(t, err)
		sum := sha256.Sum256(body)
		sums[strings.TrimPrefix(path, "migrations/")] = hex.EncodeToString(sum[:])
	}
	return sums
}

func readMigrationsLedger(t *testing.T) []ledgerEntry {
	t.Helper()
	f, err := os.Open(migrationsLedger)
	require.NoError(t, err)
	defer func() { _ = f.Close() }() //nolint:errcheck // a close error says nothing about what the test checks
	var entries []ledgerEntry
	lines := bufio.NewScanner(f)
	for lines.Scan() {
		fields := strings.Fields(lines.Text())
		if len(fields) == 0 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		require.True(t, len(fields) == 2 || (len(fields) == 3 && fields[2] == "historic"), "%s: want \"<name> <sha256> [historic]\", got %q", migrationsLedger, lines.Text())
		entries = append(entries, ledgerEntry{name: fields[0], sum: fields[1], historic: len(fields) == 3})
	}
	require.NoError(t, lines.Err())
	return entries
}

// appendNewMigrations adds unlisted migrations at the end and never rewrites a listed line: a changed sum stays a failure.
func appendNewMigrations(t *testing.T, entries []ledgerEntry, sums map[string]string) []ledgerEntry {
	t.Helper()
	listed := map[string]bool{}
	for _, e := range entries {
		listed[e.name] = true
	}
	var fresh []string
	for name := range sums {
		if !listed[name] {
			fresh = append(fresh, name)
		}
	}
	slices.Sort(fresh)
	f, err := os.OpenFile(migrationsLedger, os.O_APPEND|os.O_WRONLY, 0)
	require.NoError(t, err)
	defer func() { _ = f.Close() }() //nolint:errcheck // a close error says nothing about what the test checks
	for _, name := range fresh {
		_, err := fmt.Fprintf(f, "%s %s\n", name, sums[name])
		require.NoError(t, err)
		entries = append(entries, ledgerEntry{name: name, sum: sums[name]})
	}
	return entries
}

func migrationNumber(t *testing.T, name string) int {
	t.Helper()
	n, err := strconv.Atoi(strings.SplitN(name, "_", 2)[0])
	require.NoError(t, err, "%s: a migration's name starts with its four-digit number", name)
	return n
}
