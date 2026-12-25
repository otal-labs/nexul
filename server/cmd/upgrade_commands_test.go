package main

import (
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
