package main

import (
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

// Without a time the command can't tell an upgrade that finished from none, so it must not say nothing changed.
func TestRollback_WithoutATime_DoesNotSayTheUpgradeChangedNothing(t *testing.T) {
	t.Parallel()
	db := filepath.Join(t.TempDir(), "nexul.db")
	migrated.Copy(t, db)
	var out strings.Builder

	require.NoError(t, rollbackCommand([]string{"--db", db}, &out))
	assert.Contains(t, out.String(), "pass --since")
	assert.NotContains(t, out.String(), "changed nothing")

	require.NoError(t, rollbackCommand([]string{"--db", db, "--since", "1"}, &out))
	assert.Contains(t, out.String(), "changed nothing")
}

// Run with neither --db nor NEXUL_DB_PATH, as by hand in any folder, these need only the path: a full configuration would
// make an auth secret there that no server uses.
func TestDatabaseCommands_WithoutAPath_MakeNoAuthSecretWhereTheyRun(t *testing.T) {
	t.Setenv("NEXUL_DB_PATH", "")
	t.Setenv("NEXUL_AUTH_SECRET", "")
	for name, run := range map[string]func(io.Writer) error{
		"rehearse": func(out io.Writer) error { return rehearseCommand(nil, out) },
		"rollback": func(out io.Writer) error { return rollbackCommand(nil, out) },
		"restore":  func(out io.Writer) error { return restoreCommand([]string{"missing.db"}, strings.NewReader(""), out) },
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			t.Chdir(dir)
			err := run(&strings.Builder{})
			t.Log(err)
			assert.NoFileExists(t, filepath.Join(dir, "data", "auth-secret"))
		})
	}
}
